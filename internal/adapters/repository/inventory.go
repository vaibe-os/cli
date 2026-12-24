package repository

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PackageVersions reads the installed snapshot without contacting the source.
func PackageVersions(root string) ([]string, error) {
	names, err := InstalledPackageNames(root)
	if err != nil {
		return nil, err
	}
	w, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	for i, name := range names {
		dir := filepath.Join(".vaibe", "packages", name)
		data, err := readNative(w, filepath.Join(dir, "vaibe.yaml"))
		if err != nil {
			return nil, err
		}
		var m struct{ Version string }
		if err = yaml.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		rev, err := readNative(w, filepath.Join(dir, ".vaibe-package-revision"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if m.Version == "" {
			m.Version = "unknown"
		}
		id := strings.TrimSpace(string(rev))
		if id == "" {
			id = "unrecorded revision"
		}
		names[i] = fmt.Sprintf("%s %s (%s)", name, m.Version, id)
	}
	return names, nil
}
