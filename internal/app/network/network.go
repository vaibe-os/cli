package network

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

type runtime struct {
	root             string
	service          usecase.Service
	store            *repository.NetworkStore
	routes           map[string]driver.Destination
	relay            string
	relayID          string
	relayFingerprint string
	listen           string
	identity         driver.Identity
	peerDirectory    map[string]repository.NetworkPeer
	peerMembers      map[string][]entity.TeamMember
}

func instanceRoot() (string, error) {
	start, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return (repository.Instances{}).Find(start)
}

func Init(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network init")
	}
	address := cmd.String("listen")
	if address != "" {
		if err := validateListen(address); err != nil {
			return err
		}
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	identity, err := ensureStandaloneNetwork(root, address)
	if err != nil {
		return err
	}
	return printIdentity(cmd.Writer, identity)
}

func ensureStandaloneNetwork(root, address string) (driver.Identity, error) {
	if address != "" {
		if err := validateListen(address); err != nil {
			return driver.Identity{}, err
		}
	}
	client, err := teamClientAt(root)
	if err != nil {
		return driver.Identity{}, err
	}
	if client != nil {
		return driver.Identity{}, errors.New("this clone uses the team server for network operations")
	}
	return ensureNetwork(root, address)
}

func ensureNetwork(root, address string) (driver.Identity, error) {
	var identity driver.Identity
	repo := repository.Instances{}
	dir := filepath.Join(root, repository.NetworkDirectory)
	path := filepath.Join(dir, "identity.yaml")
	if address == "" {
		config, err := repo.Network(root)
		if err != nil {
			return identity, err
		}
		required, err := repo.NetworkMigrationNeeded(root)
		if err != nil {
			return identity, err
		}
		if config != nil && config.ID != "" && !required {
			err := repository.ReadNetworkState(path, "NetworkIdentity", &identity)
			if err == nil && localTLSExists(dir) {
				if config.ID != identity.ID {
					return identity, errors.New("network ID does not match local keys")
				}
				_, _, err := identity.PublicKeys()
				return identity, err
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return identity, err
			}
		}
	}
	unlock, err := repo.Lock(root)
	if err != nil {
		return identity, err
	}
	defer unlock()
	config, err := repo.Network(root)
	if err != nil {
		return identity, err
	}
	if err := repo.IgnoreNetwork(root); err != nil {
		return identity, err
	}
	if err := privateDirectory(dir); err != nil {
		return identity, err
	}
	identity, err = readIdentity(path)
	if errors.Is(err, fs.ErrNotExist) {
		if config != nil && config.ID != "" {
			return identity, errors.New("network is configured but local keys are missing; restore .vaibe/var/network/identity.yaml or join the team from a clone")
		}
		identity, err = driver.NewIdentity()
		if err == nil {
			err = saveIdentity(path, identity)
		}
	}
	if err != nil {
		return identity, err
	}
	if _, _, err := identity.PublicKeys(); err != nil {
		return identity, err
	}
	if config != nil && config.ID != "" && config.ID != identity.ID {
		return identity, errors.New("network ID does not match local keys")
	}
	if err := driver.CreateLocalTLS(dir, identity.ID); err != nil {
		return identity, err
	}
	if err := repo.EnableNetwork(root, identity.ID); err != nil {
		return identity, err
	}
	if err := repo.MigrateNetwork(root); err != nil {
		return identity, err
	}
	if address != "" {
		err = repo.SetNetworkListen(root, address)
	}
	return identity, err
}

