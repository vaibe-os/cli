package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestKodikRecovery(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	run := func(ok bool, args ...string) string {
		t.Helper()
		var b bytes.Buffer
		app := newApp(false)
		app.Writer, app.ErrWriter = &b, &b
		app.ExitErrHandler = func(_ context.Context, _ *cli.Command, _ error) {}
		err := app.Run(t.Context(), append([]string{"vaibe"}, args...))
		if (err == nil) != ok {
			t.Fatalf("%v: %v %s", args, err, b.String())
		}
		return b.String()
	}
	for _, name := range []string{"custom", "addon"} {
		write(name+"/vaibe.yaml", "schema: {kind: Package, version: 1.0}\nname: "+name+"\nversion: 1.0.0\n")
	}
	for _, name := range []string{"package-integrity", "harness-drift", "schema-drift"} {
		write("custom/guards/"+name+"/vaibe.yaml", "schema: {kind: Guard, version: 1.0}\nname: "+name+"\nsummary: Check files\nversion: 1.0.0\nguard: {check: "+name+", severity: error, options: {scope: workspace}}\n")
	}
	write("custom/GETTING_STARTED.md", "Hello")
	write("custom/rules/demo/RULE.md", "Test")
	write("addon/rules/demo2/RULE.md", "Test2")
	root := filepath.Join(base, "Проекты ADR")
	run(true, "instance", "new", "--core", filepath.Join(base, "custom"), "--harness", "kodik", root)
	t.Chdir(root)
	if read("GETTING_STARTED.md") != "Hello" {
		t.Fatal("missing starter")
	}
	write("GETTING_STARTED.md", "personal")
	for range 2 {
		if !strings.Contains(run(true, "package", "install", filepath.Join(base, "addon")), "kodik") {
			t.Fatal("no activation status")
		}
	}
	if read("GETTING_STARTED.md") != "personal" {
		t.Fatal("overwritten guide")
	}
	check := func(ok bool) string { return run(ok, "instance", "guards", "--format", "json") }
	check(true)
	orig := read("AGENTS.md")
	if err := os.Remove("AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(check(false), "harness-install") {
		t.Fatal("no recovery hint")
	}
	if _, err := os.Stat("AGENTS.md"); !os.IsNotExist(err) {
		t.Fatal("guard mutated workspace")
	}
	run(true, "harness", "install")
	if read("AGENTS.md") != orig {
		t.Fatal("different restored file")
	}
	write("AGENTS.md", "manual")
	if !strings.Contains(check(false), "review") {
		t.Fatal("unrecognized conflict")
	}
	run(false, "harness", "install")
	if read("AGENTS.md") != "manual" {
		t.Fatal("lost edits")
	}
	write("AGENTS.md", orig)
	const index = ".vaibe/var/harness-files.json"
	saved := read(index)
	for _, broken := range []string{"{", "null", `{"AGENTS.md":"fake"}`} {
		write(index, broken)
		if !strings.Contains(check(false), "review") {
			t.Fatal("index not flagged")
		}
		run(false, "harness", "install")
		if read(index) != broken {
			t.Fatal("overwrote index")
		}
	}
	write(index, saved)
	const git = ".vaibe/packages/addon/.git"
	write(git, "gitdir: private")
	if !strings.Contains(check(false), "nested Git") {
		t.Fatal("nested Git not flagged")
	}
	run(false, "package", "install")
	if read(git) != "gitdir: private" {
		t.Fatal("lost Git metadata")
	}
	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := os.Rename(".vaibe/packages/custom", "saved-core"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(check(false), "package-install") {
		t.Fatal("missing dependency not reported")
	}
	run(true, "package", "install")
	check(true)
}
