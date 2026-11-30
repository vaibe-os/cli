package repository

import (
	"os"
	"slices"
	"testing"
)

func TestMergeKiloSettingsUpdatesGeneratedInstructionsAndKeepsManualSettings(t *testing.T) {
	root := t.TempDir()
	const old = `{"instructions":[".kilo/rules/0-900-core.md"]}`
	const current = `{"instructions":[".kilo/rules/0-900-core.md","manual.md"],"custom":true}`
	const desired = `{"instructions":[".kilo/rules/0-010-core.md",".kilo/rules/1-005-extension.md"]}`
	writeWorkspaceFiles(t, root, map[string]string{kiloSnapshot: old})
	workspace, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()

	merged, err := mergeKiloSettings(workspace, []byte(current), []byte(desired), map[string]string{
		kiloSnapshot: digest([]byte(old)),
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := kiloObject(merged.content)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := kiloInstructions(settings)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".kilo/rules/0-010-core.md", ".kilo/rules/1-005-extension.md", "manual.md"}
	if !slices.Equal(rules, want) || settings["custom"] != true {
		t.Errorf("merged settings = %+v, want instructions %v and custom setting", settings, want)
	}
	snapshot, err := kiloObject(merged.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	managed, err := kiloInstructions(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(managed, want[:2]) {
		t.Errorf("managed instructions = %v, want %v", managed, want[:2])
	}
}
