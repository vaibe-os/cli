package repository

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
)

type Resources struct{}

var resourceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

const defaultRuleOrder = 999

var resourceKinds = []struct{ directory, kind, main string }{
	{"rules", "rule", "RULE.md"},
	{"skills", "skill", "SKILL.md"},
	{"agents", "agent", "AGENT.md"},
	{"mcps", "mcp", "MCP.json"},
	{"commands", "command", "COMMAND.md"},
}

func (Resources) Load(root string) ([]entity.Resource, error) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	tree := workspace.FS()
	packages := ".vaibe/packages"
	entries, err := fs.ReadDir(tree, packages)
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, entry := range entries {
		if entry.IsDir() && packageName.MatchString(entry.Name()) {
			if entry.Name() == "core" {
				roots = append([]string{path.Join(packages, entry.Name())}, roots...)
			} else {
				roots = append(roots, path.Join(packages, entry.Name()))
			}
		}
	}
	roots = append(roots, ".vaibe/instance")
	resolved := make(map[string]entity.Resource)
	for _, base := range roots {
		err := loadResources(tree, base, resolved)
		if err != nil {
			return nil, fmt.Errorf("read resources from %s: %w", base, err)
		}
	}
	result := make([]entity.Resource, 0, len(resolved))
	for _, resource := range resolved {
		result = append(result, resource)
	}
	slices.SortFunc(result, func(a, b entity.Resource) int {
		if kinds := cmp.Compare(a.Kind, b.Kind); kinds != 0 {
			return kinds
		}
		if a.Kind == "rule" {
			if layer := cmp.Compare(a.RuleLayer, b.RuleLayer); layer != 0 {
				return layer
			}
			if order := cmp.Compare(a.RuleOrder, b.RuleOrder); order != 0 {
				return order
			}
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return result, nil
}

func loadResources(tree fs.FS, base string, resolved map[string]entity.Resource) error {
	var manifest struct {
		Package map[string]struct{ Directory string }
	}
	if base != ".vaibe/instance" {
		data, err := fs.ReadFile(tree, path.Join(base, "vaibe.yaml"))
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(data, &manifest); err != nil {
			return err
		}
	}
	layer := entity.PackageRuleLayer
	switch base {
	case ".vaibe/packages/core":
		layer = entity.CoreRuleLayer
	case ".vaibe/instance":
		layer = entity.InstanceRuleLayer
	}
	for _, spec := range resourceKinds {
		directory := spec.directory
		if entry, ok := manifest.Package[directory]; ok && entry.Directory != "" {
			directory = path.Clean(entry.Directory)
			if !fs.ValidPath(directory) || directory == "." {
				return fmt.Errorf("invalid %s directory %q", spec.kind, directory)
			}
		}
		baseDirectory := path.Join(base, directory)
		entries, err := fs.ReadDir(tree, baseDirectory)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, entry := range entries {
			if !entry.IsDir() || !resourceName.MatchString(entry.Name()) {
				continue
			}
			dir := path.Join(baseDirectory, entry.Name())
			resource, err := loadResource(tree, dir, spec.kind, spec.main)
			if err != nil {
				return fmt.Errorf("%s: %w", dir, err)
			}
			if seen[resource.Name] {
				return fmt.Errorf("duplicate %s %q", spec.kind, resource.Name)
			}
			seen[resource.Name] = true
			key := spec.kind + "/" + resource.Name
			if previous, ok := resolved[key]; ok && spec.kind == "rule" {
				resource.OverriddenSources = append(previous.OverriddenSources, previous.Source)
			}
			resource.RuleLayer = layer
			resolved[key] = resource
		}
	}
	return nil
}

func loadResource(tree fs.FS, dir, kind, main string) (entity.Resource, error) {
	resource := entity.Resource{Kind: kind, Name: path.Base(dir), Main: main, Files: make(map[string][]byte), RuleOrder: defaultRuleOrder}
	data, err := fs.ReadFile(tree, path.Join(dir, "vaibe.yaml"))
	if err == nil {
		var manifest struct {
			Schema  struct{ Kind string }
			Name    string
			Summary string
		}
		var document yaml.Node
		if err := yaml.Unmarshal(data, &document); err != nil {
			return resource, err
		}
		if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
			return resource, errors.New("invalid resource manifest")
		}
		if err := document.Decode(&manifest); err != nil {
			return resource, err
		}
		if manifest.Schema.Kind != "" && !strings.EqualFold(manifest.Schema.Kind, kind) {
			return resource, fmt.Errorf("expected a %s manifest", kind)
		}
		mapping := document.Content[0]
		if index := yamlKey(mapping, kind); index >= 0 {
			var section struct {
				Main  string
				Order yaml.Node
			}
			if err := mapping.Content[index+1].Decode(&section); err != nil {
				return resource, err
			}
			if section.Main != "" {
				resource.Main = section.Main
			}
			if kind == "rule" && section.Order.Kind != 0 {
				var order int
				if section.Order.ShortTag() != "!!int" || section.Order.Decode(&order) != nil || order < 0 || order > defaultRuleOrder {
					return resource, fmt.Errorf("rule.order must be an integer between 0 and %d", defaultRuleOrder)
				}
				resource.RuleOrder = order
			}
		}
		if manifest.Name != "" {
			resource.Name = manifest.Name
		}
		resource.Summary = manifest.Summary
	} else if !errors.Is(err, fs.ErrNotExist) {
		return resource, err
	}
	resource.Main = path.Clean(resource.Main)
	if !resourceName.MatchString(resource.Name) || !fs.ValidPath(resource.Main) || resource.Main == "." {
		return resource, errors.New("invalid resource name or main path")
	}
	resource.Source = path.Join(dir, resource.Main)
	if kind != "skill" {
		data, err := fs.ReadFile(tree, resource.Source)
		if err != nil {
			return resource, err
		}
		resource.Files[resource.Main] = data
		return resource, nil
	}
	err = fs.WalkDir(tree, dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative := strings.TrimPrefix(file, dir+"/")
		if relative == "vaibe.yaml" || !entry.Type().IsRegular() {
			return nil
		}
		data, err := fs.ReadFile(tree, file)
		if err == nil {
			resource.Files[relative] = data
		}
		return err
	})
	if err == nil {
		if _, ok := resource.Files[resource.Main]; !ok {
			err = fmt.Errorf("missing %s", resource.Main)
		}
	}
	return resource, err
}
