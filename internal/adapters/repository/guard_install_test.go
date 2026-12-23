package repository

import (
	"os"
	"path/filepath"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestEditorSchemaChecksNeverWrite(t *testing.T) {
	root := schemaFixture(t)
	file := filepath.Join(root, ".vaibe", "var", "schemas", "vaibe.schema.yaml")
	guard := entity.Guard{ID: "schema-drift", Check: "schema-drift", Severity: "error"}
	check := func(want int) {
		t.Helper()
		got, err := (Guards{}).Check(t.Context(), root, guard)
		if err != nil || len(got) != want || want > 0 && got[0].Recommendation != "schema-build" {
			t.Fatalf("%v %v", got, err)
		}
	}
	check(1)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("check created file")
	}
	if err := BuildSchemas(root); err != nil {
		t.Fatal(err)
	}
	check(0)
	if err := os.WriteFile(file, []byte("stale"), 0644); err != nil {
		t.Fatal(err)
	}
	check(1)
	if b, err := os.ReadFile(file); err != nil || string(b) != "stale" {
		t.Fatal("check changed file")
	}
}

func TestUnexpectedSourceNeedsReview(t *testing.T) {
	root := schemaFixture(t)
	marker := filepath.Join(root, ".vaibe/packages/different", sourceFile)
	if err := os.WriteFile(marker, []byte("unknown"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := (Guards{}).Check(t.Context(), root, entity.Guard{ID: "package-integrity", Check: "package-integrity"})
	if err != nil || len(got) == 0 || got[len(got)-1].Recommendation != "review" {
		t.Fatalf("%v %v", got, err)
	}
}
