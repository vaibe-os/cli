package repository

import (
	"testing"
)

func TestSwitchRelayRoutePreservesDirectPeer(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFiles(t, root, map[string]string{
		"vaibe.yaml": `schema: {kind: Instance, version: 1.0}
name: alice
network:
  id: alice
  listen: 127.0.0.1:18433
  peers:
    bob:
      name: Bob
      signing_key: signer
      encryption_key: encryption
      endpoint: https://127.0.0.1:18434
      tls_fingerprint: direct-certificate
`,
	})
	repo := Instances{}
	if err := repo.RouteNetworkPeer(root, "bob", true); err == nil {
		t.Fatal("routed through an unconfigured coordinator")
	}
	if err := repo.SetNetworkRelay(root, "https://127.0.0.1:8434", "coord", "coordinator-certificate"); err != nil {
		t.Fatal(err)
	}
	for _, viaRelay := range []bool{true, false} {
		if err := repo.RouteNetworkPeer(root, "bob", viaRelay); err != nil {
			t.Fatal(err)
		}
		config, err := repo.Network(root)
		if err != nil {
			t.Fatal(err)
		}
		peer := config.Peers["bob"]
		if peer.ViaRelay != viaRelay || peer.Name != "Bob" || peer.Endpoint != "https://127.0.0.1:18434" ||
			peer.Fingerprint != "direct-certificate" || config.RelayID != "coord" || config.Listen != "127.0.0.1:18433" {
			t.Fatalf("unexpected route after switch: %+v", config)
		}
	}
}
