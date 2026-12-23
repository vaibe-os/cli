package network

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
)

// A distinct host and an empty team endpoint keep older clients from
// interpreting the relay as either a peer or a direct team mailbox.
func decodeTeamInvite(raw string) (teamLink, error) {
	var link teamLink
	invalid := errors.New("specify one valid team invitation link")
	if len(raw) > invitationLimit {
		return teamLink{}, invalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "vaibe" || (u.Host != "team" && u.Host != "team-relay") ||
		u.Path != "" || u.User != nil || u.Fragment != "" {
		return teamLink{}, invalid
	}
	encoded := u.Query().Get("invite")
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || u.RawQuery != "invite="+base64.RawURLEncoding.EncodeToString(data) {
		return teamLink{}, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&link) != nil || decoder.Decode(new(any)) != io.EOF ||
		(u.Host == "team-relay") != (link.Relay != nil) || !validToken(link.Token) || !link.valid() {
		return teamLink{}, invalid
	}
	return link, nil
}

func (endpoint teamEndpoint) valid() bool {
	if !driver.ValidID(endpoint.ID) || !driver.ValidFingerprint(endpoint.Fingerprint) {
		return false
	}
	if relay := endpoint.Relay; relay != nil {
		return endpoint.Endpoint == "" && relay.Validate() == nil && relay.ID != endpoint.ID &&
			relay.Fingerprint != endpoint.Fingerprint
	}
	origin, err := driver.Endpoint(endpoint.Endpoint)
	return err == nil && origin == endpoint.Endpoint
}

func (endpoint teamEndpoint) equal(other teamEndpoint) bool {
	if endpoint.Relay != nil && other.Relay != nil {
		if *endpoint.Relay != *other.Relay {
			return false
		}
		endpoint.Relay, other.Relay = nil, nil
	}
	return endpoint == other
}

func (endpoint teamEndpoint) validateClone(network *repository.NetworkConfig) error {
	if !endpoint.valid() {
		return errors.New("invalid team endpoint or TLS fingerprint")
	}
	if network == nil || network.ID != endpoint.ID {
		return errors.New("clone must contain the invited team's network.id")
	}
	if relay := endpoint.Relay; relay != nil {
		if network.Relay == nil || network.Relay.ID != relay.ID {
			return errors.New("clone must contain the invited team's network.relay.id")
		}
		if (network.RelayURL != "" && network.RelayURL != relay.Endpoint) ||
			(network.RelayFingerprint != "" && network.RelayFingerprint != relay.Fingerprint) {
			return errors.New("team invitation does not match local relay settings")
		}
	}
	return nil
}

func (cfg teamServerConfig) validateServer(instance *runtime) error {
	if !cfg.valid() || cfg.ID != instance.service.ID {
		return errors.New("invalid team server configuration for this instance")
	}
	if relay := cfg.Relay; relay != nil {
		if cfg.Listen != "" || relay.ID != instance.relayID || relay.Endpoint != instance.relay ||
			relay.Fingerprint != instance.relayFingerprint {
			return errors.New("team server configuration does not match the registered relay")
		}
		return nil
	}
	return validateListen(cfg.Listen)
}

func teamTLS(dir, id string, fresh bool) (*tls.Config, error) {
	if fresh {
		if err := privateDirectory(dir); err != nil {
			return nil, err
		}
		if err := driver.CreateLocalTLS(dir, id); err != nil {
			return nil, err
		}
	}
	return loadTLS(dir, id, driver.TLSFiles{})
}

type relayTeamServer struct {
	teamServerConfig
	outer, inner *tls.Config
}

func serveRelayTeam(ctx context.Context, cmd *cli.Command, root string, ready func() error) error {
	server, err := prepareRelayTeam(ctx, cmd, root)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, "Connecting the team mailbox to the registered relay.")
	return driver.ServeTeamRelay(ctx, *server.Relay, server.ID, server.outer, server.inner, teamHandler(root), ready)
}

var errTeamNeedsRelay = errors.New("team serve requires a server checkout registered with a managed relay; use vaibe network join with a relay invitation on the server")

// A server must already hold its own registered network identity. In
// particular, never initialize keys in a participant's Git clone.
func prepareRelayTeam(ctx context.Context, cmd *cli.Command, root string) (*relayTeamServer, error) {
	var cfg teamServerConfig
	repo := repository.Instances{}
	unlock, err := repo.Lock(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	network, err := repo.Network(root)
	if err != nil {
		return nil, err
	}
	if network == nil || !driver.ValidID(network.ID) || network.Relay == nil || !driver.ValidID(network.Relay.ID) ||
		network.Relay.ID == network.ID || network.RelayURL == "" || !driver.ValidFingerprint(network.RelayFingerprint) {
		return nil, errTeamNeedsRelay
	}
	client, err := teamClientAt(root)
	if err != nil {
		return nil, err
	}
	if client != nil {
		return nil, errors.New("a team device cannot serve the mailbox")
	}
	instance, err := openRuntimeAt(root)
	if err != nil {
		return nil, err
	}
	defer instance.store.Close()
	outer, err := instance.tlsConfig(cmd)
	if err != nil {
		return nil, err
	}

	path := teamFile(root, "server")
	dir := filepath.Join(root, repository.NetworkDirectory, "team-tls")
	fresh, err := instance.readTeamServer(ctx, &cfg)
	if err != nil {
		return nil, err
	}
	if fresh {
		cfg.ID = instance.service.ID
		cfg.Relay = &driver.TeamRelay{ID: instance.relayID, Endpoint: instance.relay, Fingerprint: instance.relayFingerprint,
			Route: base64.RawURLEncoding.EncodeToString(randBytes())}
		if err := cfg.Relay.Validate(); err != nil {
			return nil, err
		}
	} else if cfg.Relay == nil {
		return nil, errors.New("this mailbox uses direct HTTPS; run vaibe team start")
	}
	inner, err := teamTLS(dir, cfg.ID, fresh)
	if err != nil {
		return nil, err
	}
	fingerprint := driver.Fingerprint(inner.Certificates[0].Leaf)
	if fingerprint == driver.Fingerprint(outer.Certificates[0].Leaf) {
		return nil, errors.New("team and network TLS credentials must be distinct")
	}
	if fresh {
		cfg.Fingerprint = fingerprint
	} else if cfg.Fingerprint != fingerprint {
		return nil, errors.New("team TLS certificate differs from the configured fingerprint")
	}
	if err := cfg.validateServer(instance); err != nil {
		return nil, err
	}
	if fresh {
		if err := repository.WriteNetworkState(path, "TeamServer", cfg); err != nil {
			return nil, err
		}
	}
	// Idempotent, including recovery after a crash between the two writes.
	if err := instance.store.EnableTeam(ctx); err != nil {
		return nil, err
	}
	return &relayTeamServer{teamServerConfig: cfg, outer: outer, inner: inner}, nil
}
