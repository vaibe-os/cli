package harness

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	native "vaibe-os/cli/internal/drivers/harness"
	"vaibe-os/cli/internal/usecase/harness"
)

func Available(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return fmt.Errorf("usage: vaibe harness available")
	}
	for _, name := range harness.Available() {
		if _, err := fmt.Fprintln(cmd.Writer, name); err != nil {
			return err
		}
	}
	return nil
}

func List(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return fmt.Errorf("usage: vaibe harness list")
	}
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	instances := repository.Instances{}
	root, err := instances.Find(start)
	if err != nil {
		return err
	}
	configured, err := instances.Harnesses(root)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(configured)) {
		status := "disabled"
		if configured[name].Enabled {
			status = "enabled"
		}
		if _, err := fmt.Fprintf(cmd.Writer, "%s\t%s\n", name, status); err != nil {
			return err
		}
	}
	return nil
}

func Add(_ context.Context, cmd *cli.Command) error {
	return change(cmd, false)
}

func Delete(_ context.Context, cmd *cli.Command) error {
	return change(cmd, true)
}

func change(cmd *cli.Command, remove bool) error {
	if cmd.NArg() != 1 || cmd.Args().First() == "" {
		return fmt.Errorf("usage: vaibe harness %s <harness>", cmd.Name)
	}
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	return harness.Change(repository.Instances{}, start, cmd.Args().First(), remove)
}

func Install(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return fmt.Errorf("usage: vaibe harness install")
	}
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	return installFiles(start, false)
}

func InstallIfEnabled(start string) error {
	return installFiles(start, true)
}

func installFiles(start string, enabledOnly bool) error {
	return harness.Install(repository.Instances{}, repository.Resources{}, native.Renderer{}, repository.HarnessFiles{}, start, enabledOnly)
}
