package repository

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/harness"
)

type Guards struct {
	Renderer harness.Renderer
	Execute  func(context.Context, string, entity.Guard) ([]entity.GuardFinding, error)
}

var guardRelease = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
var guardName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func (Guards) Discover(root string) ([]entity.Guard, []entity.GuardError) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, []entity.GuardError{{Message: err.Error()}}
	}
	defer workspace.Close()
	tree := workspace.FS()
	roots, err := activePackageRoots(tree, root)
	var problems []entity.GuardError
	if err != nil {
		var missing *missingPackageError
		action := "review"
		if errors.As(err, &missing) {
			action = "package-install"
		}
		problems = append(problems, entity.GuardError{Path: "vaibe.yaml", Message: err.Error(), Recommendation: action})
	}
	roots = append(roots, ".vaibe/instance")

	var definitions []entity.Guard
	for _, base := range roots {
		owner := "instance"
		if base != ".vaibe/instance" {
			owner = "package/" + path.Base(base)
		}
		directories, err := resourceDirectories(tree, base)
		if err != nil {
			problems = append(problems, entity.GuardError{Path: path.Join(base, "vaibe.yaml"), Message: err.Error()})
			continue
		}
		directory, err := resourcePath(base, "guards", directories)
		if err != nil {
			problems = append(problems, entity.GuardError{Path: path.Join(base, "vaibe.yaml"), Message: err.Error()})
			continue
		}
		entries, err := fs.ReadDir(tree, directory)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			problems = append(problems, entity.GuardError{Path: directory, Message: err.Error()})
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			id := owner + "/" + entry.Name()
			manifest := path.Join(directory, entry.Name(), "vaibe.yaml")
			guard, err := readGuard(tree, id, manifest, entry.Name(), base, roots)
			if err != nil {
				problems = append(problems, entity.GuardError{Guard: id, Path: manifest, Message: err.Error()})
				continue
			}
			definitions = append(definitions, guard)
		}
	}
	return definitions, problems
}

func readGuard(tree fs.FS, id, manifest, directory, base string, roots []string) (entity.Guard, error) {
	data, err := readRegular(tree, manifest)
	if err != nil {
		return entity.Guard{}, err
	}
	var declaration struct {
		Schema struct {
			Kind    string
			Version float64
		}
		Name    string
		Summary string
		Version string
		Guard   struct {
			Script   string
			Check    string
			Severity string
			Options  struct {
				Kind  string
				Scope string
			}
		}
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&declaration); err != nil {
		return entity.Guard{}, err
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); err != io.EOF {
		return entity.Guard{}, errors.New("expected exactly one Guard document")
	}
	if declaration.Schema.Kind != "Guard" || declaration.Schema.Version != 1.0 {
		return entity.Guard{}, errors.New("expected schema.kind Guard and schema.version 1.0")
	}
	if declaration.Name != directory || !guardName.MatchString(declaration.Name) {
		return entity.Guard{}, errors.New("guard name must match its lowercase kebab-case directory")
	}
	if strings.TrimSpace(declaration.Summary) == "" || !guardRelease.MatchString(declaration.Version) {
		return entity.Guard{}, errors.New("guard requires a summary and a release version")
	}
	config := declaration.Guard
	if config.Severity != "error" && config.Severity != "warning" {
		return entity.Guard{}, errors.New("guard.severity must be error or warning")
	}
	scope := []string{base}
	switch config.Options.Scope {
	case "", "owner":
	case "workspace":
		scope = roots
	default:
		return entity.Guard{}, errors.New("guard.options.scope must be owner or workspace")
	}
	kind := config.Options.Kind
	if config.Script != "" {
		if !guardName.MatchString(config.Script) || !guardName.MatchString(config.Check) || kind != "" {
			return entity.Guard{}, errors.New("invalid script guard")
		}
		return entity.Guard{ID: id, ManifestPath: manifest, Check: config.Check, Severity: config.Severity, Script: config.Script, Roots: scope, Workspace: config.Options.Scope == "workspace"}, nil
	}
	switch config.Check {
	case "resource-entrypoint":
		if kind != "Rule" && kind != "Skill" {
			return entity.Guard{}, errors.New("resource-entrypoint requires guard.options.kind Rule or Skill")
		}
	case "skill-frontmatter":
		if kind != "" {
			return entity.Guard{}, errors.New("skill-frontmatter does not take a kind option")
		}
		kind = "Skill"
	case "internal-links", "reference-freshness", "glossary-terms",
		"schema-drift", "package-integrity", "manifest-schema", "project-integrity", "harness-drift", "knowledge-deletions", "portable-paths", "repository-layout":
		if kind != "" {
			return entity.Guard{}, fmt.Errorf("%s does not take a kind option", config.Check)
		}
	default:
		return entity.Guard{}, fmt.Errorf("unsupported guard check %q", config.Check)
	}
	return entity.Guard{ID: id, ManifestPath: manifest, Check: config.Check, Severity: config.Severity, ResourceKind: strings.ToLower(kind), Roots: scope, Workspace: config.Options.Scope == "workspace"}, nil
}

