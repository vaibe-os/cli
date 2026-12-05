package packageinstall

import (
	"context"
	"fmt"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/packagesource"
)

type Repository interface {
	Find(start string) (string, error)
	Lock(root string) (unlock func() error, err error)
	Dependencies(root string) ([]string, error)
	SetDependency(root string, index int, dependency string) error
}

type Cache interface {
	Ensure(ctx context.Context, root string, source entity.PackageSource, legacyCore bool, active map[string]bool, replacing string, save func() error) error
}

func Install(ctx context.Context, repository Repository, cache Cache, start, dependency string) (err error) {
	root, err := repository.Find(start)
	if err != nil {
		return err
	}
	return InstallAt(ctx, repository, cache, root, start, dependency)
}

func InstallAt(ctx context.Context, repository Repository, cache Cache, root, start, dependency string) (err error) {
	unlock, err := repository.Lock(root)
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); err == nil {
			err = unlockErr
		}
	}()

	dependencies, err := repository.Dependencies(root)
	if err != nil {
		return err
	}
	sources := make([]entity.PackageSource, 0, len(dependencies))
	active := make(map[string]bool, len(dependencies))
	for _, declared := range dependencies {
		source, err := packagesource.Parse(declared, root, root)
		if err != nil {
			return fmt.Errorf("invalid dependency %q: %w", declared, err)
		}
		sources = append(sources, source)
		active[source.Dependency] = true
	}

	if dependency == "" {
		for i, source := range sources {
			if err := cache.Ensure(ctx, root, source, i == 0, active, "", nil); err != nil {
				return fmt.Errorf("install %q: %w", source.Dependency, err)
			}
		}
		return nil
	}

	source, err := packagesource.Parse(packagesource.ResolveOfficialPackage(dependency), start, root)
	if err != nil {
		return err
	}
	index := -1
	replacing := ""
	for i, existing := range sources {
		if existing.Location != source.Location {
			continue
		}
		if index >= 0 {
			return fmt.Errorf("multiple dependencies use package source %q", source.Location)
		}
		index, replacing = i, existing.Dependency
	}
	var save func() error
	if replacing != source.Dependency {
		save = func() error { return repository.SetDependency(root, index, source.Dependency) }
	}
	if err := cache.Ensure(ctx, root, source, index == 0 && save == nil, active, replacing, save); err != nil {
		return fmt.Errorf("install %q: %w", source.Dependency, err)
	}
	return nil
}
