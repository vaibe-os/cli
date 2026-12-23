package network

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func teamProcessPath(root string) string {
	return filepath.Join(root, repository.NetworkDirectory, "team-process.yaml")
}

// A relay mailbox has no listening port to prevent duplicate starts. Hold
// the lifecycle lock until the control endpoint and process file are ready.
func runRelayTeamDaemon(ctx context.Context, root string, run func(context.Context, func() error) error) error {
	path := teamProcessPath(root)
	unlock, err := lockProcess(filepath.Join(filepath.Dir(path), ".team-process.lock"))
	if errors.Is(err, os.ErrNotExist) {
		return errTeamNeedsRelay
	}
	if err != nil {
		return err
	}
	release := sync.OnceFunc(unlock)
	defer release()
	return runDaemon(ctx, path, func(ctx context.Context, ready func() error) error {
		return run(ctx, func() error {
			if err := ready(); err != nil {
				return err
			}
			release()
			return nil
		})
	})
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
	instance, cfg, err := openTeamServer(ctx)
	if err != nil {
		return err
	}
	instance.store.Close()
	if cfg.Relay != nil {
		return errors.New("this mailbox uses a relay; run vaibe team serve")
	}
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
