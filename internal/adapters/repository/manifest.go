package repository

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

func (Instances) Find(start string) (string, error) {
	for dir := start; ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, "vaibe.yaml")
		data, err := os.ReadFile(path)
		if err == nil {
			var declaration struct{ Schema struct{ Kind string } }
			if err := yaml.Unmarshal(data, &declaration); err != nil {
				return "", fmt.Errorf("read %s: %w", path, err)
			}
			if declaration.Schema.Kind == "Instance" || declaration.Schema.Kind == "Relay" {
				return dir, nil
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if filepath.Dir(dir) == dir {
			return "", errors.New("no vaibe.yaml found in the current directory or its parents")
		}
	}
}

func (Instances) Lock(root string) (func() error, error) {
	if _, _, err := readInstance(root); err != nil {
		return nil, err
	}
	packages := filepath.Join(root, ".vaibe", "packages")
	if err := os.MkdirAll(packages, 0o755); err != nil {
		return nil, err
	}
	lock := filepath.Join(packages, ".install-lock")
	if err := os.Mkdir(lock, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("instance is locked at %s", lock)
		}
		return nil, err
	}
	return func() error { return os.Remove(lock) }, nil
}

func readInstance(root string) (yaml.Node, []string, error) {
	path := filepath.Join(root, "vaibe.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return yaml.Node{}, nil, err
	}
	var document yaml.Node
	var manifest instanceManifest
	if err := yaml.Unmarshal(data, &document); err != nil {
		return yaml.Node{}, nil, fmt.Errorf("read %s: %w", path, err)
	}
	if err := document.Decode(&manifest); err != nil {
		return yaml.Node{}, nil, fmt.Errorf("read %s: %w", path, err)
	}
	if manifest.Schema.Kind != "Instance" || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return yaml.Node{}, nil, fmt.Errorf("%s must declare an Instance", path)
	}
	if yamlKey(document.Content[0], "core") >= 0 {
		if manifest.Core == "" {
			return yaml.Node{}, nil, errors.New("empty core source")
		}
		for _, dep := range manifest.Dependencies {
			if dep == manifest.Core {
				return yaml.Node{}, nil, errors.New("duplicate core dependency")
			}
		}
		manifest.Dependencies = append([]string{manifest.Core}, manifest.Dependencies...)
	}
	return document, manifest.Dependencies, nil
}

func (Instances) Dependencies(root string) ([]string, error) {
	_, dependencies, err := readInstance(root)
	return dependencies, err
}

func (Instances) SetDependency(root string, index int, dependency string) error {
	document, dependencies, err := readInstance(root)
	if err != nil {
		return err
	}
	if i := yamlKey(document.Content[0], "core"); i >= 0 {
		if index == 0 {
			document.Content[0].Content[i+1].Value = dependency
			return writeInstance(root, &document)
		}
		dependencies = dependencies[1:]
		if index > 0 {
			index--
		}
	}
	if index < 0 {
		index = len(dependencies)
		dependencies = append(dependencies, dependency)
	} else {
		dependencies[index] = dependency
	}
	var sequence yaml.Node
	if err := sequence.Encode(dependencies); err != nil {
		return err
	}
	mapping := document.Content[0]
	found := false
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == "dependencies" {
			value := mapping.Content[i+1]
			if value.Kind == yaml.SequenceNode {
				if index == len(value.Content) {
					value.Content = append(value.Content, sequence.Content[index])
				} else {
					node := value.Content[index]
					replacement := sequence.Content[index]
					replacement.Style = node.Style
					replacement.HeadComment, replacement.LineComment, replacement.FootComment = node.HeadComment, node.LineComment, node.FootComment
					value.Content[index] = replacement
				}
			} else {
				sequence.HeadComment, sequence.LineComment, sequence.FootComment = value.HeadComment, value.LineComment, value.FootComment
				mapping.Content[i+1] = &sequence
			}
			found = true
			break
		}
	}
	if !found {
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "dependencies"}
		mapping.Content = append(mapping.Content, key, &sequence)
	}

	return writeInstance(root, &document)
}

func writeInstance(root string, document *yaml.Node) error {
	data, err := yaml.Marshal(document)
	if err != nil {
		return err
	}
	path := filepath.Join(root, "vaibe.yaml")
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(root, ".vaibe-manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(info.Mode().Perm()); err != nil {
		file.Close()
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
