package network

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
)

const invitationTTL = 15 * time.Minute
const invitationLimit = 8192

type peerProfile struct {
	ID          string `json:"id" yaml:"id"`
	Name        string `json:"name" yaml:"name"`
	Summary     string `json:"summary,omitempty" yaml:"summary,omitempty"`
	Signing     string `json:"signing_key" yaml:"signing_key"`
	Encryption  string `json:"encryption_key" yaml:"encryption_key"`
	Endpoint    string `json:"endpoint" yaml:"endpoint"`
	Fingerprint string `json:"tls_fingerprint" yaml:"tls_fingerprint"`
}

type invitation struct {
	Peer    peerProfile `json:"peer"`
	Token   string      `json:"token"`
	Expires time.Time   `json:"expires_at"`
}

type pairingRequest struct {
	Token    string      `json:"token"`
	Peer     peerProfile `json:"peer"`
	Expected peerProfile `json:"expected"`
}

type invitationState struct {
	Expires time.Time    `json:"expires_at" yaml:"expires_at"`
	Claim   *peerProfile `json:"claim,omitempty" yaml:"claim,omitempty"`
	Inviter peerProfile  `json:"inviter" yaml:"inviter"`
}

func validateListen(address string) error {
	_, port, err := net.SplitHostPort(address)
	value, conversion := strconv.Atoi(port)
	if err != nil || conversion != nil || value < 1 || value > 65535 {
		return errors.New("listen address must contain a host and numeric port between 1 and 65535")
	}
	return nil
}

func (instance *runtime) profile(cmd *cli.Command) (peerProfile, error) {
	var profile peerProfile
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return profile, err
	}
	address := cmd.String("endpoint")
	if address == "" {
		listen := instance.listenAddress("")
		host, _, err := net.SplitHostPort(listen)
		if err != nil || host == "" {
			return profile, errors.New("set --endpoint to the HTTPS address reachable by the other instance")
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			return profile, errors.New("set --endpoint when listening on a wildcard address")
		}
		address = "https://" + listen
	}
	profile.Endpoint, err = driver.Endpoint(address)
	if err != nil {
		return profile, err
	}
	profile.Name, profile.Summary, err = (repository.Instances{}).NetworkProfile(instance.root)
	if err != nil {
		return profile, err
	}
	profile.Signing, profile.Encryption, err = instance.identity.PublicKeys()
	if err != nil {
		return profile, err
	}
	profile.ID = instance.service.ID
	profile.Fingerprint = driver.Fingerprint(config.Certificates[0].Leaf)
	return profile, profile.validate()
}

func (profile peerProfile) validate() error {
	if !driver.ValidID(profile.ID) || !driver.ValidFingerprint(profile.Fingerprint) ||
		strings.TrimSpace(profile.Name) == "" || len(profile.Name) > 256 || len(profile.Summary) > 2000 {
		return errors.New("invalid peer profile")
	}
	address, err := driver.Endpoint(profile.Endpoint)
	if err != nil || address != profile.Endpoint || len(address) > 512 {
		return errors.New("invalid peer endpoint")
	}
	return driver.ValidateKeys(profile.Signing, profile.Encryption)
}

func (profile peerProfile) save(root string) error {
	return (repository.Instances{}).AddNetworkPeer(root, profile.ID, repository.NetworkPeer{
		Name: profile.Name, Summary: profile.Summary, SigningKey: profile.Signing, EncryptionKey: profile.Encryption,
		Endpoint: profile.Endpoint, Fingerprint: profile.Fingerprint,
	})
}

func Invite(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network invite [--endpoint URL]")
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	profile, err := instance.profile(cmd)
	if err != nil {
		return err
	}

	token := base64.RawURLEncoding.EncodeToString(randBytes())
	expires := time.Now().Add(invitationTTL).UTC().Truncate(time.Second)
	filename, err := invitePath(instance.root, token)
	if err != nil {
		return err
	}
	if err := privateDirectory(filepath.Dir(filename)); err != nil {
		return err
	}
	data, err := json.Marshal(invitation{Peer: profile, Token: token, Expires: expires})
	if err != nil {
		return err
	}
	if err := repository.WriteNetworkState(filename, "NetworkInvitation", invitationState{Expires: expires, Inviter: profile}); err != nil {
		return err
	}

	link := url.URL{Scheme: "vaibe", Host: "join", RawQuery: url.Values{"invite": {base64.RawURLEncoding.EncodeToString(data)}}.Encode()}
	_, err = fmt.Fprintln(cmd.Writer, link.String())
	return err
}

