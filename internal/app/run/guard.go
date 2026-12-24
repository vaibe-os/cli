package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/starscript"
	"vaibe-os/cli/internal/entity"
)

// Guard code can inspect project files only. It never inherits network or login capabilities.
func Guard(ctx context.Context, root string, g entity.Guard) ([]entity.GuardFinding, error) {
	scripts, e := repository.Scripts(root)
	if e != nil {
		return nil, e
	}
	owner := strings.Split(g.ID, "/")
	if len(owner) != 3 || owner[0] != "package" {
		return nil, errors.New("expected a package-owned guard")
	}
	var script entity.Script
	for _, group := range scripts {
		if s := group[g.Script]; s.Package == owner[1] {
			script = s
		}
	}
	if script.Commands["guard"] == "" {
		return nil, errors.New("missing guard entrypoint")
	}
	w, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer w.Close()
	capability := func(_ context.Context, op string, a []string) (any, error) {
		if len(a) != 1 || !fs.ValidPath(a[0]) || strings.Contains(a[0], "\\") {
			return nil, errors.New("invalid path")
		}
		file := a[0]
		top, _, _ := strings.Cut(file, "/")
		if top != "projects" && top != "members" {
			return nil, errors.New("access denied")
		}
		for p := file; p != "."; p = path.Dir(p) {
			s, err := w.Lstat(p)
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}
			if err != nil || s.Mode()&fs.ModeSymlink != 0 {
				return nil, errors.New("invalid guard path")
			}
		}
		switch op {
		case "list":
			entries, err := fs.ReadDir(w.FS(), file)
			if err != nil {
				return nil, err
			}
			items := map[string]bool{}
			for _, it := range entries {
				if !strings.HasPrefix(it.Name(), ".") {
					items[it.Name()] = it.IsDir()
				}
			}
			return items, nil
		case "has-content":
			if top != "projects" || !strings.Contains(file, "/tasks/") || !strings.Contains(file, "/results/") {
				return nil, errors.New("expected task results")
			}
			present := false
			err := fs.WalkDir(w.FS(), file, func(name string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if strings.HasPrefix(d.Name(), ".") {
					if d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				if info.Mode().IsRegular() && info.Size() > 0 {
					present = true
					return fs.SkipAll
				}
				return nil
			})
			return present, err
		case "manifest":
			return repository.ScriptManifest(root, file)
		case "readme":
			if path.Base(file) != "README.md" {
				return nil, errors.New("expected README")
			}
			info, err := w.Stat(file)
			if err != nil || info.Size() > 8<<20 {
				return nil, errors.New("oversized README")
			}
			b, err := w.ReadFile(file)
			return string(b), err
		}
		return nil, errors.New("unknown capability")
	}
	out, e := starscript.Execute(ctx, script.Code, "guard", map[string]any{"check": g.Check, "inspect_results": true}, capability)
	if e != nil {
		return nil, e
	}
	var result []entity.GuardFinding
	if json.Unmarshal(out, &result) != nil || result == nil {
		return nil, fmt.Errorf("invalid guard result")
	}
	for i := range result {
		result[i].Guard = g.ID
		result[i].Severity = g.Severity
		// Only native checks can suggest a built-in recovery action.
		result[i].Recommendation = ""
		if !fs.ValidPath(result[i].Path) || result[i].Message == "" {
			return nil, errors.New("invalid guard finding")
		}
	}
	return result, nil
}
