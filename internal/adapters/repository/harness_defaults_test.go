package repository

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	native "vaibe-os/cli/internal/drivers/harness"
	"vaibe-os/cli/internal/usecase/harness"
)

func TestHarnessInstallCreatesDefaultInstructionsForSkillsOnly(t *testing.T) {
	for _, test := range []struct{ name, instructions, skill string }{
		{"claude", "CLAUDE.md", ".claude/skills/example/SKILL.md"},
		{"codex", "AGENTS.md", ".agents/skills/example/SKILL.md"},
		{"cursor", "AGENTS.md", ".cursor/skills/example/SKILL.md"},
		{"kilo", "AGENTS.md", ".kilo/skills/example/SKILL.md"},
		{"kimi", ".kimi-code/AGENTS.md", ".kimi-code/skills/example/SKILL.md"},
		{"kodik", "AGENTS.md", ".kodik/skills/example/SKILL.md"},
		{"opencode", "AGENTS.md", ".opencode/skills/example/SKILL.md"},
		{"qwen", "QWEN.md", ".qwen/skills/example/SKILL.md"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeWorkspaceFiles(t, root, map[string]string{
				"vaibe.yaml": "schema: {kind: Instance, version: 1.0}\nname: example\n",
				".vaibe/instance/skills/example/SKILL.md": "# Example skill\n",
			})
			if err := harness.Change(Instances{}, root, test.name, false); err != nil {
				t.Fatal(err)
			}
			if err := harness.Install(Instances{}, Resources{}, native.Renderer{}, HarnessFiles{}, root, false); err != nil {
				t.Fatal(err)
			}
			for _, filename := range []string{test.instructions, test.skill} {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(filename))); err != nil {
					t.Errorf("missing generated %s: %v", filename, err)
				}
			}
			ignore, err := os.ReadFile(filepath.Join(root, ".gitignore"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(ignore), "/"+test.instructions+"\n") {
				t.Errorf("generated %s is missing from .gitignore", test.instructions)
			}
		})
	}
}

func TestHarnessInstallRespectsExplicitNativeRules(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: example
harnesses:
  cursor:
    enabled: true
    options: {use_rules: true}
`,
		".vaibe/instance/rules/example/RULE.md": "# Example rule\n",
	})
	if err := harness.Install(Instances{}, Resources{}, native.Renderer{}, HarnessFiles{}, root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".cursor", "rules", "2-999-example.mdc")); err != nil {
		t.Errorf("missing generated Cursor rule: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected no shared instructions, got %v", err)
	}
}
