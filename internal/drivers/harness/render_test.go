package harness

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

func TestRenderCursorRuleAndSkillLink(t *testing.T) {
	rule := entity.Resource{
		Kind: "rule", Name: "guide", Main: "RULE.md", Summary: "A short guide.",
		Source: ".vaibe/instance/rules/guide/RULE.md", RuleLayer: entity.InstanceRuleLayer, RuleOrder: 5,
		Files: map[string][]byte{"RULE.md": []byte(`<!-- IF harness == cursor -->
Cursor instructions
<!-- ELSE -->
Other instructions
<!-- ENDIF -->
`)},
	}
	skill := entity.Resource{
		Kind: "skill", Name: "example", Main: "SKILL.md",
		Source: ".vaibe/instance/skills/example/SKILL.md",
		Files:  map[string][]byte{"SKILL.md": []byte("[Guide](../../rules/guide/RULE.md#details)\n")},
	}
	const native = ".cursor/rules/2-005-guide.mdc"
	const variant = ".vaibe/var/harnesses/cursor/rules/guide.md"
	for _, tc := range []struct {
		name, ruleFile, link string
		full                 bool
	}{
		{name: "summary links to rendered variant", ruleFile: variant, link: "../../../" + variant},
		{name: "full links to native rule", full: true, ruleFile: native, link: "../../rules/2-005-guide.mdc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := (Renderer{}).Render("cursor", entity.Harness{UseRules: true, UseFull: tc.full}, []entity.Resource{rule, skill})
			if err != nil {
				t.Fatal(err)
			}
			header, _, err := splitFrontmatter(files[native].Content)
			if err != nil {
				t.Fatal(err)
			}
			var metadata struct {
				Description string `yaml:"description"`
				AlwaysApply bool   `yaml:"alwaysApply"`
			}
			if err := yaml.Unmarshal(header, &metadata); err != nil {
				t.Fatal(err)
			}
			if metadata.Description != rule.Summary || !metadata.AlwaysApply {
				t.Errorf("Cursor frontmatter = %+v, want description %q and alwaysApply: true", metadata, rule.Summary)
			}
			body := string(files[tc.ruleFile].Content)
			if !strings.Contains(body, "Cursor instructions\n") || strings.Contains(body, "Other instructions") || strings.Contains(body, "<!--") {
				t.Errorf("unexpected rendered rule in %s: %q", tc.ruleFile, body)
			}
			if !tc.full {
				body := string(files[native].Content)
				if !strings.Contains(body, rule.Summary) || !strings.Contains(body, variant) || strings.Contains(body, "Cursor instructions") {
					t.Errorf("unexpected native summary: %q", body)
				}
			}
			skillPath := ".cursor/skills/example/SKILL.md"
			if got := string(files[skillPath].Content); !strings.Contains(got, "[Guide]("+tc.link+"#details)") {
				t.Errorf("skill link does not point to %s: %q", tc.link, got)
			}
		})
	}
}

func TestRenderKiloPreservesRuleOrder(t *testing.T) {
	var resources []entity.Resource
	for _, rule := range []struct {
		name  string
		layer entity.RuleLayer
		order int
	}{
		{"zeta", entity.CoreRuleLayer, 2},
		{"alpha", entity.CoreRuleLayer, 10},
		{"extension", entity.PackageRuleLayer, 0},
		{"local", entity.InstanceRuleLayer, 0},
	} {
		resources = append(resources, entity.Resource{
			Kind: "rule", Name: rule.name, Main: "RULE.md", Source: path.Join("rules", rule.name, "RULE.md"),
			RuleLayer: rule.layer, RuleOrder: rule.order,
			Files: map[string][]byte{"RULE.md": []byte(rule.name + " instructions\n")},
		})
	}
	renderer := Renderer{}
	files, err := renderer.Render("kilo", entity.Harness{UseRules: true, UseFull: true}, resources)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct{ Instructions []string }
	if err := json.Unmarshal(files[".kilo/kilo.json"].Content, &settings); err != nil {
		t.Fatal(err)
	}
	want := []string{".kilo/rules/0-002-zeta.md", ".kilo/rules/0-010-alpha.md", ".kilo/rules/1-000-extension.md", ".kilo/rules/2-000-local.md"}
	if !slices.Equal(settings.Instructions, want) {
		t.Errorf("Kilo instructions = %v, want %v", settings.Instructions, want)
	}

	files, err = renderer.Render("kilo", entity.Harness{UseFull: true}, resources)
	if err != nil {
		t.Fatal(err)
	}
	body := string(files["AGENTS.md"].Content)
	last := -1
	for _, rule := range resources {
		next := strings.Index(body, rule.Name+" instructions")
		if next <= last {
			t.Fatalf("rule %s is missing or out of order in AGENTS.md: %q", rule.Name, body)
		}
		last = next
	}
}
