package agent

import (
	"context"
	"fmt"
	"slices"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func Examples(action string) string {
	return fmt.Sprintf("  vaibe agent %[1]s codex\n  vaibe agent %[1]s claude\n  vaibe agent %[1]s codex claude", action)
}

func Main(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() == 0 {
		return fmt.Errorf("specify at least one profile. Run one of these commands\n%s", Examples(cmd.Name))
	}
	names := cmd.Args().Slice()
	for _, name := range names {
		if !slices.Contains([]string{"codex", "claude"}, name) {
			return fmt.Errorf("unknown profile %q. Run one of these commands\n%s", name, Examples(cmd.Name))
		}
	}
	for _, name := range names {
		if err := repository.ConfigureAgent(name, cmd.Name == "uninstall"); err != nil {
			return err
		}
		fmt.Fprintf(cmd.Writer, "%s: %s complete. Open a new session to reload user instructions.\n", name, cmd.Name)
	}
	return nil
}
