package repository

import (
	"os"
	"path/filepath"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestNativeHarnessWindowsPaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Проекты ADR")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"core", "project-management", "project-management"} {
		files := map[string]entity.HarnessFile{
			"AGENTS.md":                      {Content: []byte(body)},
			".kodik/skills/example/SKILL.md": {Content: []byte(body)},
		}
		if err := (HarnessFiles{}).Apply(root, files); err != nil {
			t.Fatal(err)
		}
		for name := range files {
			data, err := os.ReadFile(filepath.Join(root, name))
			if err != nil || string(data) != body {
				t.Fatalf("%s: %q, %v", name, data, err)
			}
		}
	}
	if leftovers, err := filepath.Glob(filepath.Join(root, ".vaibe-harness-*")); err != nil || len(leftovers) > 0 {
		t.Fatalf("temporary files %v, %v", leftovers, err)
	}
}
