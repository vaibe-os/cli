package installpackage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/harness"
	"vaibe-os/cli/internal/drivers/packageinstall"
	install "vaibe-os/cli/internal/usecase/packageinstall"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() > 1 || (cmd.NArg() == 1 && strings.TrimSpace(cmd.Args().First()) == "") {
		return errors.New("usage: vaibe package install [<source>[@<revision>]]")
	}
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := install.Install(ctx, repository.Instances{}, repository.Packages{Installer: packageinstall.Installer{}}, start, cmd.Args().First()); err != nil {
		return err
	}
	if err := harness.InstallIfEnabled(start); err != nil {
		return fmt.Errorf("package installation succeeded, but harness installation failed: %w", err)
	}
	return nil
}
