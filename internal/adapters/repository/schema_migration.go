package repository

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"go.yaml.in/yaml/v3"
)

type schemaEdit struct {
	file          string
	before, after []byte
	mode          fs.FileMode
}

// Migrate preflights every manifest before publishing any change. An unknown
// value is a validation failure, never an instruction to choose a default.
func (r *SchemaRegistry) Migrate(root string, apply bool) ([]string, error) {
	w, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	tree := w.FS()
	var edits []schemaEdit
	changed := []string{}
	err = fs.WalkDir(tree, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") && file != "." || d.Name() == "_archive" || d.Name() == "node_modules") {
			return fs.SkipDir
		}
		if d.Type()&fs.ModeSymlink != 0 && d.Name() == "vaibe.yaml" {
			return fmt.Errorf("%s: linked manifest", file)
		}
		if d.IsDir() || d.Name() != "vaibe.yaml" {
			return nil
		}
		b, err := readRegular(tree, file)
		if err != nil {
			return err
		}
		var doc yaml.Node
		if err = yaml.Unmarshal(b, &doc); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		m, err := manifestMap(b)
		if err != nil || m == nil {
			return fmt.Errorf("%s: invalid manifest", file)
		}
		kind, _ := object(m["schema"])["kind"].(string)
		mapping := doc.Content[0]
		dirty := false
		if file == "vaibe.yaml" && yamlKey(mapping, "core") < 0 {
			i := yamlKey(mapping, "dependencies")
			if i < 0 || len(r.roots) == 0 || path.Base(r.roots[0]) != "core" {
				return errors.New("cannot identify legacy core")
			}
			seq := mapping.Content[i+1]
			if seq.Kind != yaml.SequenceNode {
				return errors.New("invalid dependencies")
			}
			marker, e := readRegular(tree, path.Join(r.roots[0], sourceFile))
			if e != nil {
				return e
			}
			for n, dep := range seq.Content {
				if dep.Value == string(marker) {
					mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "core"}, dep)
					seq.Content = append(seq.Content[:n], seq.Content[n+1:]...)
					dirty = true
					break
				}
			}
			if !dirty {
				return errors.New("legacy core source missing from dependencies")
			}
		}
		for key, prop := range object(r.Kinds[kind]["properties"]) {
			i := yamlKey(mapping, key)
			if i < 0 {
				continue
			}
			v := mapping.Content[i+1]
			if replacement, ok := object(object(prop)["x-legacy-values"])[v.Value].(string); ok && replacement != v.Value && v.ShortTag() == "!!str" {
				v.Value = replacement
				dirty = true
			}
		}
		out := b
		if dirty {
			out, err = yaml.Marshal(&doc)
			if err != nil {
				return err
			}
		}
		if err = r.Validate(out); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if dirty {
			info, err := d.Info()
			if err != nil {
				return err
			}
			edits = append(edits, schemaEdit{file, b, out, info.Mode().Perm()})
			changed = append(changed, file)
		}
		return nil
	})
	if err != nil || !apply {
		return changed, err
	}
	for i, e := range edits {
		if err = writeSchemaEdit(w, e.file, e.before, e.after, e.mode); err != nil {
			for j := i - 1; j >= 0; j-- {
				p := edits[j]
				err = errors.Join(err, writeSchemaEdit(w, p.file, p.after, p.before, p.mode))
			}
			return nil, err
		}
	}
	return changed, nil
}

func writeSchemaEdit(w *os.Root, file string, old, data []byte, mode fs.FileMode) error {
	now, err := w.ReadFile(file)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, now) {
		return fmt.Errorf("%s changed during migration", file)
	}
	tmp := file + ".migrating"
	f, err := w.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer w.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return w.Rename(tmp, file)
}
