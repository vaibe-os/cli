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
	dir, err := relayDirectory(cmd)
	if err != nil {
		return err
	}
	if cmd.String("config") == "" {
		if _, err := loadRelay(dir); err != nil {
			return fmt.Errorf("initialize the relay first: %w", err)
		}
	}
	path := filepath.Join(dir, "process.yaml")
	if cmd.Bool("foreground") {
		return runDaemon(ctx, path, func(ctx context.Context, ready func() error) error {
			return relayServe(ctx, cmd, ready)
		})
	}
	if err := privateDirectory(dir); err != nil {
		return err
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
		[]string{"relay", "start", "--foreground", "--state-dir", dir}, "listen", "config", "tls-cert", "tls-key", "tls-ca")
}

func RelayStop(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay stop")
	}
	dir, err := relayDirectory(cmd)
	if err != nil {
		return err
	}
	unlock, err := lockProcess(filepath.Join(dir, ".process.lock"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if unlock != nil {
		defer unlock()
	}
	return stopDaemon(ctx, cmd.Writer, filepath.Join(dir, "process.yaml"), "Relay")
}

func relayDirectory(cmd *cli.Command) (string, error) {
	start, err := os.Getwd()
	if err != nil {
		return "", err
	}
	var override string
	if cmd.IsSet("state-dir") {
		override = cmd.String("state-dir")
		if override == "" {
			return "", errors.New("--state-dir must not be empty")
		}
	}
	return repository.ResolveRelayDirectory(start, override), nil
}

func RelayStatus(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay status")
	}
	dir, err := relayDirectory(cmd)
	if err != nil {
		return err
	}
	state, err := relayStatus(ctx, dir, repository.ReadLegacyNetworkState)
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

func InspectRelay(ctx context.Context, dir string) (RelayState, error) {
	return relayStatus(ctx, dir, repository.InspectNetworkState)
}

func relayStatus(ctx context.Context, dir string, readState stateReader) (RelayState, error) {
	state, err := readRelay(dir, readState)
	initialized := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return RelayState{}, err
	}
	running, err := daemonRunning(ctx, filepath.Join(dir, "process.yaml"))
	return RelayState{relayConfig: state, Initialized: initialized, Running: running}, err
}
