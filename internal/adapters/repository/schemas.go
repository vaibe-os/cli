package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

type SchemaRegistry struct {
	Kinds    map[string]map[string]any
	compiled map[string]*jsonschema.Schema
	bundle   map[string]any
	roots    []string
}

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }

func manifestMap(b []byte) (map[string]any, error) {
	var m map[string]any
	dec := yaml.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("expected a single YAML document")
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	return object(value), err
}

// Keep fragment links local when embedding a standalone schema in a bundle.
func bundleRefs(v any, prefix string) error {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == "$id" {
				return errors.New("nested schema IDs are unsupported")
			}
			if k == "$ref" {
				ref, ok := x.(string)
				if !ok || !strings.HasPrefix(ref, "#/") {
					return fmt.Errorf("only local JSON pointers supported: %v", x)
				}
				t[k] = prefix + ref[1:]
			} else if err := bundleRefs(x, prefix); err != nil {
				return err
			}
		}
	case []any:
		for _, x := range t {
			if err := bundleRefs(x, prefix); err != nil {
				return err
			}
		}
	}
	return nil
}

func LoadSchemas(root string) (*SchemaRegistry, error) {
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
	return collectSchemas(tree, roots, true)
}

// Collect schemas only from installed roots. Extensions are applied after all
// kinds have been registered, independent of package ordering.
func collectSchemas(tree fs.FS, roots []string, local bool) (*SchemaRegistry, error) {
	type extension struct {
		file, target string
		fields       map[string]any
	}
	var extensions []extension
	sources := slices.Clone(roots)
	if local {
		sources = append(sources, ".vaibe/instance")
	}
	r := &SchemaRegistry{Kinds: map[string]map[string]any{}, compiled: map[string]*jsonschema.Schema{}, roots: roots}
	for _, base := range sources {
		dirs, err := resourceDirectories(tree, base)
		if err != nil {
			return nil, err
		}
		if base != ".vaibe/instance" && dirs["schemas"].Directory == "" {
			continue
		}
		dir, err := resourcePath(base, "schemas", dirs)
		if err != nil {
			return nil, err
		}
		entries, err := fs.ReadDir(tree, dir)
		if errors.Is(err, fs.ErrNotExist) && base == ".vaibe/instance" {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".schema.yaml") {
				continue
			}
			file := path.Join(dir, e.Name())
			b, err := readRegular(tree, file)
			if err != nil {
				return nil, err
			}
			m, err := manifestMap(b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			if target, ok := m["x-extends"].(string); ok {
				extensions = append(extensions, extension{file, target, object(m["properties"])})
				continue
			}
			props := object(m["properties"])
			header := object(object(props["schema"])["properties"])
			kind, _ := object(header["kind"])["const"].(string)
			if packageName.MatchString(kind) && m["type"] == nil {
				m["type"] = "object"
			}
			if !packageName.MatchString(kind) || r.Kinds[kind] != nil {
				return nil, fmt.Errorf("%s: missing or duplicate kind %q", file, kind)
			}
			r.Kinds[kind] = m
		}
	}
	for _, ext := range extensions {
		props := object(r.Kinds[ext.target]["properties"])
		if props == nil || len(ext.fields) == 0 {
			return nil, fmt.Errorf("%s: invalid extension target or fields", ext.file)
		}
		for key, value := range ext.fields {
			if _, exists := props[key]; exists {
				return nil, fmt.Errorf("%s: duplicate field %s.%s", ext.file, ext.target, key)
			}
			props[key] = value
		}
	}
	defs := map[string]any{}
	var choices []any
	for _, kind := range slices.Sorted(maps.Keys(r.Kinds)) {
		ref := "#/definitions/" + kind
		b, err := json.Marshal(r.Kinds[kind])
		if err != nil {
			return nil, err
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if err := bundleRefs(v, ref); err != nil {
			return nil, fmt.Errorf("%s: %w", kind, err)
		}
		defs[kind] = v
		choices = append(choices, map[string]any{"$ref": ref})
	}
	if len(defs) == 0 {
		return r, nil
	}
	r.bundle = map[string]any{"$schema": "http://json-schema.org/draft-07/schema#", "definitions": defs, "oneOf": choices}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	c.UseLoader(noSchemaLoader{})
	c.AssertFormat()
	const url = "https://vaibe.invalid/manifest.json"
	if err := c.AddResource(url, r.bundle); err != nil {
		return nil, err
	}
	for kind := range defs {
		schema, err := c.Compile(url + "#/definitions/" + kind)
		if err != nil {
			return nil, err
		}
		r.compiled[kind] = schema
	}
	return r, nil
}

func (r *SchemaRegistry) Validate(b []byte) error {
	m, err := manifestMap(b)
	if err != nil {
		return err
	}
	kind, _ := object(m["schema"])["kind"].(string)
	s := r.compiled[kind]
	if s == nil {
		return fmt.Errorf("unknown manifest kind %q", kind)
	}
	return s.Validate(m)
}

func (r *SchemaRegistry) Check(root, file string) error {
	w, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer w.Close()
	tree := w.FS()
	check := func(f string) error {
		b, err := readRegular(tree, f)
		if err == nil {
			err = r.Validate(b)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		return nil
	}
	if file != "" {
		return check(file)
	}
	var failures []error
	for _, base := range append(slices.Clone(r.roots), ".vaibe/instance", ".") {
		err := fs.WalkDir(tree, base, func(f string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && f == base {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == ".git" || f == ".vaibe" || d.Name() == "node_modules" || d.Name() == "_archive") {
				return fs.SkipDir
			}
			if d.Type()&fs.ModeSymlink != 0 && d.Name() == "vaibe.yaml" {
				return fmt.Errorf("%s: linked manifest", f)
			}
			if !d.IsDir() && d.Name() == "vaibe.yaml" {
				if err := check(f); err != nil {
					failures = append(failures, err)
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

func BuildSchemas(root string) error {
	r, err := LoadSchemas(root)
	if err != nil {
		return err
	}
	if len(r.Kinds) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(r.bundle, "", "  ")
	if err != nil {
		return err
	}
	w, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer w.Close()
	const dir = ".vaibe/var/schemas"
	if err = w.MkdirAll(dir, 0755); err != nil {
		return err
	}
	const tmp = dir + "/.building"
	f, err := w.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer w.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = w.Rename(tmp, dir+"/vaibe.schema.yaml"); err != nil {
		return err
	}
	return appendIgnorePatterns(root, "/.vaibe/var/schemas/")
}

// ValidateRelayCore uses a standalone core checkout, without creating an instance.
func ValidateRelayCore(folder string, config any) error {
	if _, err := readPackageName(folder); err != nil {
		return err
	}
	w, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer w.Close()
	r, err := collectSchemas(w.FS(), []string{"."}, false)
	if err != nil {
		return err
	}
	b, err := yaml.Marshal(config)
	if err != nil {
		return err
	}
	var value map[string]any
	if err = yaml.Unmarshal(b, &value); err != nil {
		return err
	}
	value["schema"] = map[string]any{"kind": "Relay", "version": 1}
	b, err = yaml.Marshal(value)
	if err != nil {
		return err
	}
	return r.Validate(b)
}

// Check the prospective package before replacing its predecessor.
func preflightSchemas(root, stage, name string) error {
	w, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer w.Close()
	tree := w.FS()
	roots, err := activePackageRoots(tree, root)
	var missing *missingPackageError
	if errors.As(err, &missing) && len(missing.packages) > 1 {
		return nil
	}
	if err != nil && !errors.As(err, &missing) {
		return err
	}
	roots = slices.DeleteFunc(roots, func(item string) bool { return path.Base(item) == name })
	rel, err := filepath.Rel(root, stage)
	if err != nil {
		return err
	}
	_, err = collectSchemas(tree, append(roots, filepath.ToSlash(rel)), true)
	return err
}
