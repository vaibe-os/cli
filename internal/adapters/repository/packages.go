package repository

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/packagesource"
)

const sourceFile = ".vaibe-package-source"

var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

type Packages struct {
	Installer interface {
		Install(ctx context.Context, source entity.PackageSource, destination string) error
		TracksBranch(ctx context.Context, source entity.PackageSource) (bool, error)
	}
}

// InstalledPackageNames lists locally installed dependencies, including when others are missing.
func InstalledPackageNames(root string) ([]string, error) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	roots, err := activePackageRoots(workspace.FS(), root)
	var missing *missingPackageError
	if err != nil && !errors.As(err, &missing) {
		return nil, err
	}
	names := make([]string, 0, len(roots))
	for _, root := range roots {
		names = append(names, path.Base(root))
	}
	return names, nil
}

func (packages Packages) Ensure(ctx context.Context, root string, source entity.PackageSource, legacyCore bool, active map[string]bool, replacing string, save func() error) error {
	if save == nil {
		save = func() error { return nil }
	}
	cache := filepath.Join(root, ".vaibe", "packages")
	entries, err := os.ReadDir(cache)
	if err != nil {
		return err
	}
	var installed string
	var replacementName string
	var adoptLegacyCore bool
	for _, entry := range entries {
		if !entry.IsDir() || !packageName.MatchString(entry.Name()) {
			continue
		}
		path := filepath.Join(cache, entry.Name())
		if err := rejectNestedGit(path); err != nil {
			return err
		}
		record, err := os.ReadFile(filepath.Join(path, sourceFile))
		if errors.Is(err, fs.ErrNotExist) {
			if legacyCore && entry.Name() == "core" {
				if name, err := readPackageName(path); err == nil && name == "core" {
					installed = entry.Name()
					adoptLegacyCore = true
					break
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		if replacing != "" && string(record) == replacing {
			replacementName = entry.Name()
		}
		if string(record) == source.Dependency {
			if name, err := readPackageName(path); err == nil && name == entry.Name() {
				installed = entry.Name()
				break
			}
			return fmt.Errorf("invalid cached package at %s", path)
		}
	}

	if installed != "" {
		tracksBranch, err := packages.Installer.TracksBranch(ctx, source)
		if err != nil {
			return err
		}
		if !tracksBranch {
			if adoptLegacyCore {
				return recordSource(filepath.Join(cache, installed), source.Dependency)
			}
			return savePackage(root, installed, save)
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
	if err := rejectNestedGit(path); err != nil {
		return err
	}
	name, err := readPackageName(path)
	if err != nil {
		return err
	}
	if active != nil {
		if err := preflightSchemas(root, path, name); err != nil {
			return err
		}
	}
	expected := installed
	if expected == "" {
		expected = replacementName
	}
	if expected != "" && name != expected {
		return fmt.Errorf("package name changed from %q to %q", expected, name)
	}
	destination := filepath.Join(cache, name)
	if installed == "" {
		if _, err := os.Lstat(destination); err == nil {
			record, readErr := os.ReadFile(filepath.Join(destination, sourceFile))
			cached, parseErr := packagesource.Parse(string(record), root, root)
			if readErr != nil || parseErr != nil || cached.Location != source.Location ||
				(active[cached.Dependency] && cached.Dependency != replacing) {
				return fmt.Errorf("package %q is already installed from another source or active revision", name)
			}
			installed = name
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := recordSource(path, source.Dependency); err != nil {
		return err
	}
	if installed == "" {
		if err := os.Rename(path, destination); err != nil {
			return err
		}
		if err := savePackage(root, name, save); err != nil {
			return errors.Join(err, os.RemoveAll(destination))
		}
		return nil
	}

	backup, err := os.MkdirTemp(cache, ".backup-*")
	if err != nil {
		return err
	}
	previous := filepath.Join(backup, "package")
	if err := os.Rename(destination, previous); err != nil {
		return errors.Join(err, os.Remove(backup))
	}
	if err := os.Rename(path, destination); err != nil {
		if restoreErr := os.Rename(previous, destination); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore package from %s: %w", previous, restoreErr))
		}
		return errors.Join(err, os.Remove(backup))
	}
	if err := savePackage(root, name, save); err != nil {
		if moveErr := os.Rename(destination, path); moveErr != nil {
			return errors.Join(err, fmt.Errorf("move replacement aside to restore package from %s: %w", previous, moveErr))
		}
		if restoreErr := os.Rename(previous, destination); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore package from %s: %w", previous, restoreErr))
		}
		return errors.Join(err, os.Remove(backup))
	}
	return os.RemoveAll(backup)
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
		Schema   struct{ Kind string }
		Name     string
		Protocol int
	}
	if err := yaml.Unmarshal(data, &declaration); err != nil {
		return "", fmt.Errorf("read package manifest: %w", err)
	}
	if declaration.Protocol != 0 && declaration.Protocol != 1 {
		return "", fmt.Errorf("unsupported package protocol %d", declaration.Protocol)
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
