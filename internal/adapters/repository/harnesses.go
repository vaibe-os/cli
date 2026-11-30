package repository

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type harnessConfig struct {
	Enabled bool
	Options struct {
		UseRules bool `yaml:"use_rules"`
		UseFull  bool `yaml:"use_full"`
	}
}

func (Instances) Harnesses(root string) (map[string]entity.Harness, error) {
	document, _, err := readInstance(root)
	if err != nil {
		return nil, err
	}
	var config struct{ Harnesses map[string]harnessConfig }
	if err := document.Decode(&config); err != nil {
		return nil, fmt.Errorf("read harness configuration: %w", err)
	}
	harnesses := make(map[string]entity.Harness, len(config.Harnesses))
	for name, harness := range config.Harnesses {
		harnesses[name] = entity.Harness{
			Enabled: harness.Enabled, UseRules: harness.Options.UseRules, UseFull: harness.Options.UseFull,
		}
	}
	return harnesses, nil
}

func (Instances) SetHarness(root, name string, remove bool) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "harnesses")
	harnesses := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if index < 0 && !remove {
		mapping.Content = append(mapping.Content, yamlString("harnesses"), harnesses)
	} else if index >= 0 {
		existing := mapping.Content[index+1]
		if existing.Tag == "!!null" && !remove {
			mapping.Content[index+1] = harnesses
		} else if existing.Kind == yaml.MappingNode {
			harnesses = existing
		} else if existing.Tag != "!!null" {
			return fmt.Errorf("harnesses must be a mapping")
		}
	}

	index = yamlKey(harnesses, name)
	if remove {
		if index < 0 {
			return fmt.Errorf("harness %q is not configured", name)
		}
		harnesses.Content = append(harnesses.Content[:index], harnesses.Content[index+2:]...)
		return writeInstance(root, &document)
	}

	config := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	switch {
	case index < 0:
		harnesses.Content = append(harnesses.Content, yamlString(name), config)
	case harnesses.Content[index+1].Kind == yaml.MappingNode:
		config = harnesses.Content[index+1]
	default:
		return fmt.Errorf("harness %q must be a mapping", name)
	}
	enabled := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}
	if index := yamlKey(config, "enabled"); index >= 0 {
		if config.Content[index+1].Tag == "!!bool" && config.Content[index+1].Value == "true" {
			return nil
		}
		config.Content[index+1] = enabled
	} else {
		config.Content = append(config.Content, yamlString("enabled"), enabled)
	}
	return writeInstance(root, &document)
}

func yamlKey(node *yaml.Node, key string) int {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func yamlString(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
