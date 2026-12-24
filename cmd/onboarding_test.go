package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/usecase/guards"
)

func TestFirstRun(t *testing.T) {
	base := os.Getenv("VAIBE_TEST_PACKAGES")
	if base == "" {
		t.Skip("set VAIBE_TEST_PACKAGES for the real core and project-management")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(ok bool, args ...string) string {
		t.Helper()
		var output bytes.Buffer
		app := newApp(true)
		app.Writer = &output
		app.ErrWriter = &output
		app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
		e := app.Run(t.Context(), append([]string{"vaibe"}, args...))
		if (e == nil) != ok {
			t.Fatalf("%v: %s %v", args, output.String(), e)
		}
		if e != nil {
			output.WriteString(e.Error())
		}
		return output.String()
	}
	if text := run(false, "instance", "new"); !strings.Contains(text, "--harness") {
		t.Fatal(text)
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
		t.Fatal("created files without path")
	}
	for _, p := range []string{"solo", "team"} {
		args := []string{"instance", "new", "--harness", "codex", "--core", filepath.Join(base, "core")}
		if p == "team" {
			args = append(args, "--package", filepath.Join(base, "project-management"))
		}
		text := run(true, append(args, p)...)
		if !strings.Contains(text, "Agents: codex") || !strings.Contains(text, "First message") || strings.Contains(text, "Use project-create") != (p == "team") {
			t.Fatal(text)
		}
	}
	run(true, "repository", "init", "solo", "team")
	run(true, "repository", "init", "solo", "team")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%s %v", out, e)
		}
	}
	for i, p := range []string{"solo", "team"} {
		t.Chdir(filepath.Join(dir, p))
		if text := run(true, "package", "list"); !strings.Contains(text, "sha256:") {
			t.Fatal(text)
		}
		check := func(skip int) {
			t.Helper()
			var report guards.Report
			text := run(true, "instance", "guards", "--format", "json", "--verbose")
			if err := json.Unmarshal([]byte(text), &report); err != nil || len(report.Skipped) != skip || report.ChecksRun != 11+i-skip {
				t.Fatalf("%s %v", text, err)
			}
		}
		check(2)
		git("add", "--", "vaibe.yaml", ".gitignore", ".vaibe/instance")
		check(1)
		git("-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "-m", "fixture")
		check(0)
		file := filepath.Join(".agents", "skills", "core-evolve", "SKILL.md")
		if err := os.WriteFile(file, []byte("personal edit"), 0600); err != nil {
			t.Fatal(err)
		}
		run(false, "package", "install")
		if b, _ := os.ReadFile(file); string(b) != "personal edit" {
			t.Fatal("overwritten")
		}
	}
}