func localTLSExists(dir string) bool {
	for _, name := range []string{"tls.crt", "tls.key", "ca.crt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

func Status(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network status")
	}
	client, err := teamClient()
	if err != nil {
		return err
	}
	if client != nil {
		return writeTeamRequest(ctx, cmd.Writer, client, teamRequest{Action: "status"})
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	identity, err := ensureNetwork(root, "")
	if err != nil {
		return err
	}

	return printIdentity(cmd.Writer, identity)
}

func printIdentity(out io.Writer, identity driver.Identity) error {
	signing, encryption, err := identity.PublicKeys()
	if err != nil {
		return err
	}
	return writeJSON(out, map[string]string{
		"id": identity.ID, "signing_key": signing, "encryption_key": encryption,
	})
}

func openRuntime() (*runtime, error) {
	root, err := instanceRoot()
	if err != nil {
		return nil, err
	}
	if _, err := ensureStandaloneNetwork(root, ""); err != nil {
		return nil, err
	}
	return openRuntimeAt(root)
}

func openRuntimeAt(root string) (*runtime, error) {
	return openRuntimeWithAccess(root, repository.OpenNetworkStore, repository.ReadLegacyNetworkState)
}

type stateReader func(path, kind, legacy string, target any) error

func openRuntimeWithAccess(root string, openStore func(string) (*repository.NetworkStore, error), readState stateReader) (*runtime, error) {
	config, err := (repository.Instances{}).Network(root)
	if err != nil {
		return nil, err
	}
	if config == nil || !driver.ValidID(config.ID) {
		return nil, errors.New("network is not initialized; run vaibe network init")
	}
	dir := filepath.Join(root, repository.NetworkDirectory)
	identity, err := readIdentityState(filepath.Join(dir, "identity.yaml"), readState)
	if err != nil {
		return nil, err
	}
	if identity.ID != config.ID {
		return nil, errors.New("network ID does not match local keys")
	}
	if _, _, err := identity.PublicKeys(); err != nil {
		return nil, err
	}
	var relay string
	if config.RelayURL != "" {
		relay, err = driver.Endpoint(config.RelayURL)
		if err != nil {
			return nil, fmt.Errorf("relay_url: %w", err)
		}
	}
	if (config.RelayFingerprint != "" || (relay != "" && config.RelayID != "")) &&
		(relay == "" || !driver.ValidID(config.RelayID) || !driver.ValidFingerprint(config.RelayFingerprint)) {
		return nil, errors.New("local relay settings require a matching relay ID and TLS fingerprint")
	}
	relayID := config.RelayID
	if relay == "" {
		relayID = ""
	}
	peers := make(map[string]usecase.PeerKeys)
	routes := make(map[string]driver.Destination)
	directory := make(map[string]repository.NetworkPeer)
	members := make(map[string][]entity.TeamMember)
	for id, peer := range config.Peers {
		if !driver.ValidID(id) || id == config.ID {
			return nil, fmt.Errorf("invalid peer ID %q", id)
		}
		if peer.SigningKey == "" && peer.EncryptionKey == "" {
			continue
		}
		if err := driver.ValidateKeys(peer.SigningKey, peer.EncryptionKey); err != nil {
			return nil, fmt.Errorf("peer %s: %w", id, err)
		}
		if peer.Fingerprint != "" && !driver.ValidFingerprint(peer.Fingerprint) {
			return nil, fmt.Errorf("invalid TLS fingerprint for direct peer %s", id)
		}
		if relayID != "" && peer.ViaRelay {
			// A managed relay decides which relay peers are currently visible.
			continue
		}
		directory[id] = peer
		peers[id] = usecase.PeerKeys{Signing: peer.SigningKey, Encryption: peer.EncryptionKey}
		switch {
		case peer.ViaRelay && relay != "":
			routes[id] = driver.Destination{ViaRelay: true}
		case !peer.ViaRelay && peer.Endpoint != "":
			endpoint, err := driver.Endpoint(peer.Endpoint)
			if err != nil {
				return nil, fmt.Errorf("peer %s: %w", id, err)
			}
			routes[id] = driver.Destination{Endpoint: endpoint, Fingerprint: peer.Fingerprint}
		default:
			return nil, fmt.Errorf("peer %s requires either endpoint or via_relay with a relay_url", id)
		}
	}
	store, err := openStore(dir)
	if err != nil {
		return nil, err
	}
	if relayID != "" {
		discovered, err := store.RelayPeers(context.Background(), relayID)
		if err != nil {
			store.Close()
			return nil, err
		}
		for _, peer := range discovered {
			if pinned, known := config.Peers[peer.ID]; known {
				if pinned.SigningKey != peer.SigningKey || pinned.EncryptionKey != peer.EncryptionKey {
					continue
				}
				if !pinned.ViaRelay {
					if pinned.Name == "" {
						pinned.Name = peer.Name
					}
					if pinned.Summary == "" {
						pinned.Summary = peer.Summary
					}
					members[peer.ID] = peer.Members
					directory[peer.ID] = pinned
					continue
				}
			}
			members[peer.ID] = peer.Members
			directory[peer.ID] = repository.NetworkPeer{Name: peer.Name, Summary: peer.Summary, ViaRelay: true}
			peers[peer.ID] = usecase.PeerKeys{Signing: peer.SigningKey, Encryption: peer.EncryptionKey}
			routes[peer.ID] = driver.Destination{ViaRelay: true}
		}
	}
	service := usecase.Service{ID: config.ID, Peers: peers, Codec: identity, Store: store,
		Validate: func(key entity.MessageType, payload json.RawMessage) (bool, error) {
			types, err := repository.LoadMessageTypes(root)
			if err != nil {
				return false, err
			}
			known, e := types.Validate(key, payload)
			if known && e == nil {
				e = checkDelivery(root, types[key], payload)
			}
			return known, e
		},
	}
	return &runtime{root: root, service: service, store: store, routes: routes, relay: relay,
		relayID: relayID, relayFingerprint: config.RelayFingerprint, listen: config.Listen, identity: identity, peerDirectory: directory, peerMembers: members}, nil
}

func privateDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("network state must be stored in a local directory")
	}
	return nil
}

