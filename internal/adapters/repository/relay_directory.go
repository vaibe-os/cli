package repository

import (
	"errors"
	"os"
	"path/filepath"
)

const RelayDirectory = ".vaibe/var/relay"

func ResolveRelayDirectory(start, override string) string {
	if override != "" {
		if filepath.IsAbs(override) {
			return filepath.Clean(override)
		}
		return filepath.Join(start, override)
	}
	directory := filepath.Join(start, RelayDirectory)
	if _, err := os.Stat(directory); errors.Is(err, os.ErrNotExist) {
		legacy := filepath.Join(start, ".vaibe-relay")
		if info, err := os.Stat(legacy); err == nil && info.IsDir() {
			return legacy
		}
	}
	return directory
}

func HasRelayState(directory string) bool {
	for _, name := range []string{"relay.yaml", "coordinator.json", "relay.db"} {
		if info, err := os.Stat(filepath.Join(directory, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}
