package repository

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func schemaFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	const base = ".vaibe/packages/different/"
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml":                          "schema: {kind: Instance}\ncore: github.com/example/base@v1\n",
		base + sourceFile:                     "github.com/example/base@v1",
		base + "vaibe.yaml":                   "schema: {kind: Package}\nname: different\nprotocol: 1\nprotected_rules: [private]\npackage: {schemas: {directory: ./schemas/}}\n",
		base + "schemas/instance.schema.yaml": "properties: {schema: {properties: {kind: {const: Instance}}}}\n",
		base + "schemas/card.schema.yaml": `
type: object
properties:
  schema: {properties: {kind: {const: Card}}}
  status:
    allOf: [{$ref: '#/definitions/state'}]
    x-legacy-values: {old: active}
definitions: {state: {enum: [active, done]}}
required: [status]
additionalProperties: false
`,
		"cards/example/vaibe.yaml":                  "schema: {kind: Card}\nstatus: old\n",
		".vaibe/instance/schemas/local.schema.yaml": "x-extends: Card\nproperties: {notes: {type: string}}\n",
	})
	return root
}

func TestSchemaMigrationAndDiscovery(t *testing.T) {
	root := schemaFixture(t)
	file := filepath.Join(root, "cards/example/vaibe.yaml")
	if found, err := (Instances{}).Find(filepath.Dir(file)); err != nil || found != root {
		t.Fatalf("root %s: %v", found, err)
	}
	r, err := LoadSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Validate([]byte("schema: {kind: Card}\nstatus: done\nnotes: test")); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"status: typo", "status: done\nnotes: 3", "status: old", "status: done\nstatus: active"} {
		if err = r.Validate([]byte("schema: {kind: Card}\n" + value)); err == nil {
			t.Fatalf("accepted %s", value)
		}
	}
	for _, apply := range []bool{false, true, true} {
		before, _ := os.ReadFile(file)
		got, err := r.Migrate(root, apply)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := os.ReadFile(file)
		expect := bytes.Contains(before, []byte("old"))
		if expect != (len(got) == 1) || (!bytes.Equal(before, after)) != (apply && expect) {
			t.Fatalf("unexpected migration %v: %s", got, after)
		}
	}
	writeWorkspaceFiles(t, root, map[string]string{".vaibe/instance/rules/private/RULE.md": "shadow"})
	if _, err = (Resources{}).Load(root); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("policy: %v", err)
	}
}

func TestSchemaConflictPreservesBundle(t *testing.T) {
	root := schemaFixture(t)
	if err := BuildSchemas(root); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, ".vaibe/var/schemas/vaibe.schema.yaml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, definition := range []string{
		"x-extends: Card\nproperties: {status: {type: string}}",
		"properties: {schema: {properties: {kind: {const: Card}}}}",
		"x-extends: Card\nproperties: {bad: {$ref: 'https://example.invalid/s'}}",
	} {
		writeWorkspaceFiles(t, root, map[string]string{".vaibe/instance/schemas/conflict.schema.yaml": definition})
		if err := BuildSchemas(root); err == nil {
			t.Fatal("expected invalid schema")
		}
		after, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("bundle changed: %v", err)
		}
	}
}

func TestUnknownStatusAbortsMigration(t *testing.T) {
	root := schemaFixture(t)
	writeWorkspaceFiles(t, root, map[string]string{"z/vaibe.yaml": "schema: {kind: Card}\nstatus: unexpected\n"})
	r, err := LoadSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Migrate(root, true); err == nil {
		t.Fatal("expected error")
	}
	data, err := os.ReadFile(filepath.Join(root, "cards/example/vaibe.yaml"))
	if err != nil || !bytes.Contains(data, []byte("old")) {
		t.Fatal("partial migration")
	}
}

func TestMigrationRollsBackOnWriteFailure(t *testing.T) {
	root := schemaFixture(t)
	writeWorkspaceFiles(t, root, map[string]string{"z/vaibe.yaml": "schema: {kind: Card}\nstatus: old\n", "z/vaibe.yaml.migrating": "busy"})
	r, err := LoadSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Migrate(root, true); err == nil {
		t.Fatal("expected blocked second edit")
	}
	for _, file := range []string{"cards/example/vaibe.yaml", "z/vaibe.yaml"} {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || !bytes.Contains(b, []byte("status: old")) {
			t.Fatalf("rollback of %s: %v", file, err)
		}
	}
}

func TestExplicitCoreUsesNamedSourceOnUpdate(t *testing.T) {
	root := schemaFixture(t)
	repo := Instances{}
	if err := repo.SetDependency(root, -1, "github.com/example/tools@v1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetDependency(root, 0, "github.com/example/base@v2"); err != nil {
		t.Fatal(err)
	}
	deps, err := repo.Dependencies(root)
	if err != nil || len(deps) != 2 || deps[0] != "github.com/example/base@v2" || deps[1] != "github.com/example/tools@v1" {
		t.Fatalf("unexpected dependencies %v: %v", deps, err)
	}
}
