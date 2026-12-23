package repository

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

const RelayDirectory = ".vaibe/var/relay"

type RelayPaths struct {
	Root  string
	State string
}

func ResolveRelayPaths(start, override string) RelayPaths {
	root := start
	for dir := start; ; dir = filepath.Dir(dir) {
		kind, err := RelayManifestKind(dir)
		if !errors.Is(err, os.ErrNotExist) {
			if err == nil && kind == "Relay" {
				root = dir
			}
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if override != "" {
		return RelayPaths{Root: root, State: ResolveRelayDirectory(start, override)}
	}
	if HasRelayState(root) {
		return RelayPaths{Root: root, State: root}
	}
	return RelayPaths{Root: root, State: ResolveRelayDirectory(root, "")}
}

func RelayManifestKind(root string) (string, error) {
	filename := filepath.Join(root, "vaibe.yaml")
	data, err := readRegularNetworkFile(filename)
	if err != nil {
		return "", err
	}
	var manifest struct{ Schema localNetworkSchema }
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("read %s: %w", filename, err)
	}
	return manifest.Schema.Kind, nil
}

func (paths RelayPaths) WriteManifest(value any) error {
	return writeNetworkState(filepath.Join(paths.Root, "vaibe.yaml"), "Relay", value, true)
}

func (paths RelayPaths) IgnoreState() error {
	relative, err := filepath.Rel(paths.Root, paths.State)
	if err != nil || !filepath.IsLocal(relative) {
		return nil
	}
	var patterns []string
	if relative == "." {
		patterns = []string{"/tls.crt", "/tls.key", "/ca.crt", "/relay.db", "/relay.db-*", "/relay.log", "/process.yaml",
			"/process.json", "/.process.lock/", "/.config.lock/", "/relay.yaml", "/coordinator.json", "!/vaibe.yaml"}
	} else {
		name := filepath.ToSlash(relative)
		if strings.ContainsAny(name, "\r\n") {
			return errors.New("relay state directory name must fit on one line")
		}
		name = strings.NewReplacer("\\", "\\\\", "*", "\\*", "?", "\\?", "[", "\\[").Replace(name)
		patterns = []string{"/" + name + "/"}
	}
	return appendIgnorePatterns(paths.Root, patterns...)
}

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
