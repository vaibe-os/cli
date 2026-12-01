package repository

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

const NetworkDirectory = ".vaibe/var/network"

type NetworkPeer struct {
	SigningKey    string `yaml:"signing_key"`
	EncryptionKey string `yaml:"encryption_key"`
	Endpoint      string `yaml:"endpoint"`
	ViaRelay      bool   `yaml:"via_relay"`
}

type NetworkConfig struct {
	ID             string                 `yaml:"id"`
	Peers          map[string]NetworkPeer `yaml:"peers"`
	RelayURL       string                 `yaml:"relay_url"`
	PackageSources map[string]string      `yaml:"package_sources"`
}

func (Instances) Network(root string) (*NetworkConfig, error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return nil, err
	}
	var config struct{ Network *NetworkConfig }
	if err := doc.Decode(&config); err != nil {
		return nil, err
	}
	return config.Network, nil
}

func (Instances) EnableNetwork(root, id string) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "network")
	if index >= 0 {
		entry := mapping.Content[index+1]
		if entry.Kind != yaml.MappingNode {
			return errors.New("network must be a mapping")
		}
		if index := yamlKey(entry, "id"); index >= 0 {
			if entry.Content[index+1].Value != id {
				return errors.New("network identity does not match local keys")
			}
			return nil
		}
		entry.Content = append(entry.Content, yamlString("id"), yamlString(id))
	} else {
		mapping.Content = append(mapping.Content, yamlString("network"), &yaml.Node{
			Kind: yaml.MappingNode, Content: []*yaml.Node{yamlString("id"), yamlString(id)},
		})
	}
	return writeInstance(root, &document)
}

func (Instances) IgnoreNetwork(root string) error {
	path := filepath.Join(root, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	const pattern = "/" + NetworkDirectory + "/"
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		prefix := "\n" + pattern + "\n"
		_, err = file.WriteString(prefix)
	} else {
		_, err = fmt.Fprintln(file, pattern)
	}
	return errors.Join(err, file.Close())
}
