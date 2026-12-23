package harness

import (
	"bytes"
	"errors"
	"path"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

func renderPrompt(name string, profile profile, resource entity.Resource, body []byte) (string, []byte, error) {
	switch {
	case resource.Kind == "agent" && name == "codex":
		metadata, prompt, err := splitFrontmatter(body)
		if err != nil {
			return "", nil, err
		}
		var agent struct {
			Name                 string `toml:"name"`
			Description          string `toml:"description"`
			Instructions         string `toml:"developer_instructions"`
			Model                string `toml:"model,omitempty"`
			ModelReasoningEffort string `yaml:"model_reasoning_effort" toml:"model_reasoning_effort,omitempty"`
		}
		if err := yaml.Unmarshal(metadata, &agent); err != nil {
			return "", nil, err
		}
		if agent.Name == "" {
			agent.Name = resource.Name
		}
		if agent.Description == "" {
			agent.Description = description(resource)
		}
		agent.Instructions = string(prompt)
		content, err := toml.Marshal(agent)
		return path.Join(profile.directory, "agents", resource.Name+".toml"), content, err
	case resource.Kind == "command" && profile.commandSkill:
		header, prompt, err := splitFrontmatter(body)
		if err != nil {
			return "", nil, err
		}
		fields := make(map[string]any)
		if err := yaml.Unmarshal(header, &fields); err != nil {
			return "", nil, err
		}
		if fields == nil {
			fields = make(map[string]any)
		}
		fields["name"] = resource.Name
		if fields["description"] == nil {
			fields["description"] = description(resource)
		}
		if name == "kodik" {
			fields["disable-model-invocation"] = true
		}
		metadata, err := yaml.Marshal(fields)
		if err != nil {
			return "", nil, err
		}
		return path.Join(profile.skills, resource.Name, "SKILL.md"), withFrontmatter(metadata, prompt), nil
	default:
		content, err := markdown(resource, body)
		return path.Join(profile.directory, resource.Kind+"s", resource.Name+".md"), content, err
	}
}

func splitFrontmatter(body []byte) (header, prompt []byte, err error) {
	first, rest, _ := bytes.Cut(body, []byte("\n"))
	if string(bytes.TrimSuffix(first, []byte("\r"))) != "---" {
		return nil, body, nil
	}
	offset := 0
	for line := range bytes.SplitAfterSeq(rest, []byte("\n")) {
		if string(bytes.TrimRight(line, "\r\n")) == "---" {
			return rest[:offset], rest[offset+len(line):], nil
		}
		offset += len(line)
	}
	return nil, nil, errors.New("unterminated Markdown frontmatter")
}

func description(resource entity.Resource) string {
	if resource.Summary != "" {
		return resource.Summary
	}
	return resource.Name
}

func withFrontmatter(header, body []byte) []byte {
	return append([]byte("---\n"+string(header)+"---\n\n"), body...)
}
