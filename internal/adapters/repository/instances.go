package repository

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type Instances struct{}

func (repository Instances) Create(target string) (packages string, err error) {
	if err := os.Mkdir(target, 0o755); err != nil {
		return "", fmt.Errorf("create instance folder: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, repository.Remove(target))
		}
	}()

	for _, directory := range []string{"skills", "rules", "agents", "mcps", "commands", "guards"} {
		keep := filepath.Join(target, ".vaibe", "instance", directory, ".gitkeep")
		if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return "", err
		}
	}

	packages = filepath.Join(target, ".vaibe", "packages")
	if err := os.Mkdir(packages, 0o755); err != nil {
		return "", err
	}
	return packages, nil
}

type instanceManifest struct {
	Schema struct {
		Kind    string
		Version yaml.Node
	}
	Name         string
	Dependencies []string
}

func (Instances) Save(target string, instance entity.Instance) error {
	manifest := instanceManifest{Name: instance.Name, Dependencies: instance.Dependencies}
	manifest.Schema.Kind = "Instance"
	manifest.Schema.Version = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1.0"}
	data, err := yaml.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := recordSource(filepath.Join(target, ".vaibe", "packages", "core"), instance.Dependencies[0]); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte("/.vaibe/packages/\n/AGENTS.md\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, "vaibe.yaml"), data, 0o644)
}

func (Instances) Remove(target string) error {
	return os.RemoveAll(target)
}
