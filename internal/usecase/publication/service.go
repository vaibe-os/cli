package publication

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type Plan struct {
	Folder, Provider, URL, Login string
	Confirm, Existing            bool
}
type Service struct{ Runner Runner }

var segment = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$")

func (p Plan) target() (*url.URL, string, error) {
	u, e := url.Parse(p.URL)
	bad := errors.New("use a canonical HTTPS project URL without credentials, query, .git or trailing slash")
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || strings.HasPrefix(u.Host, "-") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.HasSuffix(p.URL, ".git") || strings.Contains(p.URL, "#") {
		return nil, "", bad
	}
	slug := strings.TrimPrefix(u.Path, "/")
	parts := strings.Split(slug, "/")
	if len(parts) < 2 || p.Provider != "gitlab" && len(parts) != 2 {
		return nil, "", bad
	}
	for _, part := range parts {
		if !segment.MatchString(part) {
			return nil, "", bad
		}
	}
	switch p.Provider {
	case "github", "gitlab":
	case "gitea":
		if !segment.MatchString(p.Login) {
			return nil, "", errors.New("specify a configured Gitea login with --login")
		}
	default:
		return nil, "", errors.New("choose --provider github, gitlab or gitea")
	}
	return u, slug, nil
}

func (s Service) Publish(ctx context.Context, p Plan) (string, error) {
	u, slug, err := p.target()
	if err != nil {
		return "", err
	}
	run := func(tool string, args ...string) (string, error) { return s.Runner.Run(ctx, p.Folder, tool, args...) }
	git := func(args ...string) (string, error) { return run("git", args...) }
	branch, err := git("symbolic-ref", "--short", "HEAD")
	if err != nil || branch != "main" {
		return "", errors.New("prepare this instance with vaibe repository init and switch to its main branch")
	}
	commit, err := git("rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", errors.New("review the files and commit the selected paths locally before publishing")
	}
	remotes, err := git("remote")
	if err != nil {
		return "", err
	}
	origin := false
	for _, remote := range strings.Fields(remotes) {
		if remote == "origin" {
			origin = true
		}
	}
	clone := p.URL + ".git"
	verify := func() error {
		for _, options := range [][]string{{"--all", "origin"}, {"--push", "--all", "origin"}} {
			addr, err := git(append([]string{"remote", "get-url"}, options...)...)
			if err != nil || addr != clone && addr != p.URL {
				return errors.New("origin or its push URL differs from the requested address. Inspect git remote -v before continuing")
			}
		}
		return nil
	}
	if origin {
		if err = verify(); err != nil {
			return "", err
		}
	}
	if !p.Confirm {
		return fmt.Sprintf("Preview only: %s main at %s to private %s. Uncommitted files stay local. Repeat with --confirm after approval.", p.Folder, commit, p.URL), nil
	}
	owner, repo, _ := strings.Cut(slug, "/")
	tool := map[string]string{"github": "gh", "gitlab": "glab", "gitea": "tea"}[p.Provider]
	api := func(path string) (string, error) {
		if tool == "tea" {
			return run(tool, "api", "--login", p.Login, path)
		}
		return run(tool, "api", "--hostname", u.Host, path)
	}
	if tool == "tea" {
		list, e := run(tool, "logins", "list", "--output", "json")
		var configs []struct{ Name, URL string }
		if e != nil || json.Unmarshal([]byte(list), &configs) != nil {
			return "", errors.New("check tea logins list and install tea with API support")
		}
		match := false
		for _, c := range configs {
			if c.Name == p.Login && strings.TrimRight(c.URL, "/") == "https://"+u.Host {
				match = true
			}
		}
		if !match {
			return "", errors.New("Gitea login does not match the requested host")
		}
	}
	identity, e := api("user")
	var user struct{ Login, Username string }
	if e != nil || json.Unmarshal([]byte(identity), &user) != nil || user.Login == "" && user.Username == "" {
		return "", fmt.Errorf("check %s authentication for %s and repeat this command", tool, u.Host)
	}
	endpoint := "repos/" + slug
	if tool == "glab" {
		endpoint = "projects/" + url.PathEscape(slug)
	}
	if !origin && !p.Existing {
		var args []string
		switch tool {
		case "gh":
			args = []string{"repo", "create", u.Host + "/" + slug, "--private"}
		case "glab":
			args = []string{"repo", "create", u.Host + "/" + slug, "--private", "--skipGitInit", "--defaultBranch", "main"}
		case "tea":
			args = []string{"repos", "create", "--login", p.Login, "--name", repo, "--private", "--branch", "main"}
			if owner != user.Login {
				args = append(args, "--owner", owner)
			}
		}
		if _, err = run(tool, args...); err != nil {
			return "", fmt.Errorf("could not confirm creation at %s. Check permissions and the target. For a verified existing project retry with --existing", p.URL)
		}
	}
	raw, err := api(endpoint)
	var meta struct {
		HTML        string `json:"html_url"`
		Web         string `json:"web_url"`
		Private     bool
		Visibility  string
		Permissions struct {
			Push    bool
			Project struct {
				Level int `json:"access_level"`
			} `json:"project_access"`
			Group struct {
				Level int `json:"access_level"`
			} `json:"group_access"`
		}
	}
	if err != nil || json.Unmarshal([]byte(raw), &meta) != nil {
		return "", errors.New("could not verify the project. Check the URL and retry with --existing")
	}
	safe := meta.HTML == p.URL && meta.Private && meta.Permissions.Push
	if tool == "glab" {
		safe = meta.Web == p.URL && meta.Visibility == "private" && max(meta.Permissions.Project.Level, meta.Permissions.Group.Level) >= 30
	}
	if !safe {
		return "", errors.New("verify the private project URL and push permission before retrying with --existing")
	}
	if !origin {
		if _, err = git("remote", "add", "origin", clone); err != nil {
			return "", err
		}
	}
	if err = verify(); err != nil {
		return "", err
	}
	ref := commit + ":refs/heads/main"
	for _, dry := range []bool{true, false} {
		args := []string{"-c", "push.followTags=false", "push"}
		if dry {
			args = append(args, "--dry-run")
		}
		args = append(args, "--", clone, ref)
		if _, err = git(args...); err != nil {
			return "", fmt.Errorf("check Git HTTPS credentials, branch protection and history for %s. Retry without force", p.URL)
		}
	}
	head, err := git("ls-remote", "--", clone, "refs/heads/main")
	if err != nil || head != commit+"\trefs/heads/main" {
		return "", errors.New("could not verify remote main. Inspect the host before retrying")
	}
	return p.URL, nil
}
