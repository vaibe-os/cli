package repository

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type RegisteredType struct {
	entity.MessageType
	Preflight     string `json:"preflight,omitempty"`
	Summary       string `json:"summary"`
	PayloadSchema string `json:"payload_schema"`
	ReviewGuide   string `json:"review_guide,omitempty"`
	schema        *jsonschema.Schema
}

type MessageTypes map[entity.MessageType]RegisteredType

func (types MessageTypes) Validate(key entity.MessageType, payload json.RawMessage) (bool, error) {
	entry, found := types[key]
	if !found {
		return false, nil
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(payload))
	if err != nil {
		return true, fmt.Errorf("invalid payload JSON: %w", err)
	}
	if err := entry.schema.Validate(value); err != nil {
		return true, fmt.Errorf("invalid %s/%s v%d payload: %w", key.Package, key.Name, key.Version, err)
	}
	return true, nil
}

func (types MessageTypes) List() []RegisteredType {
	keys := make([]entity.MessageType, 0, len(types))
	for key := range types {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b entity.MessageType) int {
		if compare := strings.Compare(a.Package, b.Package); compare != 0 {
			return compare
		}
		if compare := strings.Compare(a.Name, b.Name); compare != 0 {
			return compare
		}
		if a.Version < b.Version {
			return -1
		}
		if a.Version > b.Version {
			return 1
		}
		return 0
	})
	result := make([]RegisteredType, 0, len(keys))
	for _, key := range keys {
		result = append(result, types[key])
	}
	return result
}

func LoadMessageTypes(root string) (MessageTypes, error) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	tree := workspace.FS()
	roots, err := activePackageRoots(tree, root)
	var missing *missingPackageError
	if err != nil && !errors.As(err, &missing) {
		return nil, err
	}
	result := make(MessageTypes)
	for _, base := range roots {
		directories, err := resourceDirectories(tree, base)
		if err != nil {
			return nil, err
		}
		if directories["message_types"].Directory == "" {
			continue
		}
		dir, err := resourcePath(base, "message_types", directories)
		if err != nil {
			return nil, err
		}
		if err := requireRegularSchemaPath(tree, dir); err != nil {
			return nil, fmt.Errorf("message types directory %s: %w", dir, err)
		}
		packageName := path.Base(base)
		if packageName == entity.ProtocolPackage {
			return nil, fmt.Errorf("%s is reserved for protocol message types", packageName)
		}
		entries, err := fs.ReadDir(tree, dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			entryPath := path.Join(dir, entry.Name())
			registered, err := readMessageType(tree, packageName, entryPath)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", entryPath, err)
			}
			if _, duplicate := result[registered.MessageType]; duplicate {
				return nil, fmt.Errorf("duplicate message type %s/%s v%d", packageName, registered.Name, registered.Version)
			}
			result[registered.MessageType] = registered
		}
	}
	return result, nil
}

func readMessageType(tree fs.FS, packageName, dir string) (RegisteredType, error) {
	data, err := readRegular(tree, path.Join(dir, "vaibe.yaml"))
	if err != nil {
		return RegisteredType{}, err
	}
	var definition struct {
		Schema struct {
			Kind    string
			Version float64
		}
		Name    string
		Summary string
		Type    struct {
			Version       int
			Preflight     string
			PayloadSchema string `yaml:"payload_schema"`
		} `yaml:"message_type"`
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&definition); err != nil {
		return RegisteredType{}, err
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); err != io.EOF {
		return RegisteredType{}, errors.New("expected exactly one MessageType document")
	}
	key := entity.MessageType{Package: packageName, Name: definition.Name, Version: definition.Type.Version}
	if definition.Schema.Kind != "MessageType" || definition.Schema.Version != 1 || !key.Valid() ||
		strings.TrimSpace(definition.Summary) == "" {
		return RegisteredType{}, errors.New("invalid MessageType declaration")
	}
	filename := definition.Type.PayloadSchema
	if !fs.ValidPath(filename) || filename == "." || strings.Contains(filename, "\\") || !strings.HasSuffix(filename, ".json") {
		return RegisteredType{}, errors.New("payload_schema must be a relative JSON file")
	}
	sub, err := fs.Sub(tree, dir)
	if err != nil {
		return RegisteredType{}, err
	}
	if err := requireRegularSchemaPath(sub, filename); err != nil {
		return RegisteredType{}, err
	}
	schemaData, err := readRegular(sub, filename)
	if err != nil {
		return RegisteredType{}, err
	}
	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaData))
	if err != nil {
		return RegisteredType{}, err
	}
	const schemaURL = "https://vaibe.invalid/payload.schema.json"
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft7)
	compiler.UseLoader(noSchemaLoader{})
	if err := compiler.AddResource(schemaURL, schema); err != nil {
		return RegisteredType{}, err
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		return RegisteredType{}, err
	}
	guide := ""
	if err := requireRegularSchemaPath(sub, "REVIEW.md"); err == nil {
		info, err := fs.Stat(sub, "REVIEW.md")
		if err != nil {
			return RegisteredType{}, err
		}
		if !info.Mode().IsRegular() {
			return RegisteredType{}, errors.New("REVIEW.md must be a regular file")
		}
		guide = path.Join(dir, "REVIEW.md")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return RegisteredType{}, err
	}
	return RegisteredType{
		MessageType: key,
		Preflight:   definition.Type.Preflight, Summary: definition.Summary, PayloadSchema: path.Join(dir, filename), ReviewGuide: guide, schema: compiled,
	}, nil
}

func requireRegularSchemaPath(tree fs.FS, filename string) error {
	for part := range strings.SplitSeq(filename, "/") {
		entries, err := fs.ReadDir(tree, ".")
		if err != nil {
			return err
		}
		index := slices.IndexFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == part })
		if index < 0 {
			return fs.ErrNotExist
		}
		entry := entries[index]
		if entry.Type()&fs.ModeSymlink != 0 {
			return errors.New("schema paths cannot traverse symlinks")
		}
		if entry.IsDir() {
			tree, err = fs.Sub(tree, part)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

type noSchemaLoader struct{}

func (noSchemaLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("external schema references are disabled: %s", url)
}
