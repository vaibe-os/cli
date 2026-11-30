package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestEnsureReusesTagsAndRefreshesBranches(t *testing.T) {
	saveError := errors.New("cannot update manifest")
	for _, tc := range []struct {
		name      string
		revision  string
		branch    bool
		saveError error
		installs  int
		content   string
	}{
		{name: "tag stays cached", revision: "v1.0.0", content: "previous"},
		{name: "branch refreshes", revision: "main", branch: true, installs: 1, content: "updated"},
		{name: "failed save restores previous branch cache", revision: "main", branch: true, saveError: saveError, installs: 1, content: "previous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source := entity.PackageSource{Location: "https://github.com/vaibe-os/core", Revision: tc.revision, Dependency: "github.com/vaibe-os/core@" + tc.revision}
			dir := ".vaibe/packages/core/"
			writeWorkspaceFiles(t, root, map[string]string{
				dir + sourceFile:   source.Dependency,
				dir + "vaibe.yaml": "schema: {kind: Package}\nname: core\n",
				dir + "RULE.md":    "previous",
			})
			installer := &stubPackageInstaller{t: t, branch: tc.branch}
			cache := Packages{Installer: installer}
			saveCalls := 0
			err := cache.Ensure(t.Context(), root, source, false, nil, "", func() error {
				saveCalls++
				return tc.saveError
			})
			if !errors.Is(err, tc.saveError) {
				t.Fatalf("Ensure returned %v, want %v", err, tc.saveError)
			}
			if installer.installs != tc.installs || saveCalls != 1 {
				t.Errorf("installs = %d, saves = %d, want %d installs and one save", installer.installs, saveCalls, tc.installs)
			}
			content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), "RULE.md"))
			if err != nil {
				t.Fatal(err)
			}
			if string(content) != tc.content {
				t.Errorf("cached content = %q, want %q", content, tc.content)
			}
			entries, err := os.ReadDir(filepath.Join(root, ".vaibe", "packages"))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "core" {
				t.Errorf("unexpected cache entries: %v", entries)
			}
		})
	}
}

type stubPackageInstaller struct {
	t        *testing.T
	branch   bool
	installs int
}

func (stub *stubPackageInstaller) TracksBranch(context.Context, entity.PackageSource) (bool, error) {
	return stub.branch, nil
}

func (stub *stubPackageInstaller) Install(_ context.Context, _ entity.PackageSource, destination string) error {
	stub.installs++
	writeWorkspaceFiles(stub.t, destination, map[string]string{
		"vaibe.yaml": "schema: {kind: Package}\nname: core\n",
		"RULE.md":    "updated",
	})
	return nil
}
