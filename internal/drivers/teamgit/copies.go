package teamgit

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type Copies struct {
	Root  string
	Host  *Host
	locks sync.Map
}

func (g *Copies) lock(i entity.InstanceRef) func() {
	v, _ := g.locks.LoadOrStore(i.ID, new(sync.Mutex))
	m := v.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

type checkout struct{ dir, token, index string }

func (w checkout) git(c context.Context, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(c, "git", args...)
	cmd.Dir = w.dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=/nonexistent",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=http.followRedirects",
		"GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=core.hooksPath",
		"GIT_CONFIG_VALUE_1=/dev/null",
		"GIT_CONFIG_KEY_2=http.extraHeader",
		"GIT_CONFIG_VALUE_2=Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+w.token)), "GIT_AUTHOR_NAME=vAIbe-OS",
		"GIT_COMMITTER_NAME=vAIbe-OS",
		"GIT_AUTHOR_EMAIL=server@localhost",
		"GIT_COMMITTER_EMAIL=server@localhost",
	}
	if w.index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+w.index)
	}
	cmd.Stdin = bytes.NewReader(stdin)
	b, e := cmd.Output()
	if e != nil {
		return "", fmt.Errorf("git %s: %w", args[0], e)
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

func (g *Copies) sync(c context.Context, i entity.InstanceRef) (checkout, error) {
	w := checkout{dir: filepath.Join(g.Root, strconv.FormatInt(i.ID, 10))}
	if g.Host != nil {
		p, e := g.Host.Project(c, i.URL)
		if e != nil {
			return w, e
		}
		if p.ID != i.ID {
			return w, entity.Denied
		}
		w.token = g.Host.Token
	}
	if e := os.MkdirAll(g.Root, 0700); e != nil {
		return w, e
	}
	if _, e := os.Lstat(w.dir); errors.Is(e, os.ErrNotExist) {
		stage, e := os.MkdirTemp(g.Root, ".clone-")
		if e != nil {
			return w, e
		}
		defer os.RemoveAll(stage)
		tmp := w
		tmp.dir = stage
		if _, e = tmp.git(c, nil, "clone", "--single-branch", "--branch", "main", "--", i.URL, "."); e != nil {
			return w, e
		}
		if e = os.Rename(stage, w.dir); e != nil {
			return w, e
		}
	} else if e != nil {
		return w, e
	}
	for _, check := range []struct {
		want string
		args []string
	}{{i.URL, []string{"remote", "get-url", "origin"}}, {"main", []string{"branch", "--show-current"}}, {"", []string{"status", "--porcelain"}}} {
		got, e := w.git(c, nil, check.args...)
		if e != nil {
			return w, e
		}
		if got != check.want {
			return w, entity.Conflict
		}
	}
	if _, e := w.git(c, nil, "fetch", "--no-tags", "origin", "main"); e != nil {
		return w, e
	}
	if _, e := w.git(c, nil, "merge", "--ff-only", "FETCH_HEAD"); e != nil {
		return w, entity.Conflict
	}
	if diff, e := w.git(c, nil, "rev-list", "--count", "FETCH_HEAD..HEAD"); e != nil || diff != "0" {
		return w, entity.Conflict
	}
	return w, nil
}

func (w checkout) blob(c context.Context, path string) (string, error) {
	meta, e := w.git(c, nil, "ls-tree", "HEAD", "--", ":(literal)"+path)
	if e != nil {
		return "", e
	}
	if !strings.HasPrefix(meta, "100644 blob ") {
		return "", entity.Conflict
	}
	return w.git(c, nil, "show", "HEAD:"+path)
}

func (g *Copies) Refresh(c context.Context, i entity.InstanceRef) (string, error) {
	defer g.lock(i)()
	w, e := g.sync(c, i)
	if e != nil {
		return "", e
	}
	raw, e := w.blob(c, "vaibe.yaml")
	if e != nil {
		return "", e
	}
	var v struct {
		Name   string
		Schema struct{ Kind string }
	}
	if yaml.Unmarshal([]byte(raw), &v) != nil || v.Schema.Kind != "Instance" || strings.TrimSpace(v.Name) == "" {
		return "", entity.Invalid
	}
	return v.Name, nil
}

func (g *Copies) Resolve(c context.Context, i entity.InstanceRef, login string) (string, error) {
	defer g.lock(i)()
	w, e := g.sync(c, i)
	if e != nil {
		return "", e
	}
	paths, e := w.git(c, nil, "ls-tree", "-rz", "--name-only", "HEAD", "--", "members")
	if e != nil {
		return "", e
	}
	card := ""
	for _, p := range strings.Split(paths, "\x00") {
		parts := strings.Split(p, "/")
		if len(parts) != 3 || parts[2] != "vaibe.yaml" {
			continue
		}
		raw, e := w.blob(c, p)
		if e != nil {
			return "", e
		}
		var m struct {
			Username, Role string
			Schema         struct{ Kind string }
			Contacts       []struct{ Channel, Contact string }
		}
		if yaml.Unmarshal([]byte(raw), &m) != nil || m.Username != parts[1] || m.Schema.Kind != "Member" {
			return "", entity.Conflict
		}
		if m.Role != "internal" {
			continue
		}
		for _, item := range m.Contacts {
			if item.Channel == "gitlab" && strings.EqualFold(strings.TrimPrefix(item.Contact, "@"), login) {
				if card != "" {
					return "", entity.Conflict
				}
				card = m.Username
			}
		}
	}
	if card == "" {
		return "", entity.Denied
	}
	return card, nil
}

var taskFile = regexp.MustCompile(`^projects/([^/]+)/tasks/([0-9]{3,})-[^/]+/vaibe\.yaml$`)
var reference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// Link writes a single blob through a private index. Neither the live worktree nor
// main is overwritten if the remote has advanced. Git rejects non-fast-forward pushes.
func (g *Copies) Link(c context.Context, i entity.InstanceRef, x entity.Action) error {
	defer g.lock(i)()
	m := taskFile.FindStringSubmatch(x.Path)
	if m == nil || m[2] == "000" || m[1] == ".." || m[1] == "." || !reference.MatchString(x.Source) || !reference.MatchString(x.Issue) || strings.ContainsAny(x.Path, "\r\n\x00") {
		return entity.Invalid
	}
	w, e := g.sync(c, i)
	if e != nil {
		return e
	}
	raw, e := w.blob(c, x.Path)
	if e != nil {
		return e
	}
	var task struct {
		Schema      struct{ Kind string }
		ID, Project string
		Links       []struct{ Source, ID string } `yaml:"external_links"`
	}
	if yaml.Unmarshal([]byte(raw), &task) != nil || task.ID != m[2] || task.Project != m[1] || task.Schema.Kind != "Task" {
		return entity.Conflict
	}
	for _, l := range task.Links {
		if l.Source == x.Source && l.ID == x.Issue {
			return nil
		}
	}
	head, e := w.git(c, nil, "rev-parse", "HEAD")
	if e != nil {
		return e
	}
	if head != x.Revision {
		return entity.Conflict
	}
	var doc yaml.Node
	if e = yaml.Unmarshal([]byte(raw), &doc); e != nil {
		return e
	}
	root := doc.Content[0]
	var links *yaml.Node
	for n := 0; n < len(root.Content); n += 2 {
		if root.Content[n].Value == "external_links" {
			links = root.Content[n+1]
		}
	}
	if links == nil {
		links = &yaml.Node{Kind: yaml.SequenceNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "external_links"}, links)
	}
	if links.Kind != yaml.SequenceNode {
		return entity.Conflict
	}
	var item yaml.Node
	if e = item.Encode(map[string]string{"source": x.Source, "id": x.Issue}); e != nil {
		return e
	}
	links.Content = append(links.Content, &item)
	b, e := yaml.Marshal(&doc)
	if e != nil {
		return e
	}
	stage, e := os.MkdirTemp(g.Root, ".index-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	w.index = filepath.Join(stage, "index")
	if _, e = w.git(c, nil, "read-tree", head); e != nil {
		return e
	}
	blob, e := w.git(c, b, "hash-object", "-w", "--stdin")
	if e != nil {
		return e
	}
	if _, e = w.git(c, nil, "update-index", "--cacheinfo", "100644", blob, x.Path); e != nil {
		return e
	}
	tree, e := w.git(c, nil, "write-tree")
	if e != nil {
		return e
	}
	commit, e := w.git(c, nil, "commit-tree", tree, "-p", head, "-m", "🔗 feat(task): link external issue")
	if e != nil {
		return e
	}
	if _, e = w.git(c, nil, "push", "origin", commit+":refs/heads/main"); e != nil {
		return e
	}
	_, e = g.sync(c, i)
	return e
}
