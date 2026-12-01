package network

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"
)

func RelayStart(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network relay start [--foreground]")
	}
	dir, err := filepath.Abs(cmd.String("state-dir"))
	if err != nil {
		return err
	}
	if cmd.String("config") == "" {
		if _, err := loadCoordinator(dir); err != nil {
			return fmt.Errorf("initialize the coordinator first: %w", err)
		}
	}
	path := filepath.Join(dir, "process.json")
	if cmd.Bool("foreground") {
		return runDaemon(ctx, path, func(ctx context.Context, ready func() error) error {
			return relayServe(ctx, cmd, ready)
		})
	}
	if err := privateDirectory(dir); err != nil {
		return err
	}
	unlock, err := lockRelayProcess(dir)
	if err != nil {
		return err
	}
	defer unlock()
	workdir, err := os.Getwd()
	if err != nil {
		return err
	}
	return launchDaemon(ctx, cmd, workdir, path, filepath.Join(dir, "relay.log"), "Coordinator",
		[]string{"network", "relay", "start", "--foreground"}, "listen", "state-dir", "config", "tls-cert", "tls-key", "tls-ca")
}

func RelayStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network relay stop")
	}
	dir, err := filepath.Abs(cmd.String("state-dir"))
	if err != nil {
		return err
	}
	unlock, err := lockRelayProcess(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if unlock != nil {
		defer unlock()
	}
	return stopDaemon(ctx, cmd.Writer, filepath.Join(dir, "process.json"), "Coordinator")
}

func lockRelayProcess(dir string) (func(), error) {
	path := filepath.Join(dir, ".process.lock")
	if err := os.Mkdir(path, 0o700); err != nil {
		return nil, fmt.Errorf("lock coordinator lifecycle: %w", err)
	}
	return func() { _ = os.Remove(path) }, nil
}
