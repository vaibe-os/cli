package repository

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"vaibe-os/cli/internal/entity"
)

func TestProjectIntegrityFindsDuplicateArchivedIDAndWrongStatus(t *testing.T) {
	tree := fstest.MapFS{
		"projects/demo/vaibe.yaml": {Data: []byte("schema: {kind: Project, version: 1.0}\nname: Demo\ncreated: \"2026-12-01\"\nstatus: active\nmembers: [vaibe-os, maya]\n")},
	}
	for _, username := range []string{"vaibe-os", "maya"} {
		card := "members/" + username
		tree[card+"/README.md"] = &fstest.MapFile{}
		tree[card+"/AGENTS.md"] = &fstest.MapFile{}
		tree[card+"/vaibe.yaml"] = &fstest.MapFile{Data: []byte("schema: {kind: Member, version: 1.0}\nusername: " + username + "\n")}
	}
	for _, folder := range []string{"meetings", "source-materials", "knowledge-base"} {
		tree["projects/demo/"+folder+"/.gitkeep"] = &fstest.MapFile{}
	}
	for _, folder := range []string{"projects/demo", "projects/demo/tasks/001-first", "projects/demo/tasks/000-archive/001-second"} {
		tree[folder+"/README.md"] = &fstest.MapFile{}
		tree[folder+"/AGENTS.md"] = &fstest.MapFile{}
		if folder != "projects/demo" {
			tree[folder+"/vaibe.yaml"] = &fstest.MapFile{Data: []byte(`schema: {kind: Task, version: 1.0}
name: Test
id: "001"
project: demo
created: "2026-12-01"
status: открыта
priority: Средний
assignee: vaibe-os
reviewer: maya
`)}
		}
	}
	results, err := checkProjects(context.Background(), tree, entity.Guard{ID: "test", Severity: "error"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || !strings.Contains(results[0].Message, "duplicate task number") ||
		!strings.Contains(results[1].Message, "archived status") {
		t.Fatalf("unexpected findings: %+v", results)
	}
	task := tree["projects/demo/tasks/001-first/vaibe.yaml"]
	task.Data = []byte(strings.ReplaceAll(string(task.Data), "reviewer: maya", "reviewer: outsider"))
	results, err = checkProjects(context.Background(), tree, entity.Guard{ID: "test", Severity: "error"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || !strings.Contains(results[0].Message, `reviewer "outsider" must be listed`) {
		t.Fatalf("unexpected findings with a reviewer outside the project: %+v", results)
	}
}

func TestPortablePathsChecksDirectoryCaseAndWindowsDevices(t *testing.T) {
	f := findings{guard: entity.Guard{ID: "test"}}
	checkPortableNames("Projects/one.md\x00projects/two.md\x00normal/CON.txt\x00normal/valid.md\x00", &f)
	if len(f.items) != 2 || f.items[0].Path != "projects" || f.items[1].Path != "normal/CON.txt" {
		t.Fatalf("unexpected findings: %+v", f.items)
	}
}
