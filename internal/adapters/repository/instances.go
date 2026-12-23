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

	for _, directory := range []string{"skills", "rules", "agents", "mcps", "commands", "guards", "schemas", "scripts"} {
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
	Core         string `yaml:"core,omitempty"`
	Dependencies []string
}

func (Instances) Save(target string, instance entity.Instance) error {
	if len(instance.Dependencies) == 0 {
		return errors.New("missing core dependency")
	}
	folder := filepath.Join(target, ".vaibe", "packages", "core")
	name, err := readPackageName(folder)
	if err != nil {
		return err
	}
	if name != "core" {
		dest := filepath.Join(filepath.Dir(folder), name)
		if err := os.Rename(folder, dest); err != nil {
			return err
		}
		folder = dest
	}
	if err := rejectNestedGit(folder); err != nil {
		return err
	}
	if err := copyStarter(folder, target); err != nil {
		return err
	}
	manifest := instanceManifest{Name: instance.Name, Core: instance.Dependencies[0], Dependencies: instance.Dependencies[1:]}
	manifest.Schema.Kind = "Instance"
	manifest.Schema.Version = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1.0"}
	data, err := yaml.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := recordSource(folder, instance.Dependencies[0]); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte("/.vaibe/packages/\n/.vaibe/var/schemas/\n/AGENTS.md\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, "vaibe.yaml"), data, 0o644)
}

func (Instances) Remove(target string) error {
	return os.RemoveAll(target)
}

// copyStarter only runs during creation. A core may omit the guide.
func copyStarter(folder, target string) error {
	const name = "GETTING_STARTED.md"
	w, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer w.Close()
	data, err := readNative(w, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(target, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}
