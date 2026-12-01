package network

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func teamProcessPath(root string) string {
	return filepath.Join(root, repository.NetworkDirectory, "team-process.yaml")
}

func runTeamDaemon(ctx context.Context, cmd *cli.Command) error {
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	return runDaemon(ctx, teamProcessPath(root), func(ctx context.Context, ready func() error) error {
		return teamServe(ctx, cmd, ready)
	})
}

func TeamStart(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe team start [--foreground]")
	}
	if cmd.Bool("foreground") {
		return runTeamDaemon(ctx, cmd)
	}
	instance, _, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	instance.store.Close()
	path := teamProcessPath(instance.root)
	unlock, err := lockProcess(filepath.Join(filepath.Dir(path), ".team-process.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return launchDaemon(ctx, cmd, instance.root, path, filepath.Join(filepath.Dir(path), "team.log"), "Team mailbox",
		[]string{"team", "start", "--foreground"})
}

func TeamStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe team stop")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	path := teamProcessPath(root)
	unlock, err := lockProcess(filepath.Join(filepath.Dir(path), ".team-process.lock"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if unlock != nil {
		defer unlock()
	}
	return stopDaemon(ctx, cmd.Writer, path, "Team mailbox")
}
