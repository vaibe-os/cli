package packageinstall

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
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
		if err := os.CopyFS(destination, packageFS{os.DirFS(root)}); err != nil {
			return err
		}
		// A local source can include uncommitted changes. Identify the copied files.
		h := sha256.New()
		err = filepath.WalkDir(destination, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(destination, path)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%s\x00%d\x00%d\x00", filepath.ToSlash(rel), info.Mode()&(os.ModeType|0111), info.Size())
			if !info.Mode().IsRegular() {
				if info.Mode()&os.ModeSymlink == 0 {
					return fmt.Errorf("unsupported file %s", rel)
				}
				link, e := os.Readlink(path)
				if e == nil {
					fmt.Fprint(h, link)
				}
				return e
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			defer file.Close()
			_, err = io.Copy(h, file)
			return err
		})
		if err != nil {
			return err
		}
		return recordRevision(destination, fmt.Sprintf("local sha256:%x", h.Sum(nil)))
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
	head, err := exec.CommandContext(ctx, "git", "-C", destination, "rev-parse", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("identify package revision: %w", err)
	}
	if err = recordRevision(destination, strings.TrimSpace(string(head))); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(destination, ".git"))
}

func recordRevision(dir, value string) error {
	f, err := os.OpenFile(filepath.Join(dir, ".vaibe-package-revision"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, value)
	return errors.Join(err, f.Close())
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
