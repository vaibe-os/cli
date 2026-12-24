package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func Main(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() == 0 {
		return errors.New("choose codex, claude or both. No user files changed")
	}
	names := cmd.Args().Slice()
	for _, name := range names {
		if !slices.Contains([]string{"codex", "claude"}, name) {
			return fmt.Errorf("unknown user integration %q. Choose codex or claude", name)
		}
	}
	for _, name := range names {
		if err := repository.ConfigureAgent(name, cmd.Name == "remove"); err != nil {
			return err
		}
		fmt.Fprintf(cmd.Writer, "%s: %s complete. Open a new session to reload user instructions.\n", name, cmd.Name)
	}
	return nil
}
