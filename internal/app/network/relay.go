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

type coordinator struct {
	ID       string `json:"id"`
	Listen   string `json:"listen"`
	Endpoint string `json:"endpoint"`
}

type coordinatorLink struct {
	ID          string    `json:"id"`
	Endpoint    string    `json:"endpoint"`
	Fingerprint string    `json:"tls_fingerprint"`
	Token       string    `json:"token"`
	Expires     time.Time `json:"expires_at"`
}

func RelayInit(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network relay init [options]")
	}
	listen := cmd.String("listen")
	if err := validateListen(listen); err != nil {
		return err
	}
	endpoint := cmd.String("endpoint")
	if endpoint == "" {
		host, _, _ := net.SplitHostPort(listen)
		if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
			return errors.New("set --endpoint to the HTTPS address reachable by instances")
		}
		endpoint = "https://" + listen
	}
	endpoint, err := driver.Endpoint(endpoint)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(cmd.String("state-dir"))
	if err != nil {
		return err
	}
	if err := privateDirectory(dir); err != nil {
		return err
	}
	if err := ignoreRelayState(dir); err != nil {
		return err
	}
	stored, err := loadCoordinator(dir)
	if errors.Is(err, os.ErrNotExist) {
		stored = coordinator{ID: uuid.NewString(), Listen: listen, Endpoint: endpoint}
		path := filepath.Join(dir, "coordinator.json")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if err := errors.Join(json.NewEncoder(file).Encode(stored), file.Close()); err != nil {
			_ = os.Remove(path)
			return err
		}
	} else if err != nil {
		return err
	} else if stored.Listen != listen || stored.Endpoint != endpoint {
		return errors.New("coordinator already initialized with a different address")
	}
	if err := driver.CreateLocalTLS(dir, stored.ID); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Coordinator initialized at %s\n", stored.Endpoint)
	return err
}

