package network

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	driver "vaibe-os/cli/internal/drivers/network"
	"vaibe-os/cli/internal/entity"
)

func teamTestRoot(t *testing.T, network string) string {
	t.Helper()
	root := t.TempDir()
	manifest := "schema: {kind: Instance, version: 1.0}\nname: test\n" + network
	must(t, os.WriteFile(filepath.Join(root, "vaibe.yaml"), []byte(manifest), 0o600))
	return root
}

func TestTeamServeRequiresRegisteredServer(t *testing.T) {
	for _, manifest := range []string{"", "network: {id: " + uuid.NewString() + ", relay: {id: " + uuid.NewString() + "}}\n"} {
		root := teamTestRoot(t, manifest)
		t.Chdir(root)
		cmd := &cli.Command{Name: "serve", Action: TeamServe, Writer: io.Discard}
		if err := cmd.Run(t.Context(), []string{"serve"}); err == nil || !strings.Contains(err.Error(), "registered") {
			t.Fatalf("team serve without registration: %v", err)
		}
		if _, err := os.Stat(filepath.Join(root, repository.NetworkDirectory)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected network state: %v", err)
		}
	}
}

func TestTeamServePreservesRoutePinsAndMembers(t *testing.T) {
	root := teamTestRoot(t, "")
	t.Chdir(root)
	ctx := t.Context()
	repo := repository.Instances{}
	identity, err := ensureNetwork(root, "")
	must(t, err)
	relay := pairProfileForTest(t, "relay")
	must(t, repo.SetNetworkRelay(root, relay.Endpoint, relay.ID, relay.Fingerprint))
	cmd := &cli.Command{Name: "serve", Writer: io.Discard}
	cfg, err := prepareRelayTeam(ctx, cmd, root)
	must(t, err)
	if cfg.ID != identity.ID || cfg.Endpoint != "" || cfg.Listen != "" || cfg.Relay == nil ||
		cfg.Relay.ID != relay.ID || !validToken(cfg.Relay.Route) || cfg.Fingerprint != driver.Fingerprint(cfg.inner.Certificates[0].Leaf) ||
		cfg.Fingerprint == driver.Fingerprint(cfg.outer.Certificates[0].Leaf) {
		t.Fatal("relay mailbox must use distinct keys, a persistent route and no direct endpoint")
	}
	var out bytes.Buffer
	invite := &cli.Command{Name: "invite", Writer: &out, Action: TeamInvite}
	must(t, invite.Run(ctx, []string{"invite", "Alice"}))
	link, err := decodeTeamInvite(strings.TrimSpace(out.String()))
	must(t, err)
	if !link.teamEndpoint.equal(cfg.teamEndpoint) {
		t.Fatal("invite changed the team endpoint")
	}
	next, err := prepareRelayTeam(ctx, cmd, root)
	must(t, err)
	if !next.teamEndpoint.equal(cfg.teamEndpoint) {
		t.Fatal("restart changed team credentials")
	}
	instance, _, err := openTeamServer(ctx)
	must(t, err)
	members, err := instance.store.TeamMembers(ctx, false)
	instance.store.Close()
	must(t, err)
	if len(members) != 1 || members[0].Name != "Alice" {
		t.Fatal("restart lost members")
	}
	initCmd := &cli.Command{Name: "init", Writer: io.Discard, Action: TeamInit}
	if err := initCmd.Run(ctx, []string{"init"}); err == nil {
		t.Fatal("team init changed a relay mailbox to direct HTTPS")
	}
	must(t, repo.SetNetworkRelay(root, relay.Endpoint, relay.ID, strings.Repeat("a", 64)))
	if _, err := prepareRelayTeam(ctx, cmd, root); err == nil {
		t.Fatal("restart accepted a changed relay fingerprint")
	}
	must(t, repo.SetNetworkRelay(root, relay.Endpoint, relay.ID, relay.Fingerprint))
	key := filepath.Join(root, repository.NetworkDirectory, "team-tls", "tls.key")
	must(t, os.Remove(key))
	if _, err := prepareRelayTeam(ctx, cmd, root); err == nil {
		t.Fatal("restart accepted missing team key")
	}
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restart recreated missing key")
	}
}

