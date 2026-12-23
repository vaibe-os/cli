package repository

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadRulesOrdersByLayerThenPriority(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: workspace
dependencies:
  - github.com/example/extension@main
  - github.com/vaibe-os/core@main
`,
		".vaibe/packages/core/" + sourceFile:            "github.com/vaibe-os/core@main",
		".vaibe/packages/core/vaibe.yaml":               "schema: {kind: Package}\nname: core\n",
		".vaibe/packages/extension/" + sourceFile:       "github.com/example/extension@main",
		".vaibe/packages/extension/vaibe.yaml":          "schema: {kind: Package}\nname: extension\n",
		".vaibe/packages/stale/" + sourceFile:           "github.com/example/stale@v1",
		".vaibe/packages/stale/rules/unused/vaibe.yaml": "not: [valid",
	})
	for _, rule := range []struct{ root, name, order string }{
		{".vaibe/packages/core", "alpha", "20"},
		{".vaibe/packages/core", "zeta", "1"},
		{".vaibe/packages/extension", "extension", "0"},
		{".vaibe/instance", "default-local", ""},
		{".vaibe/instance", "local", "0"},
	} {
		dir := rule.root + "/rules/" + rule.name
		files := map[string]string{dir + "/RULE.md": "Rule body\n"}
		if rule.order != "" {
			files[dir+"/vaibe.yaml"] = "rule: {order: " + rule.order + "}\n"
		}
		writeWorkspaceFiles(t, root, files)
	}

	resources, err := (Resources{}).Load(root)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(resources))
	for _, resource := range resources {
		names = append(names, resource.Name)
	}
	want := []string{"zeta", "alpha", "extension", "local", "default-local"}
	if !slices.Equal(names, want) {
		t.Errorf("rule order = %v, want %v", names, want)
	}
}

func TestLoadRulesRejectsShadowingCoreOntology(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml":                             "schema: {kind: Instance}\nname: workspace\n",
		".vaibe/instance/rules/ontology/RULE.md": "Replacement rule\n",
	})
	if _, err := (Resources{}).Load(root); err == nil || !strings.Contains(err.Error(), `rule "ontology" is reserved for core`) {
		t.Fatalf("got %v, want a reserved rule error", err)
	}
}

func writeWorkspaceFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
