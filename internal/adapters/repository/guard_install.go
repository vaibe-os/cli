package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"vaibe-os/cli/internal/entity"
)

func (f *findings) advise(file, message, action string) {
	f.add(file, message)
	f.items[len(f.items)-1].Recommendation = action
}

func checkSchemaDrift(w *os.Root, g entity.Guard) ([]entity.GuardFinding, error) {
	r, err := LoadSchemas(w.Name())
	if err != nil {
		return nil, err
	}
	if len(r.Kinds) == 0 {
		return nil, nil
	}
	want, err := json.MarshalIndent(r.bundle, "", "  ")
	if err != nil {
		return nil, err
	}
	const file = ".vaibe/var/schemas/vaibe.schema.yaml"
	got, err := readNative(w, file)
	f := findings{guard: g}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		f.advise(file, "editor schema is missing", "schema-build")
	case err != nil:
		return nil, err
	case !bytes.Equal(got, want):
		f.advise(file, "editor schema is out of date", "schema-build")
	}
	return f.items, nil
}

func rejectNestedGit(folder string) error {
	if _, err := os.Lstat(filepath.Join(folder, ".git")); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("nested Git repository in %s; preserve local changes and review the package before installing", folder)
	}
	return nil
}

func checkPackageIntegrity(w *os.Root, g entity.Guard) ([]entity.GuardFinding, error) {
	const cache = ".vaibe/packages"
	f := findings{guard: g}
	roots, err := activePackageRoots(w.FS(), w.Name())
	var missing *missingPackageError
	if err != nil && !errors.As(err, &missing) {
		return nil, err
	}
	if missing != nil {
		f.advise("vaibe.yaml", missing.Error(), "package-install")
	}
	entries, err := optionalEntries(w.FS(), cache)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	for _, dir := range roots {
		active[dir] = true
	}
	for _, entry := range entries {
		if !packageName.MatchString(entry.Name()) {
			continue
		}
		dir := path.Join(cache, entry.Name())
		if entry.Type()&fs.ModeSymlink != 0 {
			f.advise(dir, "unexpected package symlink", "review")
			continue
		}
		if !entry.IsDir() {
			continue
		}
		if err := rejectNestedGit(filepath.Join(w.Name(), dir)); err != nil {
			f.advise(dir, "nested Git repository or unreadable Git metadata; preserve the package", "review")
		}
		marker, err := readNative(w, path.Join(dir, sourceFile))
		if err != nil || strings.TrimSpace(string(marker)) == "" {
			f.advise(dir, "package source marker missing or unreadable", "review")
			continue
		}
		if !active[dir] {
			f.advise(dir, "cached source does not match an active dependency; review unused packages", "review")
			continue
		}
		name, err := readPackageName(filepath.Join(w.Name(), dir))
		if err != nil || name != entry.Name() {
			f.advise(dir, "invalid package manifest or directory name", "review")
		}
	}
	return f.items, nil
}
