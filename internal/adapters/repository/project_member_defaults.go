package repository

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const defaultProjectMember = "vaibe-os"

func savePackage(root, name string, save func() error) error {
	if name != "project-management" {
		return save()
	}
	created, err := ensureDefaultProjectMember(root)
	if err != nil {
		return fmt.Errorf("install default project member: %w", err)
	}
	if err := save(); err != nil {
		if created != "" {
			return errors.Join(err, os.RemoveAll(created))
		}
		return err
	}
	return nil
}

func ensureDefaultProjectMember(root string) (string, error) {
	members := filepath.Join(root, "members")
	if err := os.Mkdir(members, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(members)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("members must be a directory")
	}
	card := filepath.Join(members, defaultProjectMember)
	info, err = os.Lstat(card)
	if err == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("%s must be a directory", card)
		}
		for _, name := range []string{"README.md", "AGENTS.md", "vaibe.yaml"} {
			file, err := os.Lstat(filepath.Join(card, name))
			if err != nil {
				return "", err
			}
			if !file.Mode().IsRegular() {
				return "", fmt.Errorf("%s must be a regular file", filepath.Join(card, name))
			}
		}
		return "", nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	stage, err := os.MkdirTemp(members, ".install-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for name, content := range map[string]string{
		"README.md":  "# vAIbe-OS\n\nThe AI agent that works with this instance. Projects can assign it work through the `vaibe-os` username.\n",
		"AGENTS.md":  "# vAIbe-OS — agent instructions\n\nRead [README.md](README.md) for context and [vaibe.yaml](vaibe.yaml) for the member record. Follow the owning project's instructions when working on a task.\n",
		"vaibe.yaml": "schema:\n  kind: Member\n  version: 1.0\nusername: vaibe-os\nfirst_name: vAIbe\nlast_name: OS\nrole: internal\ncontacts: []\n",
	} {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(stage, card); err != nil {
		return "", err
	}
	return card, nil
}
