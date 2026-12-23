package network

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

var proposalType = entity.MessageType{Package: "project-management", Name: "task.proposal", Version: 1}
var resultType = entity.MessageType{Package: "project-management", Name: "task.proposal.result", Version: 1}

func TestMessagingTopologies(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		relay bool
	}{
		{"direct", 2, false},
		{"relay", 2, true},
		{"full mesh", 4, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newNetworkFixture(t, tc.count, tc.relay)
			ctx := t.Context()
			for i, sender := range fixture.nodes {
				for j, recipient := range fixture.nodes {
					if i == j {
						continue
					}
					message := proposal("Only the recipient can read this task")
					id, err := sender.service.Send(ctx, recipient.identity.ID, message)
					must(t, err)
					syncNode(t, sender)
					out := lookup(t, sender, "out", entity.MessageRef{ID: id})
					if tc.relay && out.State != entity.Relayed {
						t.Fatalf("sender before relay pickup = %s", out.State)
					}
					if tc.relay {
						if _, err := recipient.store.Message(ctx, "in", entity.MessageRef{ID: id}); !errors.Is(err, entity.ErrMessageNotFound) {
							t.Fatalf("recipient should still be offline: %v", err)
						}
						assertRelayPrivacy(t, sender, recipient, id)
					}
					syncNode(t, recipient)
					syncNode(t, sender)
					ref := entity.MessageRef{Sender: sender.identity.ID, ID: id}
					if state := lookup(t, sender, "out", ref).State; state != entity.Delivered {
						t.Fatalf("sender status = %s", state)
					}
					in := lookup(t, recipient, "in", ref)
					got, err := recipient.service.View(in)
					must(t, err)
					if !bytes.Equal(got.Payload, message.Payload) {
						t.Fatalf("received payload = %s", got.Payload)
					}
					must(t, recipient.service.Receive(ctx, in.Wire, ref))
					must(t, recipient.service.Claim(ctx, ref, "Project A"))
					if err := recipient.service.Claim(ctx, ref, "Project B"); err == nil {
						t.Fatal("duplicate claim succeeded")
					}
					reply := entity.Message{MessageType: resultType, Payload: json.RawMessage(`{"decision":"accepted","project":"Project A","task_id":"001"}`)}
					resultID, err := recipient.service.Reply(ctx, ref, reply)
					must(t, err)
					retryID, err := recipient.service.Reply(ctx, ref, reply)
					must(t, err)
					if resultID != retryID {
						t.Fatal("reply retry created another message")
					}
					syncNode(t, recipient)
					syncNode(t, sender)
					result := lookup(t, sender, "in", entity.MessageRef{ID: resultID})
					outcome, err := sender.service.View(result)
					must(t, err)
					if outcome.ReplyTo == nil || *outcome.ReplyTo != ref || outcome.MessageType != resultType ||
						!bytes.Equal(outcome.Payload, reply.Payload) {
						t.Fatalf("outcome = %+v", outcome)
					}
				}
			}
		})
	}
}

func TestPendingPackageCanBeInstalledOrDeclined(t *testing.T) {
	fixture := newNetworkFixture(t, 2, true)
	a, b := fixture.nodes[0], fixture.nodes[1]
	ctx := t.Context()
	b.install(false)
	first, err := a.service.Send(ctx, b.identity.ID, proposal("Wait for installation"))
	must(t, err)
	second, err := a.service.Send(ctx, b.identity.ID, proposal("Decline installation"))
	must(t, err)
	syncNode(t, a)
	syncNode(t, b)
	for _, id := range []string{first, second} {
		if state := lookup(t, b, "in", entity.MessageRef{ID: id}).State; state != entity.AwaitingPackage {
			t.Fatalf("pending status = %s", state)
		}
		if state := lookup(t, a, "out", entity.MessageRef{ID: id}).State; state != entity.Relayed {
			t.Fatalf("delivery was prematurely confirmed: %s", state)
		}
	}
	firstRef := entity.MessageRef{ID: first, Sender: a.identity.ID}
	if _, err := b.service.ResolvePackage(ctx, firstRef, false); err == nil {
		t.Fatal("accepted message before package installation")
	}
	secondRef := entity.MessageRef{ID: second, Sender: a.identity.ID}
	pending := lookup(t, b, "in", secondRef)
	_, err = b.service.ResolvePackage(ctx, secondRef, true)
	must(t, err)
	b.install(true)
	_, err = b.service.ResolvePackage(ctx, firstRef, false)
	must(t, err)
	must(t, b.service.Receive(ctx, pending.Wire, secondRef))
	syncNode(t, b)
	syncNode(t, a)

	if state := lookup(t, a, "out", firstRef).State; state != entity.Delivered {
		t.Fatalf("installed message state = %s", state)
	}
	if record := lookup(t, b, "in", secondRef); record.State != entity.Rejected || record.Wire != "" {
		t.Fatalf("declined message retained content or wrong state: %s", record.State)
	}
	if record := lookup(t, a, "out", secondRef); record.State != entity.Rejected || record.Reason != "package-declined" {
		t.Fatalf("sender did not see recipient rejection: %+v", record)
	}
}

