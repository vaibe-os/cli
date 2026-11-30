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
	Render(name string, config entity.Harness, resources []entity.Resource) (map[string][]byte, error)
}

type Output interface {
	Apply(root string, files map[string][]byte) error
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

	configured, err := repository.Harnesses(root)
	if err != nil {
		return err
	}
	var enabled []string
	for _, name := range slices.Sorted(maps.Keys(configured)) {
		config := configured[name]
		if config.Enabled {
			if !slices.Contains(Available(), name) {
				return fmt.Errorf("unsupported harness %q", name)
			}
			enabled = append(enabled, name)
		}
	}
	if enabledOnly && len(enabled) == 0 {
		return nil
	}
	var canonical []entity.Resource
	if len(enabled) > 0 {
		canonical, err = resources.Load(root)
		if err != nil {
			return err
		}
	}
	files := make(map[string][]byte)
	shared := make(map[string][]byte)
	for _, name := range enabled {
		native, err := renderer.Render(name, configured[name], canonical)
		if err != nil {
			return fmt.Errorf("render %s: %w", name, err)
		}
		if rules, ok := native["AGENTS.md"]; ok {
			shared[name] = rules
			delete(native, "AGENTS.md")
		}
		maps.Copy(files, native)
	}
	addSharedRules(files, shared)
	return output.Apply(root, files)
}

func addSharedRules(files, shared map[string][]byte) {
	names := slices.Sorted(maps.Keys(shared))
	if len(names) == 0 {
		return
	}
	first := shared[names[0]]
	allIdentical := true
	for _, name := range names[1:] {
		if !bytes.Equal(first, shared[name]) {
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
		files[target] = shared[name]
		fmt.Fprintf(&index, "- %s: %q\n", name, target)
	}
	files["AGENTS.md"] = []byte(index.String())
}