func readIdentity(filename string) (driver.Identity, error) {
	return readIdentityState(filename, repository.ReadLegacyNetworkState)
}

func readIdentityState(filename string, readState stateReader) (driver.Identity, error) {
	var identity driver.Identity
	err := readState(filename, "NetworkIdentity", strings.TrimSuffix(filename, ".yaml")+".json", &identity)
	return identity, err
}

func saveIdentity(filename string, identity driver.Identity) error {
	return repository.WriteNetworkState(filename, "NetworkIdentity", identity)
}

func tlsFiles(cmd *cli.Command) driver.TLSFiles {
	return driver.TLSFiles{Certificate: cmd.String("tls-cert"), Key: cmd.String("tls-key"), CA: cmd.String("tls-ca")}
}

func (instance *runtime) tlsConfig(cmd *cli.Command) (*tls.Config, error) {
	return loadTLS(filepath.Join(instance.root, repository.NetworkDirectory), instance.service.ID, tlsFiles(cmd))
}

func loadTLS(directory, id string, files driver.TLSFiles) (*tls.Config, error) {
	if files.Certificate == "" {
		files.Certificate = filepath.Join(directory, "tls.crt")
	}
	if files.Key == "" {
		files.Key = filepath.Join(directory, "tls.key")
	}
	if files.CA == "" {
		files.CA = filepath.Join(directory, "ca.crt")
	}
	config, err := files.Config()
	if err != nil {
		return nil, fmt.Errorf("load instance TLS credentials: %w", err)
	}
	return config, driver.ValidateIdentity(config, id)
}

func (instance *runtime) listenAddress(override string) string {
	if override != "" {
		return override
	}
	if instance.listen != "" {
		return instance.listen
	}
	return "127.0.0.1:8433"
}

func runNetwork(ctx context.Context, cmd *cli.Command, ready func() error) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network start [options]")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return err
	}

	address := instance.listenAddress(cmd.String("listen"))
	fmt.Fprintf(cmd.Writer, "Receiving direct messages on %s and synchronizing every 5 seconds.\n", address)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- instance.sync(ctx, cmd, config, true) }()
	err = instance.serve(ctx, address, config, ready)
	cancel()
	return errors.Join(err, <-done)
}

func Serve(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network serve [options]")
	}
	root, err := instanceRoot()
	if err != nil {
		return err
	}
	if _, err := ensureStandaloneNetwork(root, cmd.String("listen")); err != nil {
		return err
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return err
	}
	defer instance.store.Close()
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return err
	}
	return instance.serve(ctx, instance.listenAddress(cmd.String("listen")), config, nil)
}

func (instance *runtime) serve(ctx context.Context, address string, config *tls.Config, ready func() error) error {
	mux := http.NewServeMux()
	mux.Handle("POST /v1/pair", instance.pairHandler())
	mux.Handle("/v1/messages", driver.DirectRequests(
		func(ctx context.Context, wire string, ref entity.MessageRef) error {
			active, err := openRuntimeAt(instance.root)
			if err != nil {
				return err
			}
			defer active.store.Close()
			return active.service.Receive(ctx, wire, ref)
		},
		func(request *http.Request) string {
			id, _ := driver.RequestCertificate(request)
			state, err := (repository.Instances{}).Network(instance.root)
			if err != nil || state == nil {
				return ""
			}
			peer, found := state.Peers[id]
			if !found || peer.ViaRelay || !driver.TrustedCertificate(request, config.ClientCAs, peer.Fingerprint) {
				return ""
			}
			return id
		}))
	return driver.ServePeers(ctx, address, config, mux, ready)
}

