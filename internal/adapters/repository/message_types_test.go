package repository

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestMessageTypesReadOnlyActiveDeclaredPackages(t *testing.T) {
	root := t.TempDir()
	const marker = "github.com/example/project-management@main"
	const manifest = `schema: {kind: MessageType, version: 1.0}
name: task.proposal
summary: Propose a task.
message_type: {version: 1, payload_schema: payload.schema.json}
`
	files := map[string]string{
		"vaibe.yaml": "schema: {kind: Instance, version: 1.0}\nname: test\ndependencies: [github.com/example/project-management@main, github.com/example/missing@main]\n",
		".vaibe/packages/project-management/" + sourceFile:                         marker,
		".vaibe/packages/project-management/vaibe.yaml":                            "package: {message_types: {directory: messages}}\n",
		".vaibe/packages/project-management/messages/proposal/vaibe.yaml":          manifest,
		".vaibe/packages/project-management/messages/proposal/payload.schema.json": `{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}`,
		".vaibe/packages/unrelated/" + sourceFile:                                  "github.com/example/unrelated@main",
		".vaibe/packages/unrelated/vaibe.yaml":                                     "package: {message_types: {directory: missing}}\n",
	}
	writeWorkspaceFiles(t, root, files)
	types, err := LoadMessageTypes(root)
	if err != nil {
		t.Fatal(err)
	}
	key := entity.MessageType{Package: "project-management", Name: "task.proposal", Version: 1}
	list := types.List()
	if len(list) != 1 || list[0].MessageType != key {
		t.Fatalf("types = %+v", list)
	}
	if found, err := types.Validate(key, json.RawMessage(`{"title":"hello"}`)); !found || err != nil {
		t.Fatalf("valid payload = %v, %v", found, err)
	}
	if found, err := types.Validate(key, json.RawMessage(`{}`)); !found || err == nil {
		t.Fatalf("invalid payload = %v, %v", found, err)
	}
	if found, err := types.Validate(entity.MessageType{Package: key.Package, Name: key.Name, Version: 2}, json.RawMessage(`{}`)); found || err != nil {
		t.Fatalf("unknown version = %v, %v", found, err)
	}

	writeWorkspaceFiles(t, root, map[string]string{
		".vaibe/packages/project-management/messages/proposal/payload.schema.json": `{"$ref":"https://example.invalid/remote.json"}`,
	})
	if _, err := LoadMessageTypes(root); err == nil || !strings.Contains(err.Error(), "external schema references are disabled") {
		t.Fatalf("remote schema error = %v", err)
	}

	filename := filepath.Join(root, ".vaibe/packages/project-management/messages/proposal/payload.schema.json")
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "vaibe.yaml"), filename); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMessageTypes(root); err == nil || !strings.Contains(err.Error(), "cannot traverse symlinks") {
		t.Fatalf("symlinked schema error = %v", err)
	}
}
