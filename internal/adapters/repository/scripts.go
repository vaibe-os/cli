package repository

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

// Scripts only discovers static declarations. Loading code does not execute it.
func Scripts(root string) (map[string]map[string]entity.Script, error) {
	w, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	tree := w.FS()
	roots, err := activePackageRoots(tree, root)
	if err != nil {
		return nil, err
	}
	core, _, err := corePolicy(tree, root, roots)
	if err != nil {
		return nil, err
	}
	result := map[string]map[string]entity.Script{}
	for _, base := range roots {
		data, err := readRegular(tree, path.Join(base, "vaibe.yaml"))
		if err != nil {
			return nil, err
		}
		var pkg struct {
			Name    string
			Package packageDirectories
		}
		if err = yaml.Unmarshal(data, &pkg); err != nil {
			return nil, err
		}
		if pkg.Name != path.Base(base) {
			return nil, fmt.Errorf("package identity mismatch in %s", base)
		}
		if pkg.Package["scripts"].Directory == "" {
			continue
		}
		if !packageName.MatchString(pkg.Name) || result[pkg.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate script namespace %q", pkg.Name)
		}
		result[pkg.Name] = map[string]entity.Script{}
		dir, err := resourcePath(base, "scripts", pkg.Package)
		if err != nil {
			return nil, err
		}
		items, err := fs.ReadDir(tree, dir)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if !item.IsDir() {
				continue
			}
			folder := path.Join(dir, item.Name())
			b, err := readRegular(tree, path.Join(folder, "vaibe.yaml"))
			if err != nil {
				return nil, err
			}
			var spec struct {
				Schema struct {
					Kind    string
					Version float64
				}
				Name, Summary string
				Script        struct {
					Runtime, Main string
					Commands      map[string]struct{ Summary string }
				}
			}
			if err = yaml.Unmarshal(b, &spec); err != nil {
				return nil, err
			}
			src := spec.Script
			if spec.Schema.Kind != "Script" || spec.Schema.Version != 1 || spec.Name != item.Name() || !guardName.MatchString(spec.Name) || src.Runtime != "starlark" || !fs.ValidPath(src.Main) || strings.ContainsAny(src.Main, "/\\") || !strings.HasSuffix(src.Main, ".star") || len(src.Commands) == 0 {
				return nil, fmt.Errorf("invalid Script in %s", folder)
			}
			scriptPath := path.Join(folder, src.Main)
			if err = requireRegularSchemaPath(tree, scriptPath); err != nil {
				return nil, err
			}
			info, err := fs.Stat(tree, scriptPath)
			if err != nil || info.Size() > 1<<20 {
				return nil, fmt.Errorf("invalid script in %s", folder)
			}
			code, err := readRegular(tree, scriptPath)
			if err != nil {
				return nil, err
			}
			if len(code) > 1<<20 {
				return nil, fmt.Errorf("oversized script %s", folder)
			}
			script := entity.Script{Core: base == core, Package: pkg.Name, Name: spec.Name, Summary: spec.Summary, Runtime: src.Runtime, Commands: map[string]string{}, Code: code}
			for command, desc := range src.Commands {
				if !guardName.MatchString(command) || desc.Summary == "" {
					return nil, fmt.Errorf("invalid command in %s", folder)
				}
				script.Commands[command] = desc.Summary
			}
			result[pkg.Name][spec.Name] = script
		}
	}
	return result, nil
}

func ScriptManifest(root, file string) (map[string]any, error) {
	w, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	if !fs.ValidPath(file) || path.Base(file) != "vaibe.yaml" {
		return nil, fmt.Errorf("invalid manifest path")
	}
	if err = requireRegularSchemaPath(w.FS(), file); err != nil {
		return nil, err
	}
	info, err := w.Stat(file)
	if err != nil || info.Size() > 2<<20 {
		return nil, fmt.Errorf("manifest unavailable")
	}
	data, err := w.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return manifestMap(data)
}
