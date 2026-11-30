package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/harness"
)

type Renderer struct{}

func (Renderer) Render(name string, config entity.Harness, resources []entity.Resource) (map[string][]byte, error) {
	files := make(map[string][]byte)
	directory := "." + name
	servers := make(map[string]any)
	var sharedRules strings.Builder
	var kiloRules []string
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
			rule := string(body)
			if !config.UseFull {
				target := path.Join(harness.VariantDirectory, name, "rules", resource.Name+".md")
				files[target] = body
				rule = ruleReference(resource, target)
			}
			switch {
			case !config.UseRules:
				sharedRules.WriteString(rule)
				if config.UseFull {
					sharedRules.WriteString("\n\n")
				}
			case name == "cursor":
				description := resource.Summary
				if config.UseFull {
					description = ""
				}
				header, err := yaml.Marshal(struct {
					Description string `yaml:"description,omitempty"`
					AlwaysApply bool   `yaml:"alwaysApply"`
				}{description, true})
				if err != nil {
					return nil, err
				}
				files[path.Join(directory, "rules", resource.Name+".mdc")] = []byte("---\n" + string(header) + "---\n\n" + rule)
			case name == "kilo":
				target := path.Join(directory, "rules", resource.Name+".md")
				files[target] = []byte(rule)
				kiloRules = append(kiloRules, target)
			}
		case "skill":
			for filename, content := range resource.Files {
				if filename == resource.Main {
					continue
				}
				if strings.EqualFold(path.Ext(filename), ".md") {
					var err error
					content, err = renderConditions(content, name)
					if err != nil {
						return nil, fmt.Errorf("skill %q, %s: %w", resource.Name, filename, err)
					}
				}
				files[path.Join(directory, "skills", resource.Name, filename)] = content
			}
			target := path.Join(directory, "skills", resource.Name, "SKILL.md")
			if _, exists := files[target]; exists {
				return nil, fmt.Errorf("skill %q has conflicting SKILL.md", resource.Name)
			}
			skill, err := markdown(resource, body)
			if err != nil {
				return nil, err
			}
			files[target] = skill
		case "agent", "command":
			content, err := markdown(resource, body)
			if err != nil {
				return nil, err
			}
			files[path.Join(directory, resource.Kind+"s", resource.Name+".md")] = content
		case "mcp":
			server, err := mcpConfig(name, body)
			if err != nil {
				return nil, fmt.Errorf("MCP %q: %w", resource.Name, err)
			}
			servers[resource.Name] = server
		}
	}
	if sharedRules.Len() > 0 {
		files["AGENTS.md"] = []byte("# vAIbe-OS rules\n\n" + sharedRules.String())
	}
	target, key := ".cursor/mcp.json", "mcpServers"
	settings := make(map[string]any)
	if name == "kilo" {
		target, key = ".kilo/kilo.json", "mcp"
		if len(kiloRules) > 0 {
			settings["instructions"] = kiloRules
		}
	}
	if len(servers) > 0 {
		settings[key] = servers
	}
	if len(settings) > 0 {
		data, err := json.MarshalIndent(settings, "", "  ")
		if err != nil {
			return nil, err
		}
		files[target] = append(data, '\n')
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
	description := resource.Summary
	if description == "" {
		description = resource.Name
	}
	metadata := map[string]string{"description": description}
	if resource.Kind == "agent" || resource.Kind == "skill" {
		metadata["name"] = resource.Name
	}
	header, err := yaml.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	return append([]byte("---\n"+string(header)+"---\n\n"), body...), nil
}

func mcpConfig(name string, data []byte) (any, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var config struct {
		Command string
		Args    []string
		Env     map[string]string
		URL     string
		Headers map[string]string
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if (config.Command == "") == (config.URL == "") {
		return nil, fmt.Errorf("expected exactly one of command or url")
	}
	if name == "cursor" {
		return raw, nil
	}
	if config.Command != "" {
		server := map[string]any{"type": "local", "command": append([]string{config.Command}, config.Args...)}
		if len(config.Env) > 0 {
			server["environment"] = config.Env
		}
		return server, nil
	}
	server := map[string]any{"type": "remote", "url": config.URL}
	if len(config.Headers) > 0 {
		server["headers"] = config.Headers
	}
	return server, nil
}
