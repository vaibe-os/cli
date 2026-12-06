package network

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func RelayStart(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay start [--foreground]")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	if cmd.String("config") == "" && !cmd.IsSet("listen") && !cmd.IsSet("endpoint") {
		if _, err := loadRelay(paths); err != nil {
			return fmt.Errorf("initialize the relay or set --listen or --endpoint: %w", err)
		}
	}
	dir := paths.State
	if err := privateDirectory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "process.yaml")
	if cmd.Bool("foreground") {
		return runDaemon(ctx, path, func(ctx context.Context, ready func() error) error {
			return relayServe(ctx, cmd, ready)
		})
	}
	unlock, err := lockProcess(filepath.Join(dir, ".process.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	workdir, err := os.Getwd()
	if err != nil {
		return err
	}
	return launchDaemon(ctx, cmd, workdir, path, filepath.Join(dir, "relay.log"), "Relay",
		[]string{"relay", "start", "--foreground", "--state-dir", dir}, "listen", "endpoint", "config", "tls-cert", "tls-key", "tls-ca")
}

func RelayStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay stop")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	unlock, err := lockProcess(filepath.Join(paths.State, ".process.lock"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if unlock != nil {
		defer unlock()
	}
	return stopDaemon(ctx, cmd.Writer, filepath.Join(paths.State, "process.yaml"), "Relay")
}

func relayPaths(cmd *cli.Command) (repository.RelayPaths, error) {
	start, err := os.Getwd()
	if err != nil {
		return repository.RelayPaths{}, err
	}
	var override string
	if cmd.IsSet("state-dir") {
		override = cmd.String("state-dir")
		if override == "" {
			return repository.RelayPaths{}, errors.New("--state-dir must not be empty")
		}
	}
	return repository.ResolveRelayPaths(start, override), nil
}

func RelayStatus(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay status")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	state, err := InspectRelay(ctx, paths)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, state)
}

type RelayState struct {
	relayConfig
	Initialized bool `json:"initialized"`
	Running     bool `json:"running"`
}

func InspectRelay(ctx context.Context, paths repository.RelayPaths) (RelayState, error) {
	state, err := loadRelay(paths)
	initialized := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return RelayState{}, err
	}
	running, err := daemonRunning(ctx, filepath.Join(paths.State, "process.yaml"))
	return RelayState{relayConfig: state, Initialized: initialized, Running: running}, err
}
