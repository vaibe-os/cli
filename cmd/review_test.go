package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestInstalledReview(t *testing.T) {
	base := os.Getenv("VAIBE_TEST_PACKAGES")
	if base == "" {
		t.Skip("requires local packages")
	}
	t.Chdir(t.TempDir())
	run := func(want string, args ...string) {
		t.Helper()
		var output bytes.Buffer
		app := newApp(true)
		app.Writer = &output
		app.ErrWriter = &output
		app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
		err := app.Run(t.Context(), append([]string{"vaibe"}, args...))
		if (err == nil) != (want == "") || !strings.Contains(output.String(), want) {
			t.Fatalf("%v: %s %v", args, output.String(), err)
		}
	}
	run("", "instance", "new", "--harness", "codex", "--core", filepath.Join(base, "core"), "--package", filepath.Join(base, "project-management"), "home")
	t.Chdir("home")
	if err := exec.Command("git", "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	run("", "package", "install")
	for file, part := range map[string]string{
		"AGENTS.md":                                    "A topic leaves the goal open",
		".agents/skills/project-create/SKILL.md":       "Before writing anything",
		".agents/skills/project-task-execute/SKILL.md": "Stop before closure",
		".agents/skills/project-status/SKILL.md":       "acceptance is unverified",
	} {
		b, e := os.ReadFile(file)
		if e != nil || !bytes.Contains(b, []byte(part)) {
			t.Fatalf("%s: %v", file, e)
		}
	}
	write := func(name, value string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	p := "projects/demo/"
	task := p + "tasks/001-sample/"
	for _, name := range []string{"meetings", "source-materials", "knowledge-base"} {
		write(p+name+"/.gitkeep", "")
	}
	for _, d := range []string{p, task} {
		write(d+"README.md", "# Sample")
		write(d+"AGENTS.md", "# Read")
	}
	write(p+"vaibe.yaml", `schema: {kind: Project, version: 1.0}
name: Demo
created: "2026-01-02"
status: active
members: [vaibe-os]
`)
	const start = `schema: {kind: Task, version: 1.0}
name: Sample
project: demo
id: "001"
priority: medium
created: "2026-01-02"
assignee: vaibe-os
reviewer: null
source_message: {sender: "7", message_id: "8", server: "https://team.test"}
`
	const pending = `status: in-progress
review: {decision: pending, version: v1}
`
	const closed = `status: completed
completed: "2026-01-03"
result_version: v1
`
	const decision = `review: {decision: accepted, version: v1, by: owner, evidence: "Approved v1 in the review"}
`
	guard := func(want string) { t.Helper(); run(want, "instance", "guards") }
	card := func(s string) { write(task+"vaibe.yaml", s) }
	card(start + pending)
	write(task+"results/v1/note.md", "")
	guard("empty result")
	write(task+"results/v1/note.md", "verified")
	guard("")
	run("", "schema", "validate")
	card(start + closed)
	guard("completion requires acceptance")
	card(start + closed + decision)
	guard("")
	run("", "schema", "validate")
	card(start + closed + strings.Replace(decision, "by: owner", "by: vaibe-os", 1))
	guard("human review evidence")
	card(strings.ReplaceAll(start+closed+decision, "v1", "inline"))
	guard("document inline")
	write(task+"README.md", "## Результаты выполнения\nChanged settings in settings.md")
	guard("")
	card(strings.Replace(start, "assignee: vaibe-os\n", "", 1) + pending)
	guard("assignee")
	card(strings.Replace(start, "assignee: vaibe-os", "assignee: не назначен", 1) + pending)
	guard("")
	card(strings.Replace(start, "assignee: vaibe-os", "assignee: outsider", 1) + pending)
	guard("assignee")
	card(start + pending)
	archived := p + "tasks/000-archive/002-old/"
	write(archived+"README.md", "# Prior")
	write(archived+"AGENTS.md", "# Prior")
	old := strings.Replace(start, "001", "002", 1) + "status: cancelled\n"
	write(archived+"vaibe.yaml", old)
	guard("duplicate message")
	write(archived+"vaibe.yaml", strings.Replace(old, `sender: "7"`, `sender: "6"`, 1))
	guard("")
	for _, file := range []string{"README.md", "AGENTS.md"} {
		name := "members/vaibe-os/" + file
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		write(name, "[Broken](missing.md)")
		guard(name)
		write(name, string(b))
	}
	guard("")
}
