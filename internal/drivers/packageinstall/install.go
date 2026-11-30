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

func (Installer) TracksBranch(ctx context.Context, source entity.PackageSource) (bool, error) {
	if source.Revision == "" {
		return !source.Local, nil
	}
	branch := "refs/heads/" + source.Revision
	tag := "refs/tags/" + source.Revision
	output, err := exec.CommandContext(ctx, "git", "ls-remote", "--refs", "--", source.Location, branch, tag).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return false, fmt.Errorf("resolve Git revision %q: %w\n%s", source.Revision, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return false, fmt.Errorf("resolve Git revision %q: %w", source.Revision, err)
	}
	foundTag := false
	for line := range strings.SplitSeq(string(output), "\n") {
		_, ref, _ := strings.Cut(line, "\t")
		if ref == branch {
			return true, nil
		}
		foundTag = foundTag || ref == tag
	}
	if foundTag {
		return false, nil
	}
	return false, fmt.Errorf("Git revision %q was not found as a branch or tag", source.Revision)
}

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
			return errors.New("instance folder must be outside the local package")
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
