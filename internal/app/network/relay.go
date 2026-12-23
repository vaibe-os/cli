package network

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

const defaultRelayListen = "127.0.0.1:8434"

type relayConfig struct {
	ID       string `json:"id" yaml:"id"`
	Listen   string `json:"listen" yaml:"listen"`
	Endpoint string `json:"endpoint" yaml:"endpoint"`
}

type relayLink struct {
	ID          string    `json:"id"`
	Endpoint    string    `json:"endpoint"`
	Fingerprint string    `json:"tls_fingerprint"`
	Token       string    `json:"token"`
	Expires     time.Time `json:"expires_at"`
}

func RelayInit(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay init [options]")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	kind, err := repository.RelayManifestKind(paths.Root)
	if err == nil && kind != "Relay" {
		return errors.New("vaibe.yaml already belongs to another workspace; initialize the relay in its own directory")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := privateDirectory(paths.State); err != nil {
		return err
	}
	unlock, err := lockProcess(filepath.Join(paths.State, ".config.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	stored, err := loadRelay(paths)
	switch {
	case errors.Is(err, os.ErrNotExist):
		stored, err = newRelayConfig(cmd.String("listen"), cmd.String("endpoint"))
	case err == nil:
		if cmd.IsSet("listen") && stored.Listen != cmd.String("listen") ||
			cmd.IsSet("endpoint") && stored.Endpoint != cmd.String("endpoint") {
			return errors.New("relay already initialized with a different address")
		}
	}
	if err != nil {
		return err
	}
	if core := cmd.String("core"); core != "" {
		if err := repository.ValidateRelayCore(core, stored); err != nil {
			return err
		}
	}
	if err := paths.IgnoreState(); err != nil {
		return err
	}
	if kind != "Relay" {
		if err := paths.WriteManifest(stored); err != nil {
			return err
		}
	}
	if err := ensureRelayIdentity(ctx, paths.State, stored.ID); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Relay initialized at %s\n", stored.Endpoint)
	return err
}

// ensureRelayIdentity is called with the state directory's configuration lock held.
func ensureRelayIdentity(ctx context.Context, dir, id string) error {
	if !localTLSExists(dir) {
		hasMembers, err := repository.RelayHasMembers(ctx, dir)
		if err != nil {
			return err
		}
		if hasMembers {
			return errors.New("relay TLS credentials are missing or incomplete; restore them with the relay database")
		}
		if err := driver.CreateLocalTLS(dir, id); err != nil {
			return err
		}
	}
	_, err := loadTLS(dir, id, driver.TLSFiles{})
	return err
}

func newRelayConfig(listen, endpoint string) (relayConfig, error) {
	if err := validateListen(listen); err != nil {
		return relayConfig{}, err
	}
	if endpoint == "" {
		host, _, _ := net.SplitHostPort(listen)
		if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
			return relayConfig{}, errors.New("set --endpoint to the HTTPS address reachable by instances")
		}
		endpoint = "https://" + listen
	}
	endpoint, err := driver.Endpoint(endpoint)
	if err != nil {
		return relayConfig{}, err
	}
	return relayConfig{ID: uuid.NewString(), Listen: listen, Endpoint: endpoint}, nil
}

func loadRelay(paths repository.RelayPaths) (relayConfig, error) {
	kind, err := repository.RelayManifestKind(paths.Root)
	state, err := readRelayConfig(paths, kind, err)
	if err != nil {
		return state, err
	}
	endpoint, err := driver.Endpoint(state.Endpoint)
	if !driver.ValidID(state.ID) || validateListen(state.Listen) != nil || err != nil || endpoint != state.Endpoint {
		return state, errors.New("invalid relay configuration")
	}
	return state, nil
}

func readRelayConfig(paths repository.RelayPaths, kind string, err error) (relayConfig, error) {
	var state relayConfig
	switch {
	case err == nil && kind == "Relay":
		err = repository.ReadNetworkState(filepath.Join(paths.Root, "vaibe.yaml"), "Relay", &state)
	case err == nil || errors.Is(err, os.ErrNotExist):
		err = repository.InspectNetworkState(filepath.Join(paths.State, "relay.yaml"), "Relay", filepath.Join(paths.State, "coordinator.json"), &state)
	}
	return state, err
}

func configureManagedRelay(paths repository.RelayPaths, cmd *cli.Command) (relayConfig, error) {
	if !cmd.IsSet("listen") && !cmd.IsSet("endpoint") {
		state, err := loadRelay(paths)
		if err != nil {
			return state, fmt.Errorf("initialize the relay or set --listen or --endpoint: %w", err)
		}
		return state, nil
	}
	unlock, err := lockProcess(filepath.Join(paths.State, ".config.lock"))
	if err != nil {
		return relayConfig{}, err
	}
	defer unlock()

	kind, manifestErr := repository.RelayManifestKind(paths.Root)
	if manifestErr == nil && kind != "Relay" {
		return relayConfig{}, errors.New("vaibe.yaml already belongs to another workspace; run the relay in its own directory")
	}
	stored, err := readRelayConfig(paths, kind, manifestErr)
	if errors.Is(err, os.ErrNotExist) && errors.Is(manifestErr, os.ErrNotExist) {
		if localTLSExists(paths.State) || repository.HasRelayState(paths.State) {
			return relayConfig{}, errors.New("restore vaibe.yaml with the original relay ID before using the existing relay state")
		}
		listen := defaultRelayListen
		if cmd.IsSet("listen") {
			listen = cmd.String("listen")
		}
		endpoint := cmd.String("endpoint")
		if cmd.IsSet("endpoint") && endpoint == "" {
			return relayConfig{}, errors.New("--endpoint must not be empty")
		}
		stored, err = newRelayConfig(listen, endpoint)
	}
	if err != nil {
		return stored, err
	}
	state := stored
	if cmd.IsSet("listen") {
		state.Listen = cmd.String("listen")
	}
	if cmd.IsSet("endpoint") {
		state.Endpoint, err = driver.Endpoint(cmd.String("endpoint"))
		if err != nil {
			return state, err
		}
	}
	endpoint, err := driver.Endpoint(state.Endpoint)
	if !driver.ValidID(state.ID) || validateListen(state.Listen) != nil || err != nil || endpoint != state.Endpoint {
		return state, errors.New("invalid relay configuration")
	}
	if errors.Is(manifestErr, os.ErrNotExist) {
		if err := paths.IgnoreState(); err != nil {
			return state, err
		}
		return state, paths.WriteManifest(state)
	}
	if stored != state {
		return state, repository.WriteNetworkState(filepath.Join(paths.Root, "vaibe.yaml"), "Relay", state)
	}
	return state, nil
}

func relayTLS(ctx context.Context, paths repository.RelayPaths, id string, cmd *cli.Command) (*tls.Config, error) {
	files := tlsFiles(cmd)
	if files.Certificate == "" && files.Key == "" && !localTLSExists(paths.State) {
		if err := privateDirectory(paths.State); err != nil {
			return nil, err
		}
		unlock, err := lockProcess(filepath.Join(paths.State, ".config.lock"))
		if err != nil {
			return nil, err
		}
		defer unlock()
		if err := ensureRelayIdentity(ctx, paths.State, id); err != nil {
			return nil, err
		}
	}
	return loadTLS(paths.State, id, files)
}

func RelayInvite(ctx context.Context, cmd *cli.Command) error {
	office := cmd.String("office")
	if cmd.NArg() != 0 || (cmd.IsSet("office") && !validOffice.MatchString(office)) {
		return errors.New("usage: vaibe relay invite [--office <name>]")
	}
	paths, err := relayPaths(cmd)
	if err != nil {
		return err
	}
	state, err := loadRelay(paths)
	if err != nil {
		return fmt.Errorf("initialize the relay first: %w", err)
	}
	config, err := relayTLS(ctx, paths, state.ID, cmd)
	if err != nil {
		return err
	}
	store, err := repository.OpenRelayStore(paths.State)
	if err != nil {
		return err
	}
	defer store.Close()
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	link := relayLink{ID: state.ID, Endpoint: state.Endpoint, Fingerprint: driver.Fingerprint(config.Certificates[0].Leaf),
		Token: token, Expires: time.Now().Add(invitationTTL).UTC().Truncate(time.Second)}
	if err := store.Invite(ctx, office, usecase.Digest(token), link.Expires); err != nil {
		return err
	}
	return printLink(cmd.Writer, "relay", "invite", link)
}

var validOffice = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func RelayOfficeAdd(ctx context.Context, cmd *cli.Command) error {
	name := cmd.Args().First()
	if cmd.NArg() != 1 || !validOffice.MatchString(name) {
		return errors.New("usage: vaibe relay office add <name>; use up to 63 lowercase letters, digits or hyphens")
	}
	store, err := openOfficeStore(cmd)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.AddOffice(ctx, name); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Office %s is ready.\n", name)
	return err
}

func RelayOfficeRemove(ctx context.Context, cmd *cli.Command) error {
	name := cmd.Args().First()
	if cmd.NArg() != 1 || !validOffice.MatchString(name) {
		return errors.New("usage: vaibe relay office remove <name>")
	}
	store, err := openOfficeStore(cmd)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.RemoveOffice(ctx, name); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Office %s removed.\n", name)
	return err
}

func RelayOfficeList(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe relay office list")
	}
	store, err := openOfficeStore(cmd)
	if err != nil {
		return err
	}
	defer store.Close()
	offices, err := store.Offices(ctx)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, offices)
}

