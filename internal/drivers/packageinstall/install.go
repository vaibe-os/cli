package packageinstall

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"vaibe-os/cli/internal/entity"
)

type Installer struct{}

func (Installer) Install(ctx context.Context, source entity.PackageSource, destination string) error {
	if source.Local && source.Revision == "" {
		root, err := filepath.EvalSymlinks(source.Location)
		if err != nil {
			return err
		}
		parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, parent)
		if err != nil {
			return err
		}
		if relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return errors.New("instance folder must be outside the local core package")
		}
		return os.CopyFS(destination, packageFS{os.DirFS(root)})
	}

	args := []string{"clone", "--depth", "1", "--no-local"}
	if source.Revision != "" {
		args = append(args, "--branch", source.Revision)
	}
	args = append(args, "--", source.Location, destination)
	output, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
	if err != nil {
		if message := strings.TrimSpace(string(output)); message != "" {
			return fmt.Errorf("git clone: %w\n%s", err, message)
		}
		return fmt.Errorf("git clone: %w", err)
	}
	return os.RemoveAll(filepath.Join(destination, ".git"))
}

type packageFS struct {
	fs.FS
}

func (source packageFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(source.FS, name)
	if err != nil {
		return nil, err
	}
	files := entries[:0]
	for _, entry := range entries {
		if entry.Name() != ".git" {
			files = append(files, entry)
		}
	}
	return files, nil
}
