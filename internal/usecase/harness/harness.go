package harness

import (
	"fmt"
	"slices"

	"vaibe-os/cli/internal/entity"
)

func Available() []string {
	return []string{"claude", "codex", "cursor", "kilo", "kimi", "kodik", "opencode", "qwen"}
}

type Repository interface {
	Find(start string) (string, error)
	Lock(root string) (func() error, error)
	Harnesses(root string) (map[string]entity.Harness, error)
	SetHarness(root, name string, remove bool) error
}

func Change(repository Repository, start, name string, remove bool) (err error) {
	if !remove && !slices.Contains(Available(), name) {
		return fmt.Errorf("unsupported harness %q", name)
	}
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
	return repository.SetHarness(root, name, remove)
}