func ignoreRelayState(dir string) error {
	file, err := os.OpenFile(filepath.Join(dir, ".gitignore"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString("*\n!.gitignore\n")
	return errors.Join(err, file.Close())
}

func loadCoordinator(dir string) (coordinator, error) {
	var state coordinator
	data, err := os.ReadFile(filepath.Join(dir, "coordinator.json"))
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	endpoint, err := driver.Endpoint(state.Endpoint)
	if !driver.ValidID(state.ID) || validateListen(state.Listen) != nil || err != nil || endpoint != state.Endpoint {
		return state, errors.New("invalid coordinator configuration")
	}
	return state, nil
}

func coordinatorTLS(dir, id string, cmd *cli.Command) (*tls.Config, error) {
	return loadTLS(dir, id, tlsFiles(cmd))
}

func RelayInvite(ctx context.Context, cmd *cli.Command) error {
	isolation := cmd.Args().First()
	if cmd.NArg() > 1 || (cmd.NArg() == 1 && !validIsolation.MatchString(isolation)) {
		return errors.New("usage: vaibe network relay invite [<isolation>]")
	}
	dir, err := filepath.Abs(cmd.String("state-dir"))
	if err != nil {
		return err
	}
	state, err := loadCoordinator(dir)
	if err != nil {
		return fmt.Errorf("initialize the coordinator first: %w", err)
	}
	config, err := coordinatorTLS(dir, state.ID, cmd)
	if err != nil {
		return err
	}
	store, err := repository.OpenRelayStore(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	link := coordinatorLink{ID: state.ID, Endpoint: state.Endpoint, Fingerprint: driver.Fingerprint(config.Certificates[0].Leaf),
		Token: token, Expires: time.Now().Add(invitationTTL).UTC().Truncate(time.Second)}
	if err := store.Invite(ctx, isolation, usecase.Digest(token), link.Expires); err != nil {
		return err
	}
	return printLink(cmd.Writer, "relay", "invite", link)
}

var validIsolation = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func RelayIsolationCreate(ctx context.Context, cmd *cli.Command) error {
	name := cmd.Args().First()
	if cmd.NArg() != 1 || !validIsolation.MatchString(name) {
		return errors.New("usage: vaibe network relay isolation create <name>; use up to 63 lowercase letters, digits or hyphens")
	}
	store, err := openIsolationStore(cmd)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.CreateIsolation(ctx, name); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Isolation %s is ready.\n", name)
	return err
}

func RelayIsolationList(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network relay isolation list")
	}
	store, err := openIsolationStore(cmd)
	if err != nil {
		return err
	}
	defer store.Close()
	isolations, err := store.Isolations(ctx)
	if err != nil {
		return err
	}
	return writeJSON(cmd.Writer, isolations)
}

func openIsolationStore(cmd *cli.Command) (*repository.RelayStore, error) {
	dir, err := filepath.Abs(cmd.String("state-dir"))
	if err != nil {
		return nil, err
	}
	if _, err := loadCoordinator(dir); err != nil {
		return nil, fmt.Errorf("initialize the coordinator first: %w", err)
	}
	return repository.OpenRelayStore(dir)
}

func RelayJoin(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe network relay join <invitation>")
	}
	var invite coordinatorLink
	if err := readLink(cmd.Args().First(), "relay", "invite", &invite); err != nil {
		return err
	}
	origin, err := driver.Endpoint(invite.Endpoint)
	if err != nil || origin != invite.Endpoint || !driver.ValidID(invite.ID) || !driver.ValidFingerprint(invite.Fingerprint) ||
		!validToken(invite.Token) || !invite.Expires.After(time.Now()) {
		return errors.New("invalid or expired coordinator invitation")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if invite.ID == instance.service.ID {
		return errors.New("cannot join this instance as a coordinator")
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
	if stored.RelayURL != "" && (stored.RelayURL != origin ||
		(stored.RelayFingerprint != "" && (stored.RelayFingerprint != invite.Fingerprint || stored.RelayID != invite.ID))) {
		return errors.New("instance is already configured for a different coordinator")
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
	_, err = fmt.Fprintf(cmd.Writer, "Joined coordinator at %s\n", origin)
	return err
}

type enrollment struct {
	Token      string `json:"token"`
	SigningKey string `json:"signing_key"`
}

func serveManagedRelay(ctx context.Context, cmd *cli.Command, dir string, ready func() error) error {
	state, err := loadCoordinator(dir)
	if err != nil {
		return fmt.Errorf("initialize the coordinator first: %w", err)
	}
	config, err := coordinatorTLS(dir, state.ID, cmd)
	if err != nil {
		return err
	}
	address := cmd.String("listen")
	if address == "" {
		address = state.Listen
	}
	return runRelay(ctx, cmd.ErrWriter, dir, func(store *repository.RelayStore) error {
		relay := managedRelay(store, state.ID)
		fmt.Fprintf(cmd.Writer, "Coordinator listening on %s\n", address)
		return driver.ServePeers(ctx, address, config, relay, ready)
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
			http.Error(w, "coordinator storage unavailable; retry shortly", http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	memberIdentity := func(r *http.Request) string {
		id, _ := driver.RequestCertificate(r)
		member, known, err := store.Member(r.Context(), id)
		if err != nil || !known || !driver.TrustedCertificate(r, nil, member.Fingerprint) {
			return ""
		}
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
				http.Error(w, "coordinator storage unavailable; retry shortly", http.StatusServiceUnavailable)
			}
			return
		}
		peers, err := store.Peers(r.Context(), id)
		if err != nil {
			http.Error(w, "coordinator storage unavailable; retry shortly", http.StatusServiceUnavailable)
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
		return entity.RelayPeer{}, errors.New("invalid local coordinator peer profile")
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
		return fmt.Errorf("refresh coordinator peers: %w", err)
	}
	seen := make(map[string]bool, len(peers))
	for _, peer := range peers {
		if !validRelayProfile(peer) || peer.ID == profile.ID || seen[peer.ID] {
			return errors.New("coordinator returned an invalid peer directory")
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
