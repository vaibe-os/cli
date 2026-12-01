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
	Name          string `yaml:"name,omitempty" json:"name,omitempty"`
	Summary       string `yaml:"summary,omitempty" json:"summary,omitempty"`
	SigningKey    string `yaml:"signing_key"`
	EncryptionKey string `yaml:"encryption_key"`
	Endpoint      string `yaml:"endpoint,omitempty"`
	ViaRelay      bool   `yaml:"via_relay"`
	Fingerprint   string `yaml:"tls_fingerprint,omitempty"`
}

func (Instances) SetNetworkListen(root, address string) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "network")
	if index < 0 {
		return errors.New("initialize the network first")
	}
	network := mapping.Content[index+1]
	setNetworkValue(network, "listen", yamlString(address))
	return writeInstance(root, &document)
}

func (Instances) AddNetworkPeer(root, id string, peer NetworkPeer) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "network")
	if index < 0 {
		return errors.New("initialize the network first")
	}
	network := mapping.Content[index+1]
	peers := &yaml.Node{Kind: yaml.MappingNode}
	if index := yamlKey(network, "peers"); index >= 0 {
		peers = network.Content[index+1]
		if peers.Kind != yaml.MappingNode {
			return errors.New("network.peers must be a mapping")
		}
		if index := yamlKey(peers, id); index >= 0 {
			var previous NetworkPeer
			if err := peers.Content[index+1].Decode(&previous); err != nil {
				return err
			}
			if previous == peer {
				return nil
			}
			if previous.Fingerprint != "" || previous.ViaRelay || peer.ViaRelay ||
				previous.SigningKey != peer.SigningKey || previous.EncryptionKey != peer.EncryptionKey || previous.Endpoint != peer.Endpoint {
				return fmt.Errorf("peer %s already exists with different settings", id)
			}
		}
	} else {
		setNetworkValue(network, "peers", peers)
	}
	var value yaml.Node
	if err := value.Encode(peer); err != nil {
		return err
	}
	setNetworkValue(peers, id, &value)
	return writeInstance(root, &document)
}

func setNetworkValue(mapping *yaml.Node, key string, value *yaml.Node) {
	if index := yamlKey(mapping, key); index >= 0 {
		mapping.Content[index+1] = value
	} else {
		mapping.Content = append(mapping.Content, yamlString(key), value)
	}
}

func (Instances) NetworkProfile(root string) (name, summary string, err error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return "", "", err
	}
	var profile struct{ Name, Summary string }
	err = doc.Decode(&profile)
	return profile.Name, profile.Summary, err
}

type NetworkConfig struct {
	ID               string                 `yaml:"id"`
	Peers            map[string]NetworkPeer `yaml:"peers"`
	RelayURL         string                 `yaml:"relay_url"`
	RelayID          string                 `yaml:"relay_id"`
	RelayFingerprint string                 `yaml:"relay_fingerprint"`
	Listen           string                 `yaml:"listen"`
}

func (Instances) SetNetworkRelay(root, endpoint, id, fingerprint string) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "network")
	if index < 0 {
		return errors.New("initialize the network first")
	}
	network := mapping.Content[index+1]
	setNetworkValue(network, "relay_url", yamlString(endpoint))
	setNetworkValue(network, "relay_id", yamlString(id))
	setNetworkValue(network, "relay_fingerprint", yamlString(fingerprint))
	return writeInstance(root, &document)
}

func (Instances) RouteNetworkPeer(root, id string, viaRelay bool) error {
	document, _, err := readInstance(root)
	if err != nil {
		return err
	}
	mapping := document.Content[0]
	index := yamlKey(mapping, "network")
	if index < 0 {
		return errors.New("initialize the network first")
	}
	network := mapping.Content[index+1]
	if viaRelay && yamlKey(network, "relay_url") < 0 {
		return errors.New("join a coordinator first")
	}
	index = yamlKey(network, "peers")
	if index < 0 {
		return errors.New("no configured peers")
	}
	peers := network.Content[index+1]
	index = yamlKey(peers, id)
	if index < 0 {
		return errors.New("unknown peer")
	}
	peer := peers.Content[index+1]
	if !viaRelay && yamlKey(peer, "endpoint") < 0 {
		return errors.New("peer has no direct endpoint")
	}
	var flag yaml.Node
	if err := flag.Encode(viaRelay); err != nil {
		return err
	}
	setNetworkValue(peer, "via_relay", &flag)
	return writeInstance(root, &document)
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
