package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

func ReadNetworkState(path, kind string, output any) error {
	data, err := readRegularNetworkFile(path)
	if err != nil {
		return err
	}
	var schema struct{ Schema localNetworkSchema }
	if err := yaml.Unmarshal(data, &schema); err != nil {
		return err
	}
	if schema.Schema.Kind != kind || schema.Schema.Version != 1 {
		return fmt.Errorf("invalid %s state schema", kind)
	}
	return yaml.Unmarshal(data, output)
}

func ReadLegacyNetworkState(path, kind, legacy string, output any) error {
	usedLegacy, err := readNetworkStateWithFallback(path, kind, legacy, output)
	if err != nil || !usedLegacy {
		return err
	}
	if err := writeNetworkState(path, kind, output, true); errors.Is(err, os.ErrExist) {
		if err := ReadNetworkState(path, kind, output); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := os.Remove(legacy); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// InspectNetworkState accepts legacy state without rewriting it.
func InspectNetworkState(path, kind, legacy string, output any) error {
	_, err := readNetworkStateWithFallback(path, kind, legacy, output)
	return err
}

func readNetworkStateWithFallback(path, kind, legacy string, output any) (bool, error) {
	err := ReadNetworkState(path, kind, output)
	if !errors.Is(err, os.ErrNotExist) || legacy == "" {
		return false, err
	}
	data, err := readRegularNetworkFile(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return false, ReadNetworkState(path, kind, output)
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, output)
}

func readRegularNetworkFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("network state must use regular files")
	}
	return os.ReadFile(path)
}

func WriteNetworkState(path, kind string, value any) error {
	return writeNetworkState(path, kind, value, false)
}

func writeNetworkState(path, kind string, value any, exclusive bool) error {
	var node, schema yaml.Node
	if err := node.Encode(value); err != nil {
		return err
	}
	if err := schema.Encode(localNetworkSchema{Kind: kind, Version: 1}); err != nil {
		return err
	}
	version := schema.Content[yamlKey(&schema, "version")+1]
	version.Tag, version.Value = "!!float", "1.0"
	node.Content = append([]*yaml.Node{yamlString("schema"), &schema}, node.Content...)
	file, err := os.CreateTemp(filepath.Dir(path), ".network-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := yaml.NewEncoder(file)
	encoder.SetIndent(2)
	if err := errors.Join(encoder.Encode(&node), encoder.Close(), file.Sync(), file.Close()); err != nil {
		return err
	}
	if exclusive {
		return os.Link(file.Name(), path)
	}
	return os.Rename(file.Name(), path)
}
