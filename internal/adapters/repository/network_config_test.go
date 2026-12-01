package repository

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateNetworkKeepsLocalRoutesAndTrust(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: alice
network:
  id: alice
  listen: 127.0.0.1:18433
  relay_url: https://127.0.0.1:8434
  relay_id: relay-id
  relay_fingerprint: relay-certificate
  peers:
    bob:
      name: Bob
      via_relay: true
      signing_key: signer
      encryption_key: encryption
      endpoint: https://127.0.0.1:18434
      tls_fingerprint: direct-certificate
`,
	})
	repo := Instances{}
	for range 2 {
		if err := repo.MigrateNetwork(root); err != nil {
			t.Fatal(err)
		}
		config, err := repo.Network(root)
		if err != nil {
			t.Fatal(err)
		}
		peer := config.Peers["bob"]
		if !peer.ViaRelay || peer.Name != "Bob" || peer.Endpoint != "https://127.0.0.1:18434" ||
			peer.Fingerprint != "direct-certificate" || config.RelayID != "relay-id" ||
			config.RelayFingerprint != "relay-certificate" || config.Listen != "127.0.0.1:18433" {
			t.Fatalf("unexpected migrated settings: %+v", config)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(root, "vaibe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"signing_key", "fingerprint", "encryption_key", "https:", "listen:", "via_relay"} {
		if strings.Contains(string(manifest), secret) {
			t.Fatalf("%s remains in the manifest:\n%s", secret, manifest)
		}
	}
	info, err := os.Stat(filepath.Join(root, NetworkDirectory, "settings.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("local settings permissions = %o", info.Mode().Perm())
	}
}
