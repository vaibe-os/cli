package tui

import (
	"path/filepath"

	"vaibe-os/cli/internal/adapters/repository"
)

func workspaceMenu(tree *command, directory, relayOverride string) (*command, string) {
	relay := tree.child("relay")
	paths := repository.ResolveRelayPaths(directory, relayOverride)
	kind, _ := repository.RelayManifestKind(paths.Root)
	hasState := repository.HasRelayState(paths.State)
	if kind == "Relay" || hasState && (relayOverride != "" || paths.State == directory) {
		setRelayDirectory(relay, paths.State)
		return relay, "Relay / " + filepath.Base(paths.Root)
	}
	if relayOverride != "" {
		setRelayDirectory(relay, paths.State)
	}

	repo := repository.Instances{}
	if relayOverride == "" {
		if root, err := repo.Find(directory); err == nil {
			if _, err := repo.Dependencies(root); err == nil {
				name, _, _ := repo.NetworkProfile(root)
				if name == "" {
					name = directory
				}
				scoped := *tree
				scoped.children = nil
				for _, item := range tree.children {
					if item.name != "relay" {
						scoped.children = append(scoped.children, item)
					}
				}
				return &scoped, name
			}
		}
		if hasState {
			return relay, "Relay / " + filepath.Base(paths.Root)
		}
	}
	scoped := *tree
	scoped.children = []*command{tree.child("instance").child("new"), relay.child("init")}
	return &scoped, directory
}

func (item *command) child(name string) *command {
	for _, sub := range item.children {
		if sub.name == name {
			return sub
		}
	}
	return nil
}

func setRelayDirectory(item *command, directory string) {
	for index, f := range item.fields {
		if f.name == "state-dir" {
			item.fields[index].defaultValue = directory
			item.fields[index].implicit = directory
		}
	}
	for _, sub := range item.children {
		setRelayDirectory(sub, directory)
	}
}
