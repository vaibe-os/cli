package repository

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/packagesource"
)

type Resources struct{}

type missingPackageError struct{ packages []string }

func (err *missingPackageError) Error() string {
	return fmt.Sprintf("missing installed dependencies: %s; run vaibe package install", strings.Join(err.packages, ", "))
}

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
	roots, err := activePackageRoots(tree, root)
	if err != nil {
		return nil, err
	}
	core, protected, err := corePolicy(tree, root, roots)
	if err != nil {
		return nil, err
	}
	roots = append(roots, ".vaibe/instance")
	resolved := make(map[string]entity.Resource)
	for _, base := range roots {
		err := loadResources(tree, base, resolved, core, protected)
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

func activePackageRoots(tree fs.FS, root string) ([]string, error) {
	packages := ".vaibe/packages"
	doc, dependencies, err := readInstance(root)
	if err != nil {
		return nil, err
	}
	pending := make(map[string]bool, len(dependencies))
	explicit := yamlKey(doc.Content[0], "core") >= 0
	var coreSource string
	for i, dependency := range dependencies {
		source, err := packagesource.Parse(dependency, root, root)
		if err != nil {
			return nil, fmt.Errorf("invalid dependency %q: %w", dependency, err)
		}
		if explicit && i == 0 {
			coreSource = source.Dependency
		}
		if pending[source.Dependency] {
			return nil, fmt.Errorf("duplicate source %s", source.Dependency)
		}
		pending[source.Dependency] = true
	}
	entries, err := fs.ReadDir(tree, packages)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var core string
	var roots []string
	for _, entry := range entries {
		if entry.IsDir() && packageName.MatchString(entry.Name()) {
			packagePath := path.Join(packages, entry.Name())
			marker, err := readRegular(tree, path.Join(packagePath, sourceFile))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !pending[string(marker)] {
				continue
			}
			delete(pending, string(marker))
			if (explicit && string(marker) == coreSource) || (!explicit && entry.Name() == "core") {
				core = packagePath
			} else {
				roots = append(roots, packagePath)
			}
		}
	}
	if core != "" {
		roots = append([]string{core}, roots...)
	}
	if len(pending) > 0 {
		missing := slices.Sorted(maps.Keys(pending))
		return roots, &missingPackageError{packages: missing}
	}
	return roots, nil
}

func loadResources(tree fs.FS, base string, resolved map[string]entity.Resource, core string, protected []string) error {
	directories, err := resourceDirectories(tree, base)
	if err != nil {
		return err
	}
	layer := entity.PackageRuleLayer
	switch base {
	case core:
		layer = entity.CoreRuleLayer
	case ".vaibe/instance":
		layer = entity.InstanceRuleLayer
	}
	for _, spec := range resourceKinds {
		baseDirectory, err := resourcePath(base, spec.directory, directories)
		if err != nil {
			return err
		}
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
			if spec.kind == "rule" && layer != entity.CoreRuleLayer && slices.Contains(protected, resource.Name) {
				return fmt.Errorf("rule %q is reserved for core", resource.Name)
			}
			if previous, ok := resolved[key]; ok && spec.kind == "rule" {
				resource.OverriddenSources = append(previous.OverriddenSources, previous.Source)
			}
			resource.RuleLayer = layer
			resolved[key] = resource
		}
	}
	return nil
}

type packageDirectories map[string]struct{ Directory string }

func resourceDirectories(tree fs.FS, base string) (packageDirectories, error) {
	if base == ".vaibe/instance" {
		return nil, nil
	}
	data, err := readRegular(tree, path.Join(base, "vaibe.yaml"))
	if err != nil {
		return nil, err
	}
	var manifest struct{ Package packageDirectories }
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	return manifest.Package, nil
}

func resourcePath(base, kind string, directories packageDirectories) (string, error) {
	directory := kind
	if entry := directories[kind]; entry.Directory != "" {
		directory = path.Clean(entry.Directory)
		if !fs.ValidPath(directory) || directory == "." {
			return "", fmt.Errorf("invalid %s directory %q", kind, directory)
		}
	}
	return path.Join(base, directory), nil
}

func corePolicy(tree fs.FS, root string, roots []string) (string, []string, error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return "", nil, err
	}
	legacy := yamlKey(doc.Content[0], "core") < 0
	if len(roots) == 0 || legacy && path.Base(roots[0]) != "core" {
		return "", legacyProtectedRules(), nil
	}
	base := roots[0]
	b, err := readRegular(tree, path.Join(base, "vaibe.yaml"))
	if err != nil {
		return "", nil, err
	}
	var policy struct {
		Protected []string `yaml:"protected_rules"`
		Protocol  int
	}
	if err = yaml.Unmarshal(b, &policy); err != nil {
		return "", nil, err
	}
	if policy.Protocol == 0 && policy.Protected == nil {
		policy.Protected = legacyProtectedRules()
	}
	return base, policy.Protected, nil
}

func readResourceDefinition(tree fs.FS, dir, kind, main string) (entity.Resource, error) {
	resource := entity.Resource{Kind: kind, Name: path.Base(dir), Main: main, Files: make(map[string][]byte), RuleOrder: defaultRuleOrder}
	data, err := readRegular(tree, path.Join(dir, "vaibe.yaml"))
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
	return resource, nil
}

func loadResource(tree fs.FS, dir, kind, main string) (entity.Resource, error) {
	resource, err := readResourceDefinition(tree, dir, kind, main)
	if err != nil {
		return resource, err
	}
	if kind != "skill" {
		data, err := fs.ReadFile(tree, resource.Source)
		if err != nil {
			return resource, err
		}
		resource.Files[resource.Main] = data
		return resource, nil
	}
	resource.ExecutableFiles = make(map[string]bool)
	err = fs.WalkDir(tree, dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative := strings.TrimPrefix(file, dir+"/")
		if relative == "vaibe.yaml" || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := fs.ReadFile(tree, file)
		if err != nil {
			return err
		}
		resource.Files[relative] = data
		resource.ExecutableFiles[relative] = info.Mode().Perm()&0o111 != 0
		return nil
	})
	if err == nil {
		if _, ok := resource.Files[resource.Main]; !ok {
			err = fmt.Errorf("missing %s", resource.Main)
		}
	}
	return resource, err
}
