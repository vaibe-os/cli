package network

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
)

func TestInvitationIsBoundToOnePeer(t *testing.T) {
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "vaibe.yaml"), []byte("schema: {kind: Instance, version: 1.0}\nname: inviter\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(root, ".vaibe", "packages"), 0o755))
	repo := repository.Instances{}
	a, b, c := pairProfileForTest(t, "inviter"), pairProfileForTest(t, "first peer"), pairProfileForTest(t, "second peer")
	must(t, repo.EnableNetwork(root, a.ID))
	instance := runtime{root: root}
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	path, err := invitePath(root, token)
	must(t, err)
	must(t, os.MkdirAll(filepath.Dir(path), 0o700))
	state := invitationState{Expires: time.Now().Add(time.Minute), Inviter: a}
	legacy := strings.TrimSuffix(path, ".yaml") + ".json"
	data, err := json.Marshal(state)
	must(t, err)
	must(t, os.WriteFile(legacy, data, 0o600))
	pair := pairingRequest{Expected: a, Peer: b, Token: token}
	tampered := pair
	tampered.Expected.Signing = c.Signing
	if err := instance.claimInvitation(tampered); !errors.Is(err, errInvitationUnavailable) {
		t.Fatalf("tampered profile error = %v", err)
	}
	must(t, instance.claimInvitation(pair))
	must(t, instance.claimInvitation(pair))
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy invitation was retained: %v", err)
	}
	pair.Peer = c
	if err := instance.claimInvitation(pair); !errors.Is(err, errInvitationUnavailable) {
		t.Fatalf("reuse by a different peer error = %v", err)
	}
	config, err := repo.Network(root)
	must(t, err)
	if len(config.Peers) != 1 || config.Peers[b.ID].Fingerprint != b.Fingerprint {
		t.Fatalf("unexpected peers: %+v", config.Peers)
	}
}

func TestDecodeInviteRejectsExpiration(t *testing.T) {
	peer := pairProfileForTest(t, "inviter")
	state := invitation{Peer: peer, Token: base64.RawURLEncoding.EncodeToString(randBytes()), Expires: time.Now().Add(-time.Minute)}
	data, err := json.Marshal(state)
	must(t, err)
	link := url.URL{Scheme: "vaibe", Host: "join", RawQuery: url.Values{"invite": {base64.RawURLEncoding.EncodeToString(data)}}.Encode()}
	if _, err := decodeInvite(link.String()); err == nil {
		t.Fatal("accepted expired invitation")
	}
	state.Expires = time.Now().Add(time.Minute)
	data, err = json.Marshal(state)
	must(t, err)
	link.RawQuery = url.Values{"invite": {base64.RawURLEncoding.EncodeToString(data)}}.Encode()
	result, err := decodeInvite(link.String())
	must(t, err)
	if result.Peer != peer {
		t.Fatalf("decoded profile = %+v", result.Peer)
	}
}

func pairProfileForTest(t *testing.T, name string) peerProfile {
	t.Helper()
	identity, err := driver.NewIdentity()
	must(t, err)
	signing, encryption, err := identity.PublicKeys()
	must(t, err)
	root := t.TempDir()
	must(t, driver.CreateLocalTLS(root, identity.ID))
	must(t, driver.CreateLocalTLS(root, identity.ID))
	config, err := (driver.TLSFiles{Certificate: filepath.Join(root, "tls.crt"), Key: filepath.Join(root, "tls.key"), CA: filepath.Join(root, "ca.crt")}).Config()
	must(t, err)
	must(t, driver.ValidateIdentity(config, identity.ID))
	return peerProfile{ID: identity.ID, Name: name, Signing: signing, Encryption: encryption, Endpoint: "https://127.0.0.1:8433", Fingerprint: driver.Fingerprint(config.Certificates[0].Leaf)}
}