func Sync(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe message sync [--watch] [TLS options]")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return err
	}
	return instance.sync(ctx, cmd, config, cmd.Bool("watch"))
}

func (instance *runtime) sync(ctx context.Context, cmd *cli.Command, config *tls.Config, watch bool) error {
	lastWaiting := make(map[entity.MessageRef]bool)
	sync := func() error {
		active, err := openRuntimeAt(instance.root)
		if err != nil {
			return err
		}
		defer active.store.Close()
		var refreshErr error
		if active.relayID != "" {
			profile, err := active.relayProfile()
			if err != nil {
				return err
			}
			refreshErr = active.refreshRelayPeers(ctx, config, active.relay, active.relayID, active.relayFingerprint, profile)
			if refreshErr == nil {
				active, err = openRuntimeAt(instance.root)
				if err != nil {
					return err
				}
				defer active.store.Close()
			} else {
				// Relay mail needs a current directory to verify senders. Direct routes stay available.
				active.relay = ""
			}
		}
		transport := driver.NewRelayTransport(config, active.routes, active.relay, active.relayID, active.relayFingerprint)
		defer transport.Close()
		syncErr := errors.Join(refreshErr, active.service.Sync(ctx, transport))
		rows, err := instance.store.List(ctx, "in")
		if err != nil {
			return errors.Join(syncErr, err)
		}
		waiting := make(map[entity.MessageRef]bool)
		for _, record := range rows {
			if record.State != entity.AwaitingPackage {
				continue
			}
			ref := entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}
			waiting[ref] = true
			if !lastWaiting[ref] {
				_, err := fmt.Fprintf(cmd.Writer, "Message %s from %s needs %s/%s v%d. Review it with vaibe message inbox.\n",
					ref.ID, ref.Sender, record.Type.Package, record.Type.Name, record.Type.Version)
				if err != nil {
					return errors.Join(syncErr, err)
				}
			}
		}
		lastWaiting = waiting
		return syncErr
	}
	if !watch {
		return sync()
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := sync(); err != nil && ctx.Err() == nil {
			fmt.Fprintln(cmd.ErrWriter, err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func RelayServe(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay serve [options]")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	if err := privateDirectory(paths.State); err != nil {
		return err
	}
	return runDaemon(ctx, filepath.Join(paths.State, "process.yaml"), func(ctx context.Context, ready func() error) error {
		return relayServe(ctx, cmd, ready)
	})
}

func relayServe(ctx context.Context, cmd *cli.Command, ready func() error) error {
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	if cmd.String("config") == "" {
		return serveManagedRelay(ctx, cmd, paths, ready)
	}
	if cmd.IsSet("endpoint") {
		return errors.New("--endpoint is only supported for managed relays")
	}
	if _, err := loadRelay(paths); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return errors.New("use a separate state directory for a manual CA-based relay")
	}
	file, err := os.Open(cmd.String("config"))
	if err != nil {
		return err
	}
	defer file.Close()
	var relay struct{ Members map[string]string }
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&relay); err != nil {
		return err
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("expected exactly one relay configuration document")
	}
	if len(relay.Members) == 0 {
		return errors.New("relay configuration requires at least one member")
	}
	for id, key := range relay.Members {
		if !driver.ValidID(id) {
			return fmt.Errorf("invalid relay member ID %q", id)
		}
		if err := driver.ValidateSigningKey(key); err != nil {
			return fmt.Errorf("relay member %s: %w", id, err)
		}
	}
	config, err := tlsFiles(cmd).Config()
	if err != nil {
		return err
	}
	address := cmd.String("listen")
	if address == "" {
		address = defaultRelayListen
	}
	return runRelay(ctx, cmd.ErrWriter, paths.State, func(store *repository.RelayStore) error {
		return driver.ServeWithReady(ctx, address, config, driver.RelayHandler(store, relay.Members), ready)
	})
}

func runRelay(ctx context.Context, output io.Writer, path string, serve func(*repository.RelayStore) error) error {
	if err := privateDirectory(path); err != nil {
		return err
	}
	store, err := repository.OpenRelayStore(path)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Expire(ctx); err != nil {
		return err
	}
	cleanup, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-cleanup.Done():
				return
			case <-ticker.C:
				if err := store.Expire(cleanup); err != nil && cleanup.Err() == nil {
					fmt.Fprintln(output, err)
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	return serve(store)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