func Join(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 {
		return errors.New("usage: vaibe network join [--endpoint URL] <invitation>")
	}
	link, err := url.Parse(cmd.Args().First())
	if err == nil && link.Scheme == "vaibe" {
		switch link.Host {
		case "relay":
			return RelayJoin(ctx, cmd)
		case "team", "team-relay":
			if cmd.IsSet("endpoint") || cmd.IsSet("tls-cert") || cmd.IsSet("tls-key") || cmd.IsSet("tls-ca") {
				return errors.New("team invitations do not accept endpoint or TLS overrides")
			}
			return TeamJoin(ctx, cmd)
		}
	}
	invite, err := decodeInvite(cmd.Args().First())
	if err != nil {
		return err
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	if invite.Peer.ID == instance.service.ID {
		return errors.New("cannot join an invitation from this instance")
	}
	profile, err := instance.profile(cmd)
	if err != nil {
		return err
	}
	config, err := instance.tlsConfig(cmd)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := driver.PairClient(ctx, config, invite.Peer.Endpoint, invite.Peer.ID, invite.Peer.Fingerprint,
		pairingRequest{Token: invite.Token, Peer: profile, Expected: invite.Peer}); err != nil {
		return err
	}
	unlock, err := (repository.Instances{}).Lock(instance.root)
	if err != nil {
		return err
	}
	defer unlock()
	if err := invite.Peer.save(instance.root); err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.Writer, "Paired with %s (%s).\n", invite.Peer.Name, invite.Peer.ID)
	return err
}

func decodeInvite(link string) (invitation, error) {
	var invite invitation
	if len(link) > invitationLimit {
		return invite, errors.New("invalid invitation link")
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "vaibe" || parsed.Host != "join" || parsed.Path != "" || parsed.User != nil || parsed.Fragment != "" {
		return invite, errors.New("invalid invitation link")
	}
	data, err := base64.RawURLEncoding.DecodeString(parsed.Query().Get("invite"))
	if err != nil || json.Unmarshal(data, &invite) != nil || !validToken(invite.Token) {
		return invite, errors.New("invalid invitation data")
	}
	if !time.Now().Before(invite.Expires) {
		return invite, errors.New("invitation expired; request a new link")
	}
	return invite, invite.Peer.validate()
}

func (instance *runtime) pairHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader := http.MaxBytesReader(w, r.Body, invitationLimit)
		decoder := json.NewDecoder(reader)
		decoder.DisallowUnknownFields()
		var request pairingRequest
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, "invalid pairing request", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			http.Error(w, "expected one pairing request", http.StatusBadRequest)
			return
		}
		id, cert := driver.RequestCertificate(r)
		profile := request.Peer
		if id == "" || id != profile.ID || id == instance.service.ID || !validToken(request.Token) ||
			profile.validate() != nil || driver.Fingerprint(cert) != profile.Fingerprint ||
			!driver.TrustedCertificate(r, nil, profile.Fingerprint) {
			http.Error(w, "invalid peer identity", http.StatusForbidden)
			return
		}
		if err := instance.claimInvitation(request); err != nil {
			if errors.Is(err, errInvitationUnavailable) {
				http.Error(w, err.Error(), http.StatusForbidden)
			} else {
				http.Error(w, "instance could not save the pairing; retry shortly", http.StatusServiceUnavailable)
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

var errInvitationUnavailable = errors.New("invitation is invalid, expired or already used by another peer")

func (instance *runtime) claimInvitation(request pairingRequest) error {
	path, err := invitePath(instance.root, request.Token)
	if err != nil {
		return errInvitationUnavailable
	}
	unlock, err := (repository.Instances{}).Lock(instance.root)
	if err != nil {
		return err
	}
	defer unlock()
	var state invitationState
	err = repository.ReadLegacyNetworkState(path, "NetworkInvitation", strings.TrimSuffix(path, ".yaml")+".json", &state)
	if errors.Is(err, os.ErrNotExist) {
		return errInvitationUnavailable
	}
	if err != nil {
		return err
	}
	if !time.Now().Before(state.Expires) || state.Inviter != request.Expected ||
		(state.Claim != nil && *state.Claim != request.Peer) {
		return errInvitationUnavailable
	}
	if state.Claim == nil {
		state.Claim = &request.Peer
		if err := repository.WriteNetworkState(path, "NetworkInvitation", state); err != nil {
			return err
		}
	}
	return request.Peer.save(instance.root)
}

func invitePath(root, token string) (string, error) {
	if !validToken(token) {
		return "", errInvitationUnavailable
	}
	digest := sha256.Sum256([]byte(token))
	return filepath.Join(root, repository.NetworkDirectory, "invites", hex.EncodeToString(digest[:])+".yaml"), nil
}

func validToken(token string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(raw) == 32 && base64.RawURLEncoding.EncodeToString(raw) == token
}

func randBytes() []byte {
	data := make([]byte, 32)
	rand.Read(data)
	return data
}

func Peers(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("usage: vaibe network peers")
	}
	if handled, err := runTeamRequest(ctx, cmd.Writer, teamRequest{Action: "peers"}); handled || err != nil {
		return err
	}
	instance, err := openRuntime()
	if err != nil {
		return err
	}
	defer instance.store.Close()
	return writeJSON(cmd.Writer, instance.peerViews())
}

func (instance *runtime) peerViews() map[string]peerView {
	result := make(map[string]peerView, len(instance.peerDirectory))
	for id, peer := range instance.peerDirectory {
		result[id] = peerView{Name: peer.Name, Summary: peer.Summary, Endpoint: peer.Endpoint, ViaRelay: peer.ViaRelay, Members: instance.peerMembers[id]}
	}
	return result
}

type peerView struct {
	Members  []entity.TeamMember `json:"members,omitempty"`
	Name     string              `json:"name,omitempty"`
	Summary  string              `json:"summary,omitempty"`
	Endpoint string              `json:"endpoint,omitempty"`
	ViaRelay bool                `json:"via_relay,omitempty"`
}
