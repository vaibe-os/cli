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
	AddDependency(root, dependency string) error
}

type Cache interface {
	Ensure(ctx context.Context, root string, source entity.PackageSource, legacyCore bool) error
}

func Install(ctx context.Context, repository Repository, cache Cache, start, dependency string) (err error) {
	root, err := repository.Find(start)
	if err != nil {
		return err
	}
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
	if dependency == "" {
		for i, declared := range dependencies {
			source, err := packagesource.Parse(declared, root, root)
			if err != nil {
				return fmt.Errorf("invalid dependency %q: %w", declared, err)
			}
			if err := cache.Ensure(ctx, root, source, i == 0); err != nil {
				return fmt.Errorf("install %q: %w", source.Dependency, err)
			}
		}
		return nil
	}

	source, err := packagesource.Parse(dependency, start, root)
	if err != nil {
		return err
	}
	for i, declared := range dependencies {
		existing, err := packagesource.Parse(declared, root, root)
		if err != nil {
			return fmt.Errorf("invalid dependency %q: %w", declared, err)
		}
		if existing.Dependency == source.Dependency {
			return cache.Ensure(ctx, root, source, i == 0)
		}
	}
	if err := cache.Ensure(ctx, root, source, false); err != nil {
		return fmt.Errorf("install %q: %w", source.Dependency, err)
	}
	return repository.AddDependency(root, source.Dependency)
}
