package tui

import (
	"vaibe-os/cli/internal/adapters/repository"
)

func workspaceMenu(tree *command, directory string) (*command, string) {
	repo := repository.Instances{}
	if root, e := repo.Find(directory); e == nil {
		if _, e = repo.Dependencies(root); e == nil {
			name, _, _ := repo.Profile(root)
			if name == "" {
				name = directory
			}
			scoped := *tree
			scoped.children = nil
			for _, it := range tree.children {
				if it.name != "server" && it.name != "relay" {
					scoped.children = append(scoped.children, it)
				}
			}
			return &scoped, name
		}
	}
	scoped := *tree
	scoped.children = []*command{tree.child("instance").child("new")}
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