func (checks Guards) Check(ctx context.Context, root string, guard entity.Guard) ([]entity.GuardFinding, error) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	tree := workspace.FS()
	if guard.Script != "" {
		if checks.Execute == nil {
			return nil, errors.New("script execution unavailable")
		}
		return checks.Execute(ctx, root, guard)
	}
	switch guard.Check {
	case "project-integrity":
		registry, err := LoadSchemas(root)
		if err != nil {
			return nil, err
		}
		return checkProjects(ctx, tree, guard, registry.Kinds["Task"] != nil)
	case "schema-drift":
		return checkSchemaDrift(workspace, guard)
	case "package-integrity":
		return checkPackageIntegrity(workspace, guard)
	case "manifest-schema":
		registry, err := LoadSchemas(root)
		if err != nil {
			return nil, err
		}
		if err = registry.Check(root, ""); err != nil {
			return []entity.GuardFinding{{Guard: guard.ID, Severity: guard.Severity, Path: "vaibe.yaml", Message: err.Error()}}, nil
		}
		return nil, nil
	case "harness-drift":
		return checks.checkHarnessDrift(workspace, guard)
	case "knowledge-deletions", "portable-paths", "repository-layout":
		return checkGitState(ctx, workspace, guard)
	case "internal-links", "reference-freshness", "glossary-terms":
		return checkMarkdown(ctx, workspace, guard)
	}
	var findings []entity.GuardFinding
	for _, base := range guard.Roots {
		if err := ctx.Err(); err != nil {
			return findings, err
		}
		current, err := checkResourceDirectory(ctx, tree, base, guard)
		findings = append(findings, current...)
		if err != nil {
			return findings, err
		}
	}
	return findings, nil
}

func checkResourceDirectory(ctx context.Context, tree fs.FS, base string, guard entity.Guard) ([]entity.GuardFinding, error) {
	directories, err := resourceDirectories(tree, base)
	if err != nil {
		return nil, err
	}
	directory, err := resourcePath(base, guard.ResourceKind+"s", directories)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(tree, directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var findings []entity.GuardFinding
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return findings, err
		}
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := path.Join(directory, entry.Name())
		target, err := checkResource(tree, guard, dir)
		if err != nil {
			var fileError *fs.PathError
			if errors.As(err, &fileError) && !errors.Is(err, fs.ErrNotExist) {
				return findings, err
			}
			findings = append(findings, entity.GuardFinding{
				Guard: guard.ID, Severity: guard.Severity, Path: target, Message: err.Error(),
			})
		}
	}
	return findings, nil
}

func checkResource(tree fs.FS, guard entity.Guard, dir string) (string, error) {
	main := "RULE.md"
	if guard.ResourceKind == "skill" {
		main = "SKILL.md"
	}
	resource, err := readResourceDefinition(tree, dir, guard.ResourceKind, main)
	if err != nil {
		return path.Join(dir, "vaibe.yaml"), err
	}
	info, err := fs.Stat(tree, resource.Source)
	if errors.Is(err, fs.ErrNotExist) {
		return resource.Source, errors.New("resource entrypoint is missing")
	}
	if err != nil {
		return resource.Source, err
	}
	if !info.Mode().IsRegular() {
		return resource.Source, errors.New("resource entrypoint must be a regular file")
	}
	if guard.Check == "skill-frontmatter" {
		data, err := fs.ReadFile(tree, resource.Source)
		if err != nil {
			return resource.Source, err
		}
		return resource.Source, validateSkillFrontmatter(data, resource.Name, path.Base(dir))
	}
	return resource.Source, nil
}

func validateSkillFrontmatter(data []byte, name, directory string) error {
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSuffix(lines[0], "\r") != "---" {
		return errors.New("skill YAML frontmatter is missing")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSuffix(lines[i], "\r") != "---" {
			continue
		}
		var header struct{ Name, Description string }
		if err := yaml.Unmarshal([]byte(strings.Join(lines[1:i], "\n")), &header); err != nil {
			return fmt.Errorf("invalid skill YAML frontmatter: %w", err)
		}
		if header.Name != name || header.Name != directory || !guardName.MatchString(header.Name) {
			return errors.New("skill frontmatter name must be lowercase kebab-case and match the directory and manifest")
		}
		if strings.TrimSpace(header.Description) == "" {
			return errors.New("skill frontmatter requires a description")
		}
		return nil
	}
	return errors.New("skill YAML frontmatter has no closing delimiter")
}

func readRegular(tree fs.FS, filename string) ([]byte, error) {
	info, err := fs.Stat(tree, filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	return fs.ReadFile(tree, filename)
}
