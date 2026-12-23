package repository

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"vaibe-os/cli/internal/entity"
)

type HarnessFiles struct{}

const (
	harnessIndex       = ".vaibe/var/harness-files.json"
	legacyHarnessIndex = ".vaibe/harness-files.json"
)

func (HarnessFiles) Apply(root string, files map[string]entity.HarnessFile) error {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer workspace.Close()
	previous := make(map[string]string)
	legacy, legacyErr := readNative(workspace, legacyHarnessIndex)
	if legacyErr != nil && !errors.Is(legacyErr, fs.ErrNotExist) {
		return legacyErr
	}
	data, err := readNative(workspace, harnessIndex)
	if errors.Is(err, fs.ErrNotExist) && legacyErr == nil {
		data, err = legacy, nil
	}
	if err == nil {
		if err := json.Unmarshal(data, &previous); err != nil {
			return fmt.Errorf("read generated file index: %w", err)
		}
		if err := validateIndex(previous); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	next := make(map[string]string)
	if content, ok := files[kiloSettings]; ok {
		files[kiloSnapshot] = content
	}
	paths := make(map[string]bool)
	for filename := range previous {
		paths[filename] = true
	}
	for filename := range files {
		paths[filename] = true
	}
	var write, remove []string
	for _, filename := range slices.Sorted(maps.Keys(paths)) {
		if !nativePath(filename) {
			return fmt.Errorf("invalid generated file path %q", filename)
		}
		current, err := readNative(workspace, filename)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		file, desired := files[filename]
		content := file.Content
		old, owned := previous[filename]
		if filename == kiloSettings && (desired || (exists && owned)) {
			merged, err := mergeKiloSettings(workspace, current, content, previous)
			if err != nil {
				return fmt.Errorf("%s: %w", filename, err)
			}
			if desired {
				files[kiloSnapshot] = entity.HarnessFile{Content: merged.snapshot}
			}
			if merged.content == nil {
				if exists {
					remove = append(remove, filename)
				}
			} else {
				if !bytes.Equal(current, merged.content) {
					files[filename] = entity.HarnessFile{Content: merged.content}
					write = append(write, filename)
				}
				if desired {
					next[filename] = digest(merged.content)
				}
			}
			continue
		}
		if !desired {
			if exists && digest(current) == old {
				remove = append(remove, filename)
			}
			continue
		}
		hash := digest(content)
		if exists && digest(current) == hash {
			if owned {
				next[filename] = hash
				info, err := workspace.Stat(filename)
				if err != nil {
					return err
				}
				if (info.Mode().Perm()&0o111 != 0) != file.Executable {
					write = append(write, filename)
				}
			}
			continue
		}
		if exists && (!owned || digest(current) != old) {
			return fmt.Errorf("cannot overwrite existing or modified file %s", filename)
		}
		write = append(write, filename)
		next[filename] = hash
	}
	oldIgnore, err := readNative(workspace, ".gitignore")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	newIgnore, err := harnessIgnore(string(oldIgnore), next)
	if err != nil {
		return err
	}
	for _, filename := range write {
		if err := writeNative(workspace, filename, files[filename]); err != nil {
			return err
		}
	}
	for _, filename := range remove {
		if err := workspace.Remove(filename); err != nil {
			return err
		}
	}
	if len(next) > 0 {
		data, err = json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		if err := writeNative(workspace, harnessIndex, entity.HarnessFile{Content: append(data, '\n')}); err != nil {
			return err
		}
	} else if err := workspace.Remove(harnessIndex); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if legacyErr == nil {
		if err := workspace.Remove(legacyHarnessIndex); err != nil {
			return err
		}
	}
	if newIgnore != string(oldIgnore) {
		return writeNative(workspace, ".gitignore", entity.HarnessFile{Content: []byte(newIgnore)})
	}
	return nil
}

func nativePath(filename string) bool {
	if !fs.ValidPath(filename) {
		return false
	}
	switch filename {
	case "AGENTS.md", "CLAUDE.md", "QWEN.md", ".mcp.json":
		return true
	}
	for _, prefix := range []string{
		".agents/skills/", ".claude/", ".codex/", ".cursor/", ".kilo/",
		".kimi-code/", ".kodik/", ".opencode/", ".qwen/", ".vaibe/var/harnesses/",
	} {
		if strings.HasPrefix(filename, prefix) {
			return true
		}
	}
	return false
}

func readNative(workspace *os.Root, filename string) ([]byte, error) {
	name := ""
	for part := range strings.SplitSeq(filename, "/") {
		name = path.Join(name, part)
		info, err := workspace.Lstat(name)
		if err != nil {
			return nil, err
		}
		if (name == filename && !info.Mode().IsRegular()) || (name != filename && !info.IsDir()) {
			return nil, fmt.Errorf("unexpected file type at %s", name)
		}
	}
	return workspace.ReadFile(filename)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeNative(workspace *os.Root, filename string, file entity.HarnessFile) error {
	if err := workspace.MkdirAll(path.Dir(filename), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(workspace.Name(), ".vaibe-harness-*")
	if err != nil {
		return err
	}
	name := filepath.Base(temp.Name())
	defer workspace.Remove(name)
	mode := fs.FileMode(0o644)
	if file.Executable {
		mode = 0o755
	}
	_, writeErr := temp.Write(file.Content)
	if err := errors.Join(writeErr, temp.Chmod(mode), temp.Close()); err != nil {
		return err
	}
	return workspace.Rename(name, filename)
}