func TestTeamServePreservesDirectMailbox(t *testing.T) {
	root := teamTestRoot(t, "")
	t.Chdir(root)
	cmd := &cli.Command{Name: "init", Writer: io.Discard, Action: TeamInit}
	must(t, cmd.Run(t.Context(), []string{"init"}))
	relay := pairProfileForTest(t, "relay")
	must(t, (repository.Instances{}).SetNetworkRelay(root, relay.Endpoint, relay.ID, relay.Fingerprint))
	if _, err := prepareRelayTeam(t.Context(), cmd, root); err == nil || !strings.Contains(err.Error(), "team start") {
		t.Fatalf("unexpected direct migration: %v", err)
	}
	var out bytes.Buffer
	invite := &cli.Command{Name: "invite", Writer: &out, Action: TeamInvite}
	must(t, invite.Run(t.Context(), []string{"invite", "Alice"}))
	link, err := decodeTeamInvite(strings.TrimSpace(out.String()))
	must(t, err)
	if link.Relay != nil || link.Endpoint != "https://"+teamDefaultListen {
		t.Fatal("direct mailbox endpoint changed")
	}
}

func TestNetworkJoinChecksTeamBeforeOpeningRuntime(t *testing.T) {
	id := uuid.NewString()
	root := teamTestRoot(t, "network: {id: "+id+", relay: {id: "+uuid.NewString()+"}}\n")
	t.Chdir(root)
	relay := pairProfileForTest(t, "relay")
	link := teamLink{teamEndpoint: teamEndpoint{ID: id, Fingerprint: strings.Repeat("1", 64),
		Relay: &driver.TeamRelay{ID: relay.ID, Endpoint: relay.Endpoint, Fingerprint: relay.Fingerprint,
			Route: base64.RawURLEncoding.EncodeToString(randBytes())}},
		Token: base64.RawURLEncoding.EncodeToString(randBytes())}
	encode := func(host string, link teamLink) string {
		var out bytes.Buffer
		must(t, printLink(&out, host, "invite", link))
		return strings.TrimSpace(out.String())
	}
	raw := encode("team-relay", link)
	for _, action := range []cli.ActionFunc{Join, TeamJoin} {
		cmd := &cli.Command{Name: "join", Writer: io.Discard, Action: action}
		err := cmd.Run(t.Context(), []string{"join", raw})
		if err == nil || !strings.Contains(err.Error(), "network.relay.id") || strings.Contains(err.Error(), link.Token) {
			t.Fatalf("unexpected mismatch error: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, repository.NetworkDirectory)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("join initialized a clone before checking the invitation")
	}
	mixed := link
	mixed.Endpoint = relay.Endpoint
	direct := mixed
	direct.Relay = nil
	for _, bad := range []string{encode("team", link), encode("team-relay", mixed), encode("team-relay", direct), raw + "&invite=oops"} {
		if _, err := decodeTeamInvite(bad); err == nil || strings.Contains(err.Error(), link.Token) {
			t.Fatal("accepted ambiguous team link or disclosed secret")
		}
	}
	if _, err := decodeRelayInvite(raw); err == nil {
		t.Fatal("team link accepted as ordinary relay invitation")
	}
	root = teamTestRoot(t, "network: {id: "+id+", relay: {id: "+relay.ID+"}}\n")
	must(t, privateDirectory(filepath.Join(root, repository.NetworkDirectory)))
	client := teamClientConfig{teamEndpoint: link.teamEndpoint, TeamDevice: entity.TeamDevice{ID: uuid.NewString(), MemberID: uuid.NewString()}, Secret: base64.RawURLEncoding.EncodeToString(randBytes())}
	must(t, repository.WriteNetworkState(teamFile(root, "client"), "TeamDevice", client))
	stored, err := teamClientAt(root)
	must(t, err)
	if stored == nil || !stored.teamEndpoint.equal(link.teamEndpoint) {
		t.Fatal("team device lost its relay route")
	}
	must(t, (repository.Instances{}).SetNetworkRelay(root, relay.Endpoint, relay.ID, strings.Repeat("f", 64)))
	if _, err := teamClientAt(root); err == nil {
		t.Fatal("team device accepted a changed local relay fingerprint")
	}
}

func TestRelayTeamDaemonSerializesStartsUntilReady(t *testing.T) {
	root := t.TempDir()
	must(t, privateDirectory(filepath.Join(root, repository.NetworkDirectory)))
	duplicate := func(context.Context, func() error) error {
		t.Fatal("duplicate start reached the relay")
		return nil
	}
	err := runRelayTeamDaemon(t.Context(), root, func(ctx context.Context, ready func() error) error {
		if err := runRelayTeamDaemon(ctx, root, duplicate); !errors.Is(err, os.ErrExist) {
			t.Fatalf("concurrent start before readiness: %v", err)
		}
		must(t, ready())
		if err := runRelayTeamDaemon(ctx, root, duplicate); err == nil || !strings.Contains(err.Error(), "already running") {
			t.Fatalf("concurrent start after readiness: %v", err)
		}
		return nil
	})
	must(t, err)
	must(t, runRelayTeamDaemon(t.Context(), root, func(_ context.Context, ready func() error) error {
		return ready()
	}))
}

func TestTeamJoinRetryAfterWrongRouteRejectionAndLostResponse(t *testing.T) {
	id, relayID := uuid.NewString(), uuid.NewString()
	root := teamTestRoot(t, "network: {id: "+id+", relay: {id: "+relayID+"}}\n")
	t.Chdir(root)
	ca, key, pool := testCA(t)
	tls := testTLS(t, ca, key, pool, id)
	token := base64.RawURLEncoding.EncodeToString(randBytes())
	attempt := make(chan teamEnrollment, 2)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var enrollment teamEnrollment
		if err := json.NewDecoder(r.Body).Decode(&enrollment); err != nil || enrollment.Token != token {
			http.Error(w, enrollment.Token, http.StatusUnauthorized)
			return
		}
		attempt <- enrollment
		if len(attempt) == 1 {
			// Simulate a committed enrollment with a truncated response.
			_, _ = io.WriteString(w, "{")
			return
		}
		_ = writeJSON(w, entity.TeamDevice{ID: enrollment.Device, MemberID: uuid.NewString()})
	}))
	server.TLS = tls
	server.StartTLS()
	defer server.Close()
	link := teamLink{teamEndpoint: teamEndpoint{ID: id, Endpoint: server.URL, Fingerprint: driver.Fingerprint(tls.Certificates[0].Leaf)}, Token: token}
	join := func(host string, link teamLink) error {
		var out bytes.Buffer
		must(t, printLink(&out, host, "invite", link))
		cmd := &cli.Command{Name: "join", Writer: io.Discard, Action: Join}
		return cmd.Run(t.Context(), []string{"join", strings.TrimSpace(out.String())})
	}
	reject := func(host string, bad teamLink) {
		t.Helper()
		if err := join(host, bad); err == nil || strings.Contains(err.Error(), bad.Token) {
			t.Fatal("accepted invalid invitation or disclosed its token")
		}
		if _, err := os.Stat(teamFile(root, "client")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("an unsuccessful invitation pinned the wrong server")
		}
	}
	bad := link
	bad.Endpoint = ""
	bad.Relay = &driver.TeamRelay{ID: relayID, Endpoint: server.URL, Fingerprint: strings.Repeat("a", 64), Route: base64.RawURLEncoding.EncodeToString(randBytes())}
	reject("team-relay", bad)
	bad = link
	bad.Fingerprint = strings.Repeat("b", 64)
	reject("team", bad)
	bad = link
	bad.Token = base64.RawURLEncoding.EncodeToString(randBytes())
	reject("team", bad)
	if err := join("team", link); err == nil {
		t.Fatal("expected a truncated response")
	}
	var pending teamClientConfig
	must(t, teamRead(teamFile(root, "client"), &pending))
	must(t, join("team", link))
	if len(attempt) != 2 {
		t.Fatal("expected two valid enrollment requests")
	}
	first, second := <-attempt, <-attempt
	if first != second || first.Device != pending.TeamDevice.ID || first.Secret != pending.Secret {
		t.Fatal("retry replaced the pending credentials")
	}
}
