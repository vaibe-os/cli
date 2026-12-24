package repository

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/usecase/device"
)

type Devices struct{ dir string }

func DeviceStore(folder string) (Devices, error) {
	var store Devices
	base, err := os.UserConfigDir()
	if err != nil {
		return store, err
	}
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return store, err
	}
	base = filepath.Join(base, "vaibe", "devices")
	if err = os.MkdirAll(base, 0700); err != nil {
		return store, err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return store, err
	}
	if rel, e := filepath.Rel(root, base); e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return store, errors.New("device storage must be outside the instance")
	}
	for dir := base; ; dir = filepath.Dir(dir) {
		if _, e := os.Lstat(filepath.Join(dir, ".git")); e == nil {
			return store, errors.New("choose a private user configuration folder outside Git for devices")
		} else if !os.IsNotExist(e) {
			return store, e
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	store.dir = filepath.Join(base, fmt.Sprintf("%x", sha256.Sum256([]byte(root))))
	if err = os.Mkdir(store.dir, 0700); err != nil && !os.IsExist(err) {
		return store, err
	}
	info, err := os.Lstat(store.dir)
	if err != nil {
		return store, err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return store, errors.New("device folder must be private")
	}
	return store, nil
}

func (s Devices) Device() (st device.State, err error) {
	path := filepath.Join(s.dir, "device.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return st, errors.New("device credentials must be a private regular file")
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	err = json.Unmarshal(data, &st)
	return
}

func (s Devices) Save(st device.State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "device.json")
	if st.Member.Device == 0 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return errors.Join(err, f.Sync(), f.Close())
	}
	f, err := os.CreateTemp(s.dir, ".joining-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s Devices) Forget() error { return os.Remove(filepath.Join(s.dir, "device.json")) }

func (s Devices) Key(hash string) (string, error) {
	path := filepath.Join(s.dir, "op-"+hash)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		data, e := os.ReadFile(path)
		return strings.TrimSpace(string(data)), e
	}
	if err != nil {
		return "", err
	}
	key := uuid.NewString()
	_, err = f.WriteString(key)
	return key, errors.Join(err, f.Sync(), f.Close())
}
