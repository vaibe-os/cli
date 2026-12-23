package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/entity"
)

type teamRelayFixture struct {
	a, b                   string
	run                    func(string, ...string) string
	execute                func(string, ...string) (string, error)
	field                  func(string, string) string
	clone                  func(string) string
	restartA, restartRelay func()
}

func newTeamRelayFixture(t *testing.T) teamRelayFixture {
	t.Helper()
	for _, key := range []string{"VAIBE_TLS_CERT", "VAIBE_TLS_KEY", "VAIBE_TLS_CA", "VAIBE_RELAY_ENDPOINT", "VAIBE_RELAY_LISTEN"} {
		// Restore the original environment at cleanup. Even an empty CLI
		// environment variable counts as an explicit flag override.
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	t.Cleanup(cancel)

	execute := func(dir string, args ...string) (string, error) {
		t.Chdir(dir)
		var out strings.Builder
		app := newApp(false)
		app.Writer, app.ErrWriter = &out, io.Discard
		err := app.Run(ctx, append([]string{"vaibe"}, args...))
		return strings.TrimSpace(out.String()), err
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := execute(dir, args...)
		if err != nil {
			t.Fatalf("%s %s: %v", args[0], args[1], err)
		}
		return out
	}
	field := func(result, key string) string {
		t.Helper()
		var fields map[string]json.RawMessage
		var text string
		if json.Unmarshal([]byte(result), &fields) != nil || json.Unmarshal(fields[key], &text) != nil || text == "" {
			t.Fatalf("missing field %s in command response", key)
		}
		return text
	}

	relay := t.TempDir()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	run(relay, "relay", "init", "--listen", address, "--endpoint", "https://"+address)
	run(relay, "relay", "office", "add", "studio")
	relayPath := filepath.Join(repository.RelayDirectory, "process.yaml")
	stopRelay := serveTeamFixture(t, ctx, relay, "relay", relayPath)

	server := func(name string) string {
		root := t.TempDir()
		writeTeamFile(t, root, "vaibe.yaml", "schema: {kind: Instance, version: 1.0}\nname: "+name+
			"\ndependencies: [github.com/example/core@main]\n")
		const pkg = ".vaibe/packages/core/"
		writeTeamFile(t, root, pkg+".vaibe-package-source", "github.com/example/core@main")
		writeTeamFile(t, root, pkg+"vaibe.yaml", "package: {message_types: {directory: messages}}\n")
		for _, kind := range []string{"agent.prompt", "agent.prompt.reply"} {
			folder := pkg + "messages/" + kind + "/"
			writeTeamFile(t, root, folder+"vaibe.yaml", "schema: {kind: MessageType, version: 1.0}\nname: "+kind+
				"\nsummary: Test message.\nmessage_type: {version: 1, payload_schema: payload.json}\n")
			writeTeamFile(t, root, folder+"payload.json", `{"type":"object"}`)
		}
		run(root, "network", "join", run(relay, "relay", "invite", "--office", "studio"))
		return root
	}
	clone := func(root string) string {
		dir := t.TempDir()
		data, err := os.ReadFile(filepath.Join(root, "vaibe.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		writeTeamFile(t, dir, "vaibe.yaml", string(data))
		return dir
	}
	a, b := server("alpha"), server("beta")
	teamPath := filepath.Join(repository.NetworkDirectory, "team-process.yaml")
	stopA := serveTeamFixture(t, ctx, a, "team", teamPath)
	serveTeamFixture(t, ctx, b, "team", teamPath)
	return teamRelayFixture{
		a: a, b: b, run: run, execute: execute, field: field, clone: clone,
		restartA: func() {
			stopA()
			stopA = serveTeamFixture(t, ctx, a, "team", teamPath)
		},
		restartRelay: func() {
			stopRelay()
			stopRelay = serveTeamFixture(t, ctx, relay, "relay", relayPath)
		},
	}
}

func TestTeamRelayFlow(t *testing.T) {
	f := newTeamRelayFixture(t)
	a, b, clone := f.a, f.b, f.clone
	run, execute, field := f.run, f.execute, f.field
	alice, bob := clone(a), clone(b)
	link := run(a, "team", "invite", "Alice")
	if !strings.HasPrefix(link, "vaibe://team-relay?invite=") {
		t.Fatal("expected a team relay invitation")
	}
	if _, err := execute(bob, "network", "join", link); err == nil || !strings.Contains(err.Error(), "network.id") {
		t.Fatal("expected a network ID mismatch in an unrelated clone")
	}
	// A working route does not authorize a different inner TLS identity.
	const prefix = "vaibe://team-relay?invite="
	invitation, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, prefix))
	if err != nil {
		t.Fatal(err)
	}
	badPin := strings.Replace(string(invitation), field(string(invitation), "fingerprint"), strings.Repeat("0", 64), 1)
	if _, err := execute(alice, "network", "join", prefix+base64.RawURLEncoding.EncodeToString([]byte(badPin))); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatal("expected rejection of a mismatched team certificate behind the relay")
	}
	enrollment := run(alice, "network", "join", link)
	device := field(enrollment, "device_id")
	other := clone(a)
	if _, err := execute(other, "network", "join", link); err == nil || !strings.Contains(err.Error(), entity.ErrTeamAccess.Error()) {
		t.Fatal("second device reused a single-use invitation")
	}
	run(other, "network", "join", run(a, "team", "invite-device", field(enrollment, "member_id")))
	run(bob, "network", "join", run(b, "team", "invite", "Bob"))
	idA := field(run(a, "network", "status"), "id")
	idB := field(run(b, "network", "status"), "id")
	synchronize := func(servers ...string) {
		t.Helper()
		for _, dir := range servers {
			run(dir, "message", "sync")
		}
	}
	synchronize(a, b)
	writeTeamFile(t, alice, "request.json", `{"prompt":"ping"}`)
	request := field(run(alice, "message", "send", "--package", "core", "--type", "agent.prompt",
		"--file", "request.json", idB), "message_id")
	synchronize(a, b, a)
	shown := run(bob, "message", "show", "--sender", idA, request)
	if field(shown, "status") != entity.Delivered || field(shown, "sender") != idA {
		t.Fatal("request was not delivered from the correct team")
	}
	lease := field(run(bob, "message", "claim", "--sender", idA, request), "lease")
	writeTeamFile(t, bob, "reply.json", `{"answer":"pong"}`)
	reply := field(run(bob, "message", "decide", "--sender", idA, "--lease", lease,
		"--package", "core", "--type", "agent.prompt.reply", "--file", "reply.json", request), "result_message_id")
	synchronize(b, a, b)

	f.restartA()
	var result struct {
		ReplyTo entity.MessageRef       `json:"reply_to"`
		Payload struct{ Answer string } `json:"payload"`
	}
	shown = run(alice, "message", "show", "--sender", idB, reply)
	if err := json.Unmarshal([]byte(shown), &result); err != nil {
		t.Fatal(err)
	}
	if result.Payload.Answer != "pong" || result.ReplyTo != (entity.MessageRef{Sender: idA, ID: request}) {
		t.Fatal("incorrect reply or missing reference after server restart")
	}
	run(a, "team", "revoke", "--device", device)
	if _, err := execute(alice, "message", "inbox"); err == nil || !strings.Contains(err.Error(), entity.ErrTeamAccess.Error()) {
		t.Fatal("expected access denied for revoked device")
	}
	run(other, "message", "inbox")

	// Cancel idle /listen requests, then restart the same relay. Neither
	// team server nor any enrolled device should require a restart.
	f.restartRelay()
	deadline := time.Now().Add(8 * time.Second)
	for {
		_, err := execute(other, "message", "inbox")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mailbox unavailable after relay restart: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	run(bob, "message", "inbox")
}

func writeTeamFile(t *testing.T, dir, name, data string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Wait for the daemon's ready callback before switching to another checkout.
// After startup both servers operate on absolute paths.
func serveTeamFixture(t *testing.T, parent context.Context, dir, service, marker string) func() {
	t.Helper()
	t.Chdir(dir)
	ctx, cancel := context.WithCancel(parent)
	app := newApp(false)
	app.Writer, app.ErrWriter = io.Discard, io.Discard
	done := make(chan struct{})
	var err error
	go func() {
		defer close(done)
		err = app.Run(ctx, []string{"vaibe", service, "serve"})
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("%s serve did not stop", service)
		}
	}
	t.Cleanup(stop)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case <-done:
			t.Fatalf("%s serve exited before becoming ready: %v", service, err)
		case <-timeout:
			t.Fatalf("%s serve did not become ready", service)
		case <-ticker.C:
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return stop
			}
		}
	}
}
