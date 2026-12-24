package newinstance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"vaibe-os/cli/internal/app/overview"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	appharness "vaibe-os/cli/internal/app/harness"
	"vaibe-os/cli/internal/drivers/packageinstall"
	"vaibe-os/cli/internal/usecase/harness"
	"vaibe-os/cli/internal/usecase/instance"
	install "vaibe-os/cli/internal/usecase/packageinstall"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 || strings.TrimSpace(cmd.Args().First()) == "" {
		return errors.New("usage: vaibe instance new [options] <folder>\nChoose a new folder. Example: vaibe instance new --harness codex --package project-management work\n" + overview.Choices + "\nReview options with vaibe instance new --help or vaibe tui")
	}
	harnesses := cmd.StringSlice("harness")
	packages := cmd.StringSlice("package")
	for _, name := range harnesses {
		if !slices.Contains(harness.Available(), name) {
			return fmt.Errorf("unsupported harness %q", name)
		}
	}
	for _, source := range packages {
		if strings.TrimSpace(source) == "" {
			return errors.New("--package requires a package name or source")
		}
	}
	instances := repository.Instances{}
	installer := packageinstall.Installer{}
	err := instance.Create(ctx, instances, installer, cmd.Args().First(), cmd.String("name"), cmd.String("core"),
		func(ctx context.Context, start, root string) error {
			for _, source := range packages {
				err := install.InstallAt(ctx, instances, repository.Packages{Installer: installer}, root, start, source)
				if err != nil {
					return err
				}
			}
			for _, name := range harnesses {
				if err := instances.SetHarness(root, name, false); err != nil {
					return err
				}
			}
			if err := repository.BuildSchemas(root); err != nil {
				return err
			}
			if len(harnesses) != 0 {
				return appharness.InstallIfEnabled(root)
			}
			return nil
		})
	if err != nil {
		return fmt.Errorf("%w. Check the source and choose an unused folder. For an existing instance run vaibe instance info inside it", err)
	}
	root, err := filepath.Abs(cmd.Args().First())
	if err != nil {
		return err
	}
	return overview.Show(cmd.Writer, root, false)
}