func TestRelaySurvivesRestartBeforePickup(t *testing.T) {
	fixture := newNetworkFixture(t, 2, false)
	a, b := fixture.nodes[0], fixture.nodes[1]
	path := t.TempDir()
	first, err := repository.OpenRelayStore(path)
	must(t, err)
	ctx := t.Context()
	id, err := a.service.Send(ctx, b.identity.ID, proposal("Survive restart"))
	must(t, err)
	out := lookup(t, a, "out", entity.MessageRef{ID: id})
	must(t, first.Put(ctx, out.Envelope, out.Wire, out.Digest))
	must(t, first.Close())
	reopened, err := repository.OpenRelayStore(path)
	must(t, err)
	defer reopened.Close()
	mail, err := reopened.Mailbox(ctx, b.identity.ID)
	must(t, err)
	if len(mail) != 1 || mail[0].ID != id {
		t.Fatalf("mail after restart = %d items", len(mail))
	}
	must(t, reopened.Acknowledge(ctx, b.identity.ID, mail[0].MessageRef))
	if err := reopened.Put(ctx, out.Envelope, out.Wire+"different", out.Digest+"different"); !errors.Is(err, entity.ErrMessageConflict) {
		t.Fatalf("conflicting message ID = %v", err)
	}
	must(t, reopened.Put(ctx, out.Envelope, out.Wire, out.Digest))
	mail, err = reopened.Mailbox(ctx, b.identity.ID)
	must(t, err)
	if len(mail) != 0 {
		t.Fatal("acknowledged message was requeued")
	}
}

func TestOutboxRetriesAfterUnavailablePeer(t *testing.T) {
	fixture := newNetworkFixture(t, 2, false)
	a, b := fixture.nodes[0], fixture.nodes[1]
	ctx := t.Context()
	id, err := a.service.Send(ctx, b.identity.ID, proposal("Queue while A cannot reach B"))
	must(t, err)
	unavailable := driver.NewTransport(a.tls, map[string]driver.Destination{b.identity.ID: {Endpoint: "https://127.0.0.1:0"}}, "")
	defer unavailable.Close()
	if err := a.service.Sync(ctx, unavailable); err == nil {
		t.Fatal("sync unexpectedly reached an unavailable peer")
	}
	out := lookup(t, a, "out", entity.MessageRef{ID: id})
	if out.State != entity.Queued || out.Attempts != 1 || out.Reason == "" {
		t.Fatalf("queued message after failed attempt = %+v", out)
	}
	must(t, a.store.Attempt(ctx, out, out.State, "", time.Now().Add(-time.Second)))
	syncNode(t, a)
	syncNode(t, b)
	if state := lookup(t, a, "out", entity.MessageRef{ID: id}).State; state != entity.Delivered {
		t.Fatalf("message after reconnect = %s", state)
	}
}

type networkNode struct {
	identity  driver.Identity
	service   usecase.Service
	store     *repository.NetworkStore
	tls       *tls.Config
	transport *driver.HTTPTransport
	endpoint  string
	install   func(bool)
}

type testFixture struct {
	nodes    []*networkNode
	relayURL string
}