func openOfficeStore(cmd *cli.Command) (*repository.RelayStore, error) {
	paths, err := relayPaths(cmd)
	if err != nil {
		return nil, err
	}
	if _, err := loadRelay(paths); err != nil {
		return nil, fmt.Errorf("initialize the relay first: %w", err)
	}
	if err := privateDirectory(paths.State); err != nil {
		return nil, err
	}
	return repository.OpenRelayStore(paths.State)
}

func RelayJoin(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe network join <invitation>")
	}
	invite, err := decodeRelayInvite(cmd.Args().First())
	if err != nil {
		return err
	}
	origin := invite.Endpoint
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if invite.ID == instance.service.ID {
		return errors.New("cannot join this instance as a relay")
	}
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return err
	}
	profile, err := instance.relayProfile()
	if err != nil {
		return err
	}

	repo := repository.Instances{}
	unlock, err := repo.Lock(instance.root)
	if err != nil {
		return err
	}
	defer unlock()
	stored, err := repo.Network(instance.root)
	if err != nil {
		return err
	}
	if (stored.RelayID != "" && stored.RelayID != invite.ID) || stored.RelayURL != "" && (stored.RelayURL != origin ||
		(stored.RelayFingerprint != "" && (stored.RelayFingerprint != invite.Fingerprint || stored.RelayID != invite.ID))) {
		return errors.New("instance is already configured for a different relay")
	}
	if err := driver.EnrollmentClient(ctx, config, origin, invite.ID, invite.Fingerprint, "/v1/enroll",
		enrollment{Token: invite.Token, SigningKey: profile.SigningKey}); err != nil {
		return err
	}
	if err := instance.refreshRelayPeers(ctx, config, origin, invite.ID, invite.Fingerprint, profile); err != nil {
		return err
	}
	if err := repo.SetNetworkRelay(instance.root, origin, invite.ID, invite.Fingerprint); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Joined relay at %s\n", origin)
	return err
}

