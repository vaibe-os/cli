package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestAgentSetupExamples(t *testing.T) {
	base := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "claude"))
	for _, action := range []string{"install", "uninstall"} {
		for _, args := range [][]string{{"--help"}, {}, {"both"}, {"codex", "unknown"}} {
			var output bytes.Buffer
			app := newApp(true)
			app.Writer, app.ErrWriter = &output, &output
			app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
			err := app.Run(t.Context(), append([]string{"vaibe", "agent", action}, args...))
			help := len(args) == 1 && args[0] == "--help"
			if (err == nil) != help {
				t.Fatalf("%s %v returned %v", action, args, err)
			}
			if err != nil {
				output.WriteString(err.Error())
			}
			for _, names := range []string{"codex", "claude", "codex claude"} {
				if !strings.Contains(output.String(), "vaibe agent "+action+" "+names) {
					t.Fatalf("%s %v missing example for %s in %q", action, args, names, output.String())
				}
			}
		}
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("help or invalid input changed profiles: %v, %v", entries, err)
	}
}

func TestAgentUninstallAndReinstall(t *testing.T) {
	base := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "claude"))
	run := func(action string, names ...string) error {
		app := newApp(true)
		app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
		return app.Run(t.Context(), append([]string{"vaibe", "agent", action}, names...))
	}
	mustRun := func(action string, names ...string) {
		t.Helper()
		if err := run(action, names...); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, installed bool) {
		t.Helper()
		rule := "AGENTS.md"
		if name == "claude" {
			rule = "CLAUDE.md"
		}
		for _, path := range []string{rule, filepath.Join("skills", "vaibe-start", "SKILL.md")} {
			_, err := os.Stat(filepath.Join(base, name, path))
			if installed && err != nil || !installed && !os.IsNotExist(err) {
				t.Fatalf("%s/%s expected installed=%t, stat error %v", name, path, installed, err)
			}
		}
	}
	mustRun("install", "codex", "claude")
	if run("remove", "codex") == nil {
		t.Fatal("unexpected legacy subcommand")
	}
	check("codex", true)
	mustRun("uninstall", "codex")
	check("codex", false)
	check("claude", true)
	mustRun("install", "codex")
	check("codex", true)
	mustRun("uninstall", "codex", "claude")
	check("codex", false)
	check("claude", false)
}

// The system installers cannot assume a terminal or a particular agent profile.
func TestInstallersLeaveAgentSetupToCLI(t *testing.T) {
	for _, name := range []string{"install.sh", "install.ps1"} {
		script, err := os.ReadFile(filepath.Join("..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(script))
		for _, token := range []string{"agent install", "agent uninstall", "agent remove", "/dev/tty", "read-host", "vaibe-start"} {
			if strings.Contains(text, token) {
				t.Errorf("%s unexpectedly includes %q", name, token)
			}
		}
	}
}

// The user profile is the offline reference, even if no skill has loaded yet.
// Check the actual installed block against the public command tree in both hosts.
func TestAgentStartupReference(t *testing.T) {
	base := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "claude"))
	if err := newApp(true).Run(t.Context(), []string{"vaibe", "agent", "install", "codex", "claude"}); err != nil {
		t.Fatal(err)
	}
	for host, file := range map[string]string{"codex": "AGENTS.md", "claude": "CLAUDE.md"} {
		read := func(path string) string {
			data, err := os.ReadFile(filepath.Join(base, host, path))
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
		rule := read(file)
		wizard := read(filepath.Join("skills", "vaibe-start", "SKILL.md"))
		for _, doc := range []string{rule, wizard} {
			for _, probe := range []string{"command -v vaibe", "Get-Command vaibe", "vaibe --version", "vaibe --help", "instance new --help"} {
				if strings.Contains(doc, probe) {
					t.Errorf("%s reintroduced a discovery step: %s", host, probe)
				}
			}
			for _, tool := range []string{"request_user_input", "request_user_input_async", "AskUserQuestion"} {
				if !strings.Contains(doc, "`"+tool+"`") {
					t.Errorf("%s missing question tool %s", host, tool)
				}
			}
		}
		_, ref, ok := strings.Cut(rule, "```text\n")
		if !ok {
			t.Fatal("missing startup reference")
		}
		ref, _, _ = strings.Cut(ref, "\n```")
		rows := strings.Split(ref, "\n")
		flagRE := regexp.MustCompile(`--[a-z][a-z-]*`)
		var check func(*cli.Command, string)
		check = func(cmd *cli.Command, path string) {
			if len(cmd.Commands) != 0 {
				for _, child := range cmd.Commands {
					check(child, strings.TrimSpace(path+" "+child.Name))
				}
				return
			}
			idx := slices.IndexFunc(rows, func(row string) bool {
				return row == path || strings.HasPrefix(row, path+" ")
			})
			if idx < 0 {
				t.Errorf("missing command %q", path)
				return
			}
			got := flagRE.FindAllString(rows[idx], -1)
			rows = slices.Delete(rows, idx, idx+1)
			var want []string
			for _, f := range cmd.Flags {
				for _, name := range f.Names() {
					want = append(want, "--"+name)
				}
			}
			if path == "run" {
				// This handler parses the format itself and delegates to installed scripts.
				want = append(want, "--format")
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s flags %v, want %v", path, got, want)
			}
		}
		check(newApp(true), "")
		if len(rows) != 0 {
			t.Errorf("unexpected reference rows: %v", rows)
		}
	}
}
