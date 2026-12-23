package repository

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/harness"
)

func (checks Guards) checkHarnessDrift(workspace *os.Root, guard entity.Guard) ([]entity.GuardFinding, error) {
	if checks.Renderer == nil {
		return nil, errors.New("harness renderer is unavailable")
	}
	f := findings{guard: guard}
	expected, err := harness.BuildFiles(Instances{}, Resources{}, checks.Renderer, workspace.Name())
	if err != nil {
		return nil, err
	}
	index, err := guardHarnessIndex(workspace)
	if err != nil {
		f.advise(harnessIndex, "cannot trust generated file index: "+err.Error(), "review")
		return f.items, nil
	}
	paths := make(map[string]bool)
	for filename := range expected {
		paths[filename] = true
	}
	for filename := range index {
		paths[filename] = true
	}
	for _, filename := range slices.Sorted(maps.Keys(paths)) {
		if !nativePath(filename) {
			f.add(harnessIndex, "generated file index contains an invalid path: "+filename)
			continue
		}
		desired, wanted := expected[filename]
		current, err := readNative(workspace, filename)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return f.items, err
		}
		action := "harness-install"
		if exists && digest(current) != index[filename] {
			action = "review"
		}
		switch {
		case filename == kiloSettings:
			merged, err := mergeKiloSettings(workspace, current, desired.Content, index)
			if err != nil {
				f.add(filename, "managed Kilo settings differ from the canon: "+err.Error())
			} else if !bytes.Equal(current, merged.content) {
				f.add(filename, "managed Kilo settings differ from the canon")
			}
		case filename == kiloSnapshot:
			if _, kiloWanted := expected[kiloSettings]; !kiloWanted && exists {
				f.add(filename, "obsolete generated Kilo settings snapshot")
			}
		case !wanted && exists:
			f.advise(filename, "obsolete generated file", action)
		case wanted && !exists:
			f.advise(filename, "expected generated file is missing", action)
		case wanted && !bytes.Equal(current, desired.Content):
			f.advise(filename, "generated file differs from the canon", action)
		case wanted && index[filename] == "":
			f.advise(harnessIndex, "missing index entry for "+filename+"; verify file ownership", "review")
			return f.items, nil
		case wanted && index[filename] != digest(current):
			f.advise(filename, "index digest differs from the generated file", "review")
		case wanted:
			info, err := workspace.Stat(filename)
			if err != nil {
				return f.items, err
			}
			if (info.Mode().Perm()&0o111 != 0) != desired.Executable {
				f.advise(filename, "generated file execute permission differs from the canon", action)
			}
		}
	}
	return f.items, nil
}

func guardHarnessIndex(workspace *os.Root) (map[string]string, error) {
	data, err := readNative(workspace, harnessIndex)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = readNative(workspace, legacyHarnessIndex)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var index map[string]string
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, err
	}
	return index, validateIndex(index)
}

func validateIndex(index map[string]string) error {
	if index == nil {
		return errors.New("null index")
	}
	for name, value := range index {
		b, err := hex.DecodeString(value)
		if !nativePath(name) || err != nil || len(b) != 32 {
			return fmt.Errorf("invalid index entry for %q", name)
		}
	}
	return nil
}