func newNetworkFixture(t *testing.T, count int, relay bool) testFixture {
	t.Helper()
	caCert, caKey, ca := testCA(t)
	fixture := testFixture{}
	members := make(map[string]string)
	peers := make(map[string]usecase.PeerKeys)
	for range count {
		identity, err := driver.NewIdentity()
		must(t, err)
		signing, encryption, err := identity.PublicKeys()
		must(t, err)
		members[identity.ID] = signing
		peers[identity.ID] = usecase.PeerKeys{Signing: signing, Encryption: encryption}
		store, err := repository.OpenNetworkStore(t.TempDir())
		must(t, err)
		t.Cleanup(func() { _ = store.Close() })
		installed := true
		node := &networkNode{
			identity: identity, store: store, tls: testTLS(t, caCert, caKey, ca, identity.ID),
			install: func(value bool) { installed = value },
		}
		node.service = usecase.Service{ID: identity.ID, Codec: identity, Store: store,
			Validate: func(key entity.MessageType, payload json.RawMessage) (bool, error) {
				if !installed || (key != proposalType && key != resultType) {
					return false, nil
				}
				if len(payload) == 0 {
					return true, errors.New("empty payload")
				}
				return true, nil
			},
		}
		fixture.nodes = append(fixture.nodes, node)
	}

	for _, node := range fixture.nodes {
		node.service.Peers = make(map[string]usecase.PeerKeys)
		for id, key := range peers {
			if id != node.identity.ID {
				node.service.Peers[id] = key
			}
		}
		if !relay {
			node.endpoint = startTLS(t, node.tls, driver.DirectHandler(node.service)).URL
		}
	}
	if relay {
		dir := t.TempDir()
		store, err := repository.OpenRelayStore(dir)
		must(t, err)
		t.Cleanup(func() { _ = store.Close() })
		fixture.relayURL = startTLS(t, testTLS(t, caCert, caKey, ca, ""), driver.RelayHandler(store, members)).URL
	}
	for _, node := range fixture.nodes {
		routes := make(map[string]driver.Destination)
		for _, other := range fixture.nodes {
			if node != other {
				routes[other.identity.ID] = driver.Destination{Endpoint: other.endpoint, ViaRelay: relay}
			}
		}
		node.transport = driver.NewTransport(node.tls, routes, fixture.relayURL)
		t.Cleanup(node.transport.Close)
	}
	return fixture
}

func assertRelayPrivacy(t *testing.T, a, b *networkNode, id string) {
	t.Helper()
	ctx := t.Context()
	visibleToA, err := a.transport.Pull(ctx)
	must(t, err)
	if len(visibleToA) != 0 {
		t.Fatal("sender read the recipient mailbox")
	}
	must(t, a.transport.Acknowledge(ctx, entity.MessageRef{Sender: a.identity.ID, ID: id}))
	visibleToB, err := b.transport.Pull(ctx)
	must(t, err)
	if len(visibleToB) != 1 || visibleToB[0].ID != id {
		t.Fatal("wrong message in recipient mailbox")
	}
	wire := visibleToB[0].Wire
	packet, err := driver.Verify(wire, func(sender string) (string, bool) {
		keys, found := b.service.Peers[sender]
		return keys.Signing, found
	})
	must(t, err)
	if bytes.Contains(packet.Ciphertext, []byte("Only the recipient")) || bytes.Contains(packet.Ciphertext, []byte("task.proposal")) {
		t.Fatal("relay stored unencrypted application data")
	}
}

func proposal(title string) entity.Message {
	data, _ := json.Marshal(map[string]string{"title": title})
	return entity.Message{MessageType: proposalType, Payload: data}
}

func lookup(t *testing.T, node *networkNode, direction string, ref entity.MessageRef) entity.MessageRecord {
	t.Helper()
	record, err := node.store.Message(t.Context(), direction, ref)
	must(t, err)
	return record
}

func syncNode(t *testing.T, node *networkNode) {
	t.Helper()
	must(t, node.service.Sync(t.Context(), node.transport))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testCA(t *testing.T) (*x509.Certificate, ed25519.PrivateKey, *x509.CertPool) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute),
		NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, key)
	must(t, err)
	cert, err := x509.ParseCertificate(der)
	must(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return cert, key, pool
}

func testTLS(t *testing.T, ca *x509.Certificate, signer ed25519.PrivateKey, pool *x509.CertPool, id string) *tls.Config {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	template := &x509.Certificate{SerialNumber: new(big.Int).SetBytes([]byte(uuid.NewString())),
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	if id != "" {
		uri, err := url.Parse("urn:vaibe:instance:" + id)
		must(t, err)
		template.URIs = []*url.URL{uri}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, public, signer)
	must(t, err)
	leaf, err := x509.ParseCertificate(der)
	must(t, err)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}},
		RootCAs: pool, ClientCAs: pool, MinVersion: tls.VersionTLS13}
}

func startTLS(t *testing.T, config *tls.Config, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = config.Clone()
	server.TLS.ClientAuth = tls.RequireAndVerifyClientCert
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func TestIdentityIsStableAndPrivate(t *testing.T) {
	dir := t.TempDir()
	must(t, privateDirectory(filepath.Join(dir, repository.NetworkDirectory)))
	path := filepath.Join(dir, repository.NetworkDirectory, "identity.yaml")
	identity, err := driver.NewIdentity()
	must(t, err)
	must(t, saveIdentity(path, identity))
	reopened, err := readIdentity(path)
	must(t, err)
	if reopened.ID != identity.ID {
		t.Fatal("identity changed on reload")
	}
	info, err := os.Stat(path)
	must(t, err)
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatal("secret key is readable by other users")
	}
}