type enrollment struct {
	Token      string `json:"token"`
	SigningKey string `json:"signing_key"`
}

func serveManagedRelay(ctx context.Context, cmd *cli.Command, paths repository.RelayPaths, ready func() error) error {
	state, err := configureManagedRelay(paths, cmd)
	if err != nil {
		return err
	}
	config, err := relayTLS(ctx, paths, state.ID, cmd)
	if err != nil {
		return err
	}
	return runRelay(ctx, cmd.ErrWriter, paths.State, func(store *repository.RelayStore) error {
		relay := managedRelay(store, state.ID)
		fmt.Fprintf(cmd.Writer, "Relay listening on %s\n", state.Listen)
		return driver.ServePeers(ctx, state.Listen, config, relay, ready)
	})
}

func managedRelay(store *repository.RelayStore, relayID string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/enroll", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, invitationLimit))
		decoder.DisallowUnknownFields()
		var request enrollment
		var extra any
		if err := decoder.Decode(&request); err != nil || !errors.Is(decoder.Decode(&extra), io.EOF) ||
			!validToken(request.Token) || driver.ValidateSigningKey(request.SigningKey) != nil {
			http.Error(w, "invalid enrollment request", http.StatusBadRequest)
			return
		}
		id, cert := driver.RequestCertificate(r)
		if id == "" || id == relayID {
			http.Error(w, "invalid instance TLS identity", http.StatusForbidden)
			return
		}
		fingerprint := driver.Fingerprint(cert)
		if !driver.TrustedCertificate(r, nil, fingerprint) {
			http.Error(w, "invalid member TLS certificate", http.StatusForbidden)
			return
		}
		err := store.Join(r.Context(), usecase.Digest(request.Token), repository.RelayMember{ID: id, SigningKey: request.SigningKey, Fingerprint: fingerprint})
		switch {
		case errors.Is(err, repository.ErrRelayInvitationUnavailable):
			http.Error(w, err.Error(), http.StatusForbidden)
		case err != nil:
			http.Error(w, "relay storage unavailable; retry shortly", http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	lookupMember := func(r *http.Request) (string, error) {
		id, _ := driver.RequestCertificate(r)
		member, known, err := store.Member(r.Context(), id)
		if err != nil || !known || !driver.TrustedCertificate(r, nil, member.Fingerprint) {
			return "", err
		}
		return id, nil
	}
	driver.RegisterTeamRelay(mux, lookupMember)
	memberIdentity := func(r *http.Request) string {
		id, _ := lookupMember(r)
		return id
	}
	mux.HandleFunc("POST /v1/peers", func(w http.ResponseWriter, r *http.Request) {
		id := memberIdentity(r)
		if id == "" {
			http.Error(w, "unknown TLS identity", http.StatusForbidden)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, entity.MessageLimit))
		decoder.DisallowUnknownFields()
		var profile entity.RelayPeer
		var extra any
		if err := decoder.Decode(&profile); err != nil || !errors.Is(decoder.Decode(&extra), io.EOF) ||
			profile.ID != id || !validRelayProfile(profile) {
			http.Error(w, "invalid peer profile", http.StatusBadRequest)
			return
		}
		if err := store.PublishPeer(r.Context(), profile); err != nil {
			if errors.Is(err, entity.ErrInvalidMessage) {
				http.Error(w, "invalid peer identity", http.StatusForbidden)
			} else {
				http.Error(w, "relay storage unavailable; retry shortly", http.StatusServiceUnavailable)
			}
			return
		}
		peers, err := store.Peers(r.Context(), id)
		if err != nil {
			http.Error(w, "relay storage unavailable; retry shortly", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(peers)
	})
	mux.Handle("/", driver.RelayRequests(repository.IsolatedRelayMailbox{Store: store}, func(ctx context.Context, id string) (string, bool) {
		member, known, err := store.Member(ctx, id)
		return member.SigningKey, known && err == nil
	}, memberIdentity))
	return mux
}

func validRelayProfile(profile entity.RelayPeer) bool {
	if !driver.ValidID(profile.ID) || strings.TrimSpace(profile.Name) == "" || len(profile.Name) > 256 ||
		len(profile.Summary) > 2000 || driver.ValidateKeys(profile.SigningKey, profile.EncryptionKey) != nil || len(profile.Members) > entity.TeamDirectoryLimit {
		return false
	}
	seen := make(map[string]bool, len(profile.Members))
	for _, member := range profile.Members {
		if !driver.ValidID(member.ID) || strings.TrimSpace(member.Name) == "" || len(member.Name) > 256 || seen[member.ID] {
			return false
		}
		seen[member.ID] = true
	}
	return true
}

func (instance *runtime) relayProfile() (entity.RelayPeer, error) {
	name, summary, err := (repository.Instances{}).NetworkProfile(instance.root)
	if err != nil {
		return entity.RelayPeer{}, err
	}
	signing, encryption, err := instance.identity.PublicKeys()
	if err != nil {
		return entity.RelayPeer{}, err
	}
	profile := entity.RelayPeer{ID: instance.service.ID, Name: name, Summary: summary, SigningKey: signing, EncryptionKey: encryption}
	profile.Members, err = instance.store.TeamMembers(context.Background(), true)
	if err != nil {
		return entity.RelayPeer{}, err
	}
	if !validRelayProfile(profile) {
		return entity.RelayPeer{}, errors.New("invalid local relay peer profile")
	}
	return profile, nil
}

func (instance *runtime) refreshRelayPeers(ctx context.Context, config *tls.Config, origin, id, fingerprint string, profile entity.RelayPeer) error {
	transport := driver.NewRelayTransport(config, nil, origin, id, fingerprint)
	defer transport.Close()
	peers, err := transport.RelayPeers(ctx, profile)
	if err != nil {
		if errors.Is(err, entity.ErrInvalidMessage) {
			err = errors.Join(err, instance.store.ReplaceRelayPeers(ctx, id, nil))
		}
		return fmt.Errorf("refresh relay peers: %w", err)
	}
	seen := make(map[string]bool, len(peers))
	for _, peer := range peers {
		if !validRelayProfile(peer) || peer.ID == profile.ID || seen[peer.ID] {
			return errors.New("relay returned an invalid peer directory")
		}
		seen[peer.ID] = true
	}
	return instance.store.ReplaceRelayPeers(ctx, id, peers)
}

func printLink(out io.Writer, host, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	link := url.URL{Scheme: "vaibe", Host: host, RawQuery: url.Values{key: {base64.RawURLEncoding.EncodeToString(data)}}.Encode()}
	_, err = fmt.Fprintln(out, link.String())
	return err
}

func decodeRelayInvite(link string) (relayLink, error) {
	var invite relayLink
	if err := readLink(link, "relay", "invite", &invite); err != nil {
		return invite, err
	}
	origin, err := driver.Endpoint(invite.Endpoint)
	if err != nil || origin != invite.Endpoint || !driver.ValidID(invite.ID) || !driver.ValidFingerprint(invite.Fingerprint) ||
		!validToken(invite.Token) || !invite.Expires.After(time.Now()) {
		return invite, errors.New("invalid or expired relay invitation")
	}
	return invite, nil
}

func readLink(link, host, key string, payload any) error {
	if len(link) > invitationLimit {
		return errors.New("invalid network link")
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "vaibe" || parsed.Host != host || parsed.Path != "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("invalid network link")
	}
	data, err := base64.RawURLEncoding.DecodeString(parsed.Query().Get(key))
	if err != nil || json.Unmarshal(data, payload) != nil {
		return errors.New("invalid network link data")
	}
	return nil
}
