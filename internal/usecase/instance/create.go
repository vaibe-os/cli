package instance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/packagesource"
)

type Repository interface {
	Create(target string) (packages string, err error)
	Save(target string, instance entity.Instance) error
	Remove(target string) error
}

type PackageInstaller interface {
	Install(ctx context.Context, source entity.PackageSource, destination string) error
}

func Create(ctx context.Context, repository Repository, installer PackageInstaller, folder, name, dependency string, configure func(context.Context, string, string) error) (err error) {
	target, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	if name == "" {
		name = filepath.Base(target)
	}
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	source, err := packagesource.Parse(dependency, base, target)
	if err != nil {
		return err
	}

	packages, err := repository.Create(target)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, repository.Remove(target))
		}
	}()

	if err := installer.Install(ctx, source, filepath.Join(packages, "core")); err != nil {
		return fmt.Errorf("install core package: %w", err)
	}
	if err := repository.Save(target, entity.Instance{Name: name, Dependencies: []string{source.Dependency}}); err != nil {
		return err
	}
	if configure != nil {
		return configure(ctx, base, target)
	}
	return nil
}
