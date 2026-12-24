package publication_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vaibe-os/cli/internal/drivers/hosting"
	"vaibe-os/cli/internal/usecase/publication"
)

// Only the hosting API and HTTPS transport are replaced. Git performs the push.
type fixture struct {
	hosting.CLI
	remote         string
	created, calls int
	deny, offline  bool
}

func (f *fixture) Run(c context.Context, dir, tool string, args ...string) (string, error) {
	if tool == "git" {
		if args[0] == "ls-remote" || args[0] == "-c" {
			for i, v := range args {
				if v == "https://example.test/team/work.git" {
					args[i] = f.remote
				}
			}
		}
		return f.CLI.Run(c, dir, tool, args...)
	}
	f.calls++
	if f.offline {
		return "", errors.New("setup required")
	}
	q := tool + " " + strings.Join(args, " ")
	switch q {
	case "tea logins list --output json":
		return `[{"name":"lab","url":"https://example.test"}]`, nil
	case "gh api --hostname example.test user", "glab api --hostname example.test user", "tea api --login lab user":
		return `{"login":"owner"}`, nil
	case "gh repo create example.test/team/work --private", "glab repo create example.test/team/work --private --skipGitInit --defaultBranch main", "tea repos create --login lab --name work --private --branch main --owner team":
		f.created++
		return "", nil
	case "gh api --hostname example.test repos/team/work", "tea api --login lab repos/team/work":
		return fmt.Sprintf(`{"html_url":"https://example.test/team/work","private":true,"permissions":{"push":%t}}`, !f.deny), nil
	case "glab api --hostname example.test projects/team%2Fwork":
		if f.deny {
			return "{}", nil
		}
		return `{"web_url":"https://example.test/team/work","visibility":"private","permissions":{"group_access":{"access_level":30}}}`, nil
	}
	return "", errors.New("unexpected request " + q)
}

func TestPublication(t *testing.T) {
	for _, provider := range []string{"github", "gitlab", "gitea"} {
		t.Run(provider, func(t *testing.T) {
			c := t.Context()
			p := publication.Plan{Folder: t.TempDir(), Provider: provider, Login: "lab", URL: "https://example.test/team/work"}
			f := &fixture{remote: t.TempDir()}
			git := func(dir string, args ...string) string {
				b, e := f.CLI.Run(c, dir, "git", args...)
				if e != nil {
					t.Fatal(args, e)
				}
				return b
			}
			service := publication.Service{Runner: f}
			git(p.Folder, "init", "-b", "main")
			git(f.remote, "init", "--bare", "-b", "main")
			git(p.Folder, "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "--allow-empty", "-m", "fixture")
			if _, e := service.Publish(c, p); e != nil || f.calls != 0 {
				t.Fatal("preview", e)
			}
			file := filepath.Join(p.Folder, "new-work")
			if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			p.Confirm = true
			f.offline = true
			if _, e := service.Publish(c, p); e == nil {
				t.Fatal("missing login")
			}
			f.offline = false
			f.deny = true
			if _, e := service.Publish(c, p); e == nil || git(p.Folder, "remote") != "" {
				t.Fatal("access denied", e)
			}
			p.Existing = true
			f.deny = false
			for range 2 {
				if link, e := service.Publish(c, p); e != nil || link != p.URL {
					t.Fatal("resume", link, e)
				}
				p.Existing = false
			}
			if f.created != 1 || git(f.remote, "rev-parse", "main") != git(p.Folder, "rev-parse", "main") {
				t.Fatal("wrong publication")
			}
			if b, e := os.ReadFile(file); e != nil || string(b) != "keep" || git(p.Folder, "status", "--short") != "?? new-work" {
				t.Fatal("lost local edit")
			}
			git(p.Folder, "remote", "set-url", "--push", "origin", "https://wrong.test/team/work.git")
			if _, e := service.Publish(c, p); e == nil {
				t.Fatal("accepted wrong push URL")
			}
		})
	}
}
