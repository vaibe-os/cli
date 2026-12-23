package repository

import (
	"slices"
	"strings"
	"testing"
)

func TestDiscoverGuardsUsesActivePackagesAndLocalDefinitions(t *testing.T) {
	root := t.TempDir()
	guard := `schema: {kind: Guard, version: 1.0}
name: links
summary: Verify Markdown links.
version: 1.0.0
guard:
  check: internal-links
  severity: warning
  options: {scope: workspace}
`
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: workspace
dependencies:
  - github.com/vaibe-os/core@main
  - github.com/example/missing@main
`,
		".vaibe/packages/core/" + sourceFile:             "github.com/vaibe-os/core@main",
		".vaibe/packages/core/vaibe.yaml":                "package: {guards: {directory: checks}}\n",
		".vaibe/packages/core/checks/links/vaibe.yaml":   guard,
		".vaibe/packages/core/guards/ignored/vaibe.yaml": "invalid",
		".vaibe/packages/stale/" + sourceFile:            "github.com/example/stale@main",
		".vaibe/packages/stale/guards/links/vaibe.yaml":  guard,
		".vaibe/instance/guards/broken/vaibe.yaml":       strings.Replace(guard, "name: links", "name: broken", 1) + "typo: true\n",
		".vaibe/instance/guards/links/vaibe.yaml":        strings.Replace(guard, "scope: workspace", "scope: owner", 1),
	})
	definitions, problems := (Guards{}).Discover(root)
	if len(definitions) != 2 || definitions[0].ID != "package/core/links" || definitions[1].ID != "instance/links" {
		t.Fatalf("definitions = %+v, want core and instance guards", definitions)
	}
	if !definitions[0].Workspace || !slices.Equal(definitions[0].Roots, []string{".vaibe/packages/core", ".vaibe/instance"}) {
		t.Errorf("workspace guard has unexpected scope: %+v", definitions[0])
	}
	if definitions[1].Workspace || !slices.Equal(definitions[1].Roots, []string{".vaibe/instance"}) {
		t.Errorf("owner guard has unexpected scope: %+v", definitions[1])
	}
	if len(problems) != 2 || !strings.Contains(problems[0].Message, "missing installed dependencies: github.com/example/missing@main") ||
		problems[1].Guard != "instance/broken" || !strings.Contains(problems[1].Message, "field typo") {
		t.Errorf("problems = %+v, want missing package and invalid guard errors", problems)
	}
}

func TestResourceEntrypointReportsMissingRule(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": "schema: {kind: Instance}\nname: workspace\n",
		".vaibe/instance/rules/broken/vaibe.yaml": "schema: {kind: Rule}\nrule: {main: MISSING.md}\n",
		".vaibe/instance/rules/valid/RULE.md":     "Valid rule\n",
		".vaibe/instance/guards/entrypoints/vaibe.yaml": `schema: {kind: Guard, version: 1.0}
name: entrypoints
summary: Check rule entrypoints.
version: 1.0.0
guard:
  check: resource-entrypoint
  severity: error
  options: {kind: Rule}
`,
	})
	checks := Guards{}
	definitions, problems := checks.Discover(root)
	if len(problems) != 0 || len(definitions) != 1 {
		t.Fatalf("definitions = %+v, problems = %+v", definitions, problems)
	}
	findings, err := checks.Check(t.Context(), root, definitions[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Path != ".vaibe/instance/rules/broken/MISSING.md" || findings[0].Severity != "error" {
		t.Errorf("findings = %+v, want one finding for the missing entrypoint", findings)
	}
}
