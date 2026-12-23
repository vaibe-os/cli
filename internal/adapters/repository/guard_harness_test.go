package repository

import (
	"strings"
	"testing"

	"vaibe-os/cli/internal/drivers/harness"
	"vaibe-os/cli/internal/entity"
)

func TestHarnessDriftReportsMissingAndModifiedNativeFiles(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: workspace
harnesses:
  cursor:
    enabled: true
    options: {use_rules: true, use_full: true}
`,
		".vaibe/instance/rules/missing/RULE.md":  "Missing native rule\n",
		".vaibe/instance/rules/modified/RULE.md": "Canonical rule\n",
		".cursor/rules/2-999-modified.mdc":       "Manual edit\n",
	})
	guard := entity.Guard{ID: "harness-drift", Check: "harness-drift", Severity: "error", Workspace: true}
	result, err := (Guards{Renderer: harness.Renderer{}}).Check(t.Context(), root, guard)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 {
		t.Fatalf("findings = %+v, want one missing and one modified rule", result)
	}
	if result[0].Path != ".cursor/rules/2-999-missing.mdc" || !strings.Contains(result[0].Message, "missing") ||
		result[1].Path != ".cursor/rules/2-999-modified.mdc" || !strings.Contains(result[1].Message, "differs from the canon") {
		t.Errorf("unexpected findings: %+v", result)
	}
}
