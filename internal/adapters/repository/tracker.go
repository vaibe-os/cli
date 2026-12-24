package repository

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Store only a one-way operation identifier. An uncertain POST is reconciled
// by rereading the tracker. A second local process must not retry the POST.
func ReserveTrackerWrite(origin, operation string) error {
	home, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "vaibe", "tracker-attempts")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	name := fmt.Sprintf("%x", sha256.Sum256([]byte(origin+"/"+operation)))
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("attempt already reserved, inspect the tracker before starting a new operation")
	}
	if err != nil {
		return err
	}
	return f.Close()
}
