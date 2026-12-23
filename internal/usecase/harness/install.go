package harness

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"vaibe-os/cli/internal/entity"
)

const VariantDirectory = ".vaibe/var/harnesses"

type Resources interface {
	Load(root string) ([]entity.Resource, error)
}

type Renderer interface {
	RelocateContext(body []byte, target string, files map[string]entity.HarnessFile) []byte
	Render(name string, config entity.Harness, resources []entity.Resource) (map[string]entity.HarnessFile, error)
}

type Output interface {
	Apply(root string, files map[string]entity.HarnessFile) error
}

func Install(repository Repository, resources Resources, renderer Renderer, output Output, start string, enabledOnly bool) (err error) {
	root, err := repository.Find(start)
	if err != nil {
		return err
	}
	unlock, err := repository.Lock(root)
	if err != nil {
		return err
	}
	defer func() {
		if unlockErr := unlock(); err == nil {
			err = unlockErr
		}
	}()

	files, err := BuildFiles(repository, resources, renderer, root)
	if err != nil || (enabledOnly && files == nil) {
		return err
	}
	return output.Apply(root, files)
}

func BuildFiles(repository Repository, resources Resources, renderer Renderer, root string) (map[string]entity.HarnessFile, error) {
	configured, err := repository.Harnesses(root)
	if err != nil {
		return nil, err
	}
	var enabled []string
	for _, name := range slices.Sorted(maps.Keys(configured)) {
		config := configured[name]
		if config.Enabled {
			if !slices.Contains(Available(), name) {
				return nil, fmt.Errorf("unsupported harness %q", name)
			}
			enabled = append(enabled, name)
		}
	}
	if len(enabled) == 0 {
		return nil, nil
	}
	canonical, err := resources.Load(root)
	if err != nil {
		return nil, err
	}
	files := make(map[string]entity.HarnessFile)
	shared := make(map[string]entity.HarnessFile)
	for _, name := range enabled {
		native, err := renderer.Render(name, configured[name], canonical)
		if err != nil {
			return nil, fmt.Errorf("render %s: %w", name, err)
		}
		if rules, ok := native["AGENTS.md"]; ok {
			shared[name] = rules
			delete(native, "AGENTS.md")
		}
		maps.Copy(files, native)
	}
	addSharedRules(renderer, files, shared)
	return files, nil
}

func addSharedRules(renderer Renderer, files, shared map[string]entity.HarnessFile) {
	names := slices.Sorted(maps.Keys(shared))
	if len(names) == 0 {
		return
	}
	first := shared[names[0]]
	allIdentical := true
	for _, name := range names[1:] {
		if !bytes.Equal(first.Content, shared[name].Content) {
			allIdentical = false
			break
		}
	}
	if allIdentical {
		files["AGENTS.md"] = first
		return
	}

	var index strings.Builder
	index.WriteString("# vAIbe-OS rules\n\nRead and follow the instructions for your current harness.\n\n")
	for _, name := range names {
		target := path.Join(VariantDirectory, name, "AGENTS.md")
		context := shared[name]
		context.Content = renderer.RelocateContext(context.Content, target, files)
		files[target] = context
		fmt.Fprintf(&index, "- %s: %q\n", name, target)
	}
	files["AGENTS.md"] = entity.HarnessFile{Content: []byte(index.String())}
}
