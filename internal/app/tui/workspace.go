package tui

import (
	"path/filepath"

	"vaibe-os/cli/internal/adapters/repository"
)

func workspaceMenu(tree *command, directory, relayOverride string) (*command, string) {
	relay := tree.child("relay")
	relayPath := repository.ResolveRelayDirectory(directory, relayOverride)
	directRelay := relayOverride == "" && repository.HasRelayState(directory)
	if directRelay {
		relayPath = directory
	}
	if relayOverride != "" || directRelay {
		setRelayDirectory(relay, relayPath)
		if repository.HasRelayState(relayPath) {
			return relay, "Relay / " + filepath.Base(directory)
		}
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
		if repository.HasRelayState(relayPath) {
			return relay, "Relay / " + filepath.Base(directory)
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
