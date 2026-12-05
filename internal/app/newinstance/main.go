package newinstance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	appharness "vaibe-os/cli/internal/app/harness"
	"vaibe-os/cli/internal/drivers/packageinstall"
	"vaibe-os/cli/internal/usecase/harness"
	"vaibe-os/cli/internal/usecase/instance"
	install "vaibe-os/cli/internal/usecase/packageinstall"
	"vaibe-os/cli/internal/usecase/packagesource"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 || strings.TrimSpace(cmd.Args().First()) == "" {
		return errors.New("usage: vaibe instance new [options] <folder>")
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
	return instance.Create(ctx, instances, installer, cmd.Args().First(), cmd.String("name"), cmd.String("core"),
		func(ctx context.Context, start, root string) error {
			for _, source := range packages {
				err := install.InstallAt(ctx, instances, repository.Packages{Installer: installer}, root, start, packagesource.ResolveOfficialPackage(source))
				if err != nil {
					return err
				}
			}
			for _, name := range harnesses {
				if err := instances.SetHarness(root, name, false); err != nil {
					return err
				}
			}
			if len(harnesses) != 0 {
				return appharness.InstallIfEnabled(root)
			}
			return nil
		})
}
