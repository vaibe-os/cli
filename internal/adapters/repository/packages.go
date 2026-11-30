package repository

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

const sourceFile = ".vaibe-package-source"

var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type Packages struct {
	Installer interface {
		Install(ctx context.Context, source entity.PackageSource, destination string) error
	}
}

func (packages Packages) Ensure(ctx context.Context, root string, source entity.PackageSource, legacyCore bool) error {
	cache := filepath.Join(root, ".vaibe", "packages")
	entries, err := os.ReadDir(cache)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !packageName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(cache, entry.Name())
		record, err := os.ReadFile(filepath.Join(path, sourceFile))
		if errors.Is(err, fs.ErrNotExist) {
			if legacyCore && entry.Name() == "core" {
				if name, err := readPackageName(path); err == nil && name == "core" {
					return recordSource(path, source.Dependency)
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		if string(record) == source.Dependency {
			if name, err := readPackageName(path); err == nil && name == entry.Name() {
				return nil
			}
			return fmt.Errorf("invalid cached package at %s", path)
		}
	}

	stage, err := os.MkdirTemp(cache, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	path := filepath.Join(stage, "package")
	if err := packages.Installer.Install(ctx, source, path); err != nil {
		return err
	}
	name, err := readPackageName(path)
	if err != nil {
		return err
	}
	destination := filepath.Join(cache, name)
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("package %q is already installed from another source", name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := recordSource(path, source.Dependency); err != nil {
		return err
	}
	return os.Rename(path, destination)
}

func readPackageName(path string) (string, error) {
	manifest := filepath.Join(path, "vaibe.yaml")
	info, err := os.Lstat(manifest)
	if err != nil {
		return "", fmt.Errorf("read package manifest: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("package vaibe.yaml must be a regular file")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return "", err
	}
	var declaration struct {
		Schema struct{ Kind string }
		Name   string
	}
	if err := yaml.Unmarshal(data, &declaration); err != nil {
		return "", fmt.Errorf("read package manifest: %w", err)
	}
	if declaration.Schema.Kind != "Package" || !packageName.MatchString(declaration.Name) {
		return "", errors.New("package vaibe.yaml must declare a Package with a valid name")
	}
	return declaration.Name, nil
}

func recordSource(path, dependency string) error {
	file, err := os.OpenFile(filepath.Join(path, sourceFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(dependency)
	return errors.Join(writeErr, file.Close())
}
