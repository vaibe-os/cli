package repository

import (
	"errors"
	"io/fs"
	"os"
	"path"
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

func TestHarnessRuleLinksFollowRenderedFiles(t *testing.T) {
	const guide = ".vaibe/packages/example/rules/guide/RULE.md"
	const member = ".vaibe/packages/example/rules/member/RULE.md"
	const codex = ".vaibe/var/harnesses/codex/rules/"
	const cursor = ".vaibe/var/harnesses/cursor/rules/"
	const reference = "[Member](.vaibe/packages/example/rules/member/RULE.md#details)"
	const relative = "[Relative](<../member/RULE.md>)"
	const other = "[Web](https://example.org/RULE.md) [Other](notes.md) [Local](#top)"
	for _, tc := range []struct {
		name, config, file, link string
	}{
		{"codex rule", "codex: {enabled: true}", codex + "guide.md", "member.md"},
		{"native summary", "cursor: {enabled: true, options: {use_rules: true}}", cursor + "guide.md", "member.md"},
		{"native full", "cursor: {enabled: true, options: {use_rules: true, use_full: true}}", ".cursor/rules/1-999-guide.mdc", "2-999-member.mdc"},
		{"inline rule copy", "codex: {enabled: true, options: {use_full: true}}", codex + "guide.md", "member.md"},
		{"inline root", "codex: {enabled: true, options: {use_full: true}}", "AGENTS.md", codex + "member.md"},
		{"nested context", "kimi: {enabled: true, options: {use_full: true}}", ".kimi-code/AGENTS.md", "../.vaibe/var/harnesses/kimi/rules/member.md"},
		{"split context", "codex: {enabled: true, options: {use_full: true}}\n  cursor: {enabled: true}", ".vaibe/var/harnesses/codex/AGENTS.md", "rules/member.md"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeWorkspaceFiles(t, root, map[string]string{
				"vaibe.yaml":                            "schema: {kind: Instance, version: 1.0}\nname: example\ndependencies: [github.com/example/example@main]\nharnesses:\n  " + tc.config + "\n",
				".vaibe/packages/example/" + sourceFile: "github.com/example/example@main",
				".vaibe/packages/example/vaibe.yaml":    "schema: {kind: Package}\nname: example\n",
				guide:                                   reference + "\n" + relative + "\n" + other + "\n",
				member:                                  "Old instructions\n",
				".vaibe/instance/rules/member/RULE.md":  "# Details\nLocal instructions\n",
			})
			files, err := harness.BuildFiles(Instances{}, Resources{}, native.Renderer{}, root)
			if err != nil {
				t.Fatal(err)
			}
			got := string(files[tc.file].Content)
			for _, want := range []string{"[Member](" + tc.link + "#details)", "[Relative](<" + tc.link + ">)", other} {
				if !strings.Contains(got, want) {
					t.Errorf("%s: expected %q in %q", tc.file, want, got)
				}
			}
			target := path.Join(path.Dir(tc.file), tc.link)
			if !strings.Contains(string(files[target].Content), "Local instructions") {
				t.Errorf("missing override in %s", target)
			}
		})
	}
}
