package installpackage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"vaibe-os/cli/internal/app/overview"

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
	root, err := (repository.Instances{}).Find(start)
	if err != nil {
		return err
	}
	if err = repository.BuildSchemas(root); err != nil {
		return fmt.Errorf("package installed, schema build failed: %w. Resolve the schema conflict, then run vaibe schema build and vaibe harness install", err)
	}
	if err := harness.InstallIfEnabled(start); err != nil {
		return &HarnessInstallError{Err: err}
	}
	configured, err := (repository.Instances{}).Harnesses(root)
	if err != nil {
		return err
	}
	var enabled []string
	for name, h := range configured {
		if h.Enabled {
			enabled = append(enabled, name)
		}
	}
	slices.Sort(enabled)
	if len(enabled) == 0 {
		_, err = fmt.Fprintln(cmd.Writer, "Packages installed. No harness enabled. See vaibe harness available.")
	} else {
		_, err = fmt.Fprintf(cmd.Writer, "Packages installed. Updated instructions for %s.\n", strings.Join(enabled, ", "))
	}
	if err != nil {
		return err
	}
	return overview.Show(cmd.Writer, root, false)
}

// HarnessInstallError reports a generation failure after dependencies have been installed.
type HarnessInstallError struct{ Err error }

func (e *HarnessInstallError) Error() string {
	return "package installation succeeded, but harness installation failed: " + e.Err.Error() + ". Preserve any edited files, resolve the conflict and run vaibe harness install"
}

func (e *HarnessInstallError) Unwrap() error { return e.Err }
