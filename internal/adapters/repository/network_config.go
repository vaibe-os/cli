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

func (repo Instances) SetNetworkListen(root, address string) error {
	config, err := repo.Network(root)
	if err != nil {
		return err
	}
	config.Listen = address
	return writeNetwork(root, config)
}

func (repo Instances) AddNetworkPeer(root, id string, peer NetworkPeer) error {
	config, err := repo.Network(root)
	if err != nil {
		return err
	}
	if previous, found := config.Peers[id]; found && previous.SigningKey != "" {
		if previous == peer {
			return nil
		}
		if previous.Fingerprint != "" || previous.ViaRelay || peer.ViaRelay ||
			previous.SigningKey != peer.SigningKey || previous.EncryptionKey != peer.EncryptionKey || previous.Endpoint != peer.Endpoint {
			return fmt.Errorf("peer %s already exists with different settings", id)
		}
	}
	config.Peers[id] = peer
	return writeNetwork(root, config)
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

type networkRelay struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name,omitempty"`
}

type NetworkConfig struct {
	ID               string                 `yaml:"id"`
	Peers            map[string]NetworkPeer `yaml:"peers"`
	Relay            *networkRelay          `yaml:"relay,omitempty"`
	RelayURL         string                 `yaml:"relay_url,omitempty"`
	RelayID          string                 `yaml:"relay_id,omitempty"`
	RelayFingerprint string                 `yaml:"relay_fingerprint,omitempty"`
	Listen           string                 `yaml:"listen,omitempty"`
}

type networkLocal struct {
	ID               string                 `yaml:"id"`
	Listen           string                 `yaml:"listen,omitempty"`
	RelayID          string                 `yaml:"relay_id,omitempty"`
	RelayURL         string                 `yaml:"relay_url,omitempty"`
	RelayFingerprint string                 `yaml:"relay_fingerprint,omitempty"`
	Peers            map[string]NetworkPeer `yaml:"peers,omitempty"`
}

type localNetworkSchema struct {
	Kind    string  `yaml:"kind"`
	Version float64 `yaml:"version"`
}

func (repo Instances) SetNetworkRelay(root, endpoint, id, fingerprint string) error {
	config, err := repo.Network(root)
	if err != nil {
		return err
	}
	if config.Relay == nil || config.Relay.ID != id {
		config.Relay = &networkRelay{ID: id}
	}
	config.RelayURL, config.RelayID, config.RelayFingerprint = endpoint, id, fingerprint
	return writeNetwork(root, config)
}

func (Instances) Network(root string) (*NetworkConfig, error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return nil, err
	}
	var config struct{ Network *NetworkConfig }
	if err := doc.Decode(&config); err != nil || config.Network == nil {
		return config.Network, err
	}
	network := config.Network
	if network.Relay != nil {
		if network.RelayID != "" && network.RelayID != network.Relay.ID {
			return nil, errors.New("conflicting relay IDs in vaibe.yaml")
		}
		network.RelayID = network.Relay.ID
	}
	if network.Peers == nil {
		network.Peers = make(map[string]NetworkPeer)
	}
	var local networkLocal
	err = ReadNetworkState(filepath.Join(root, NetworkDirectory, "settings.yaml"), "NetworkSettings", &local)
	if errors.Is(err, os.ErrNotExist) {
		return network, nil
	}
	if err != nil {
		return nil, err
	}
	if local.ID != network.ID {
		return nil, errors.New("local network settings belong to a different instance")
	}
	if local.Listen != "" {
		network.Listen = local.Listen
	}
	if local.RelayURL != "" && local.RelayID == network.RelayID {
		network.RelayURL, network.RelayFingerprint = local.RelayURL, local.RelayFingerprint
	}
	for id, peer := range local.Peers {
		if declared, found := network.Peers[id]; found {
			if declared.Name != "" {
				peer.Name = declared.Name
			}
			network.Peers[id] = peer
		}
	}
	return network, nil
}

func (repo Instances) MigrateNetwork(root string) error {
	required, err := repo.NetworkMigrationNeeded(root)
	if err != nil || !required {
		return err
	}
	config, err := repo.Network(root)
	if err != nil {
		return err
	}
	return writeNetwork(root, config)
}

func (Instances) NetworkMigrationNeeded(root string) (bool, error) {
	doc, _, err := readInstance(root)
	if err != nil {
		return false, err
	}
	mapping := doc.Content[0]
	index := yamlKey(mapping, "network")
	if index < 0 {
		return false, nil
	}
	network := mapping.Content[index+1]
	for _, key := range []string{"listen", "relay_url", "relay_id", "relay_fingerprint"} {
		if yamlKey(network, key) >= 0 {
			return true, nil
		}
	}
	if index := yamlKey(network, "peers"); index >= 0 {
		peers := network.Content[index+1]
		for index := 1; index < len(peers.Content); index += 2 {
			peer := peers.Content[index]
			for key := 0; key < len(peer.Content); key += 2 {
				if peer.Content[key].Value != "name" {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func writeNetwork(root string, config *NetworkConfig) error {
	doc, _, err := readInstance(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, NetworkDirectory)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	local := networkLocal{ID: config.ID, Listen: config.Listen, RelayURL: config.RelayURL,
		RelayID: config.RelayID, RelayFingerprint: config.RelayFingerprint, Peers: config.Peers}
	relay := config.Relay
	if relay == nil && config.RelayID != "" {
		relay = &networkRelay{ID: config.RelayID}
	}
	manifest := struct {
		ID    string        `yaml:"id"`
		Relay *networkRelay `yaml:"relay,omitempty"`
		Peers map[string]struct {
			Name string `yaml:"name,omitempty"`
		} `yaml:"peers,omitempty"`
	}{ID: config.ID, Relay: relay}
	manifest.Peers = make(map[string]struct {
		Name string `yaml:"name,omitempty"`
	}, len(config.Peers))
	for id, peer := range config.Peers {
		manifest.Peers[id] = struct {
			Name string `yaml:"name,omitempty"`
		}{Name: peer.Name}
	}
	var node yaml.Node
	if err := node.Encode(manifest); err != nil {
		return err
	}
	if err := WriteNetworkState(filepath.Join(dir, "settings.yaml"), "NetworkSettings", local); err != nil {
		return err
	}
	setNetworkValue(doc.Content[0], "network", &node)
	return writeInstance(root, &doc)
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
	return appendIgnorePatterns(root, "/"+NetworkDirectory+"/")
}

func appendIgnorePatterns(root string, patterns ...string) error {
	path := filepath.Join(root, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	existing := make(map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		existing[strings.TrimSpace(line)] = true
	}
	var addition strings.Builder
	for _, pattern := range patterns {
		if !existing[pattern] {
			addition.WriteString(pattern + "\n")
		}
	}
	if addition.Len() == 0 {
		return nil
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	prefix := ""
	if len(data) > 0 && data[len(data)-1] != '\n' {
		prefix = "\n"
	}
	_, err = file.WriteString(prefix + addition.String())
	return errors.Join(err, file.Close())
}
