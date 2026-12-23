package harness

import (
	"bytes"
	"fmt"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type Renderer struct{}

func (Renderer) Render(name string, config entity.Harness, resources []entity.Resource) (map[string]entity.HarnessFile, error) {
	files := make(map[string]entity.HarnessFile)
	profile := profiles[name]
	ruleTargets := ruleLinkTargets(name, profile, config, resources)
	servers := make(map[string]any)
	var sharedRules strings.Builder
	var registeredRules []string
	for _, resource := range resources {
		body := resource.Files[resource.Main]
		if resource.Kind != "mcp" {
			var err error
			body, err = renderConditions(body, name)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", resource.Source, err)
			}
		}
		switch resource.Kind {
		case "rule":
			native := nativeRulePath(profile, config, resource)
			target := ruleTargets[resource.Source]
			rendered := rewriteRuleLinks(body, resource.Source, target, ruleTargets)
			if native != target {
				files[target] = entity.HarnessFile{Content: rendered}
			}
			rule := ruleReference(resource, target)
			if config.UseFull {
				if native == "" {
					// The same rule is also embedded in the harness context.
					rendered = rewriteRuleLinks(body, resource.Source, profile.context, ruleTargets)
				}
				rule = string(rendered)
			}
			if native == "" {
				sharedRules.WriteString(rule)
				if config.UseFull {
					sharedRules.WriteString("\n\n")
				}
				continue
			}
			if name == "cursor" {
				header, err := yaml.Marshal(struct {
					Description string `yaml:"description,omitempty"`
					AlwaysApply bool   `yaml:"alwaysApply"`
				}{Description: resource.Summary, AlwaysApply: true})
				if err != nil {
					return nil, err
				}
				rule = "---\n" + string(header) + "---\n\n" + rule
			}
			files[native] = entity.HarnessFile{Content: []byte(rule)}
			if profile.registerRules {
				registeredRules = append(registeredRules, native)
			}
		case "skill":
			for filename, content := range resource.Files {
				if filename == resource.Main {
					continue
				}
				target := path.Join(profile.skills, resource.Name, filename)
				if strings.EqualFold(path.Ext(filename), ".md") {
					var err error
					content, err = renderConditions(content, name)
					if err != nil {
						return nil, fmt.Errorf("skill %q, %s: %w", resource.Name, filename, err)
					}
					source := path.Join(strings.TrimSuffix(resource.Source, "/"+resource.Main), filename)
					content = rewriteRuleLinks(content, source, target, ruleTargets)
				}
				files[target] = entity.HarnessFile{Content: content, Executable: resource.ExecutableFiles[filename]}
			}
			target := path.Join(profile.skills, resource.Name, "SKILL.md")
			if _, exists := files[target]; exists {
				return nil, fmt.Errorf("skill %q has conflicting SKILL.md", resource.Name)
			}
			skill, err := markdown(resource, rewriteRuleLinks(body, resource.Source, target, ruleTargets))
			if err != nil {
				return nil, err
			}
			files[target] = entity.HarnessFile{Content: skill}
		case "agent", "command":
			target, content, err := renderPrompt(name, profile, resource, body)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", resource.Source, err)
			}
			if _, exists := files[target]; exists {
				return nil, fmt.Errorf("multiple resources generate %s", target)
			}
			files[target] = entity.HarnessFile{Content: content}
			if name == "codex" && resource.Kind == "command" {
				policy := path.Join(path.Dir(target), "agents", "openai.yaml")
				files[policy] = entity.HarnessFile{Content: []byte("policy:\n  allow_implicit_invocation: false\n")}
			}
		case "mcp":
			server, err := mcpConfig(name, body)
			if err != nil {
				return nil, fmt.Errorf("MCP %q: %w", resource.Name, err)
			}
			servers[resource.Name] = server
		}
	}
	if !profile.usesNativeRules(config) {
		files[profile.context] = entity.HarnessFile{Content: []byte("# vAIbe-OS rules\n\n" + sharedRules.String())}
	}
	if err := renderSettings(profile, servers, registeredRules, files); err != nil {
		return nil, err
	}
	return files, nil
}

func ruleReference(resource entity.Resource, target string) string {
	summary := ""
	if resource.Summary != "" {
		summary = resource.Summary + "\n\n"
	}
	return fmt.Sprintf("## %s\n\n%sRead and follow the instructions in %q.\n\n", resource.Name, summary, target)
}

func markdown(resource entity.Resource, body []byte) ([]byte, error) {
	if bytes.HasPrefix(body, []byte("---\n")) || bytes.HasPrefix(body, []byte("---\r\n")) {
		return body, nil
	}
	metadata := map[string]string{"description": description(resource)}
	if resource.Kind == "agent" || resource.Kind == "skill" {
		metadata["name"] = resource.Name
	}
	header, err := yaml.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	return withFrontmatter(header, body), nil
}
