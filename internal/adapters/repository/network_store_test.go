package repository

import (
	"reflect"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestRelayPeerCachePinsKeysAcrossSnapshots(t *testing.T) {
	store, err := OpenNetworkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	peer := entity.RelayPeer{ID: "bob", Name: "Bob", SigningKey: "original", EncryptionKey: "original"}
	if err := store.ReplaceRelayPeers(ctx, "relay", []entity.RelayPeer{peer}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceRelayPeers(ctx, "relay", nil); err != nil {
		t.Fatal(err)
	}
	modified := peer
	modified.EncryptionKey = "replacement"
	if err := store.ReplaceRelayPeers(ctx, "relay", []entity.RelayPeer{modified}); err != nil {
		t.Fatal(err)
	}
	if peers, err := store.RelayPeers(ctx, "relay"); err != nil || len(peers) != 0 {
		t.Fatalf("replacement was accepted: %+v, %v", peers, err)
	}
	peer.Name = "Bob updated"
	if err := store.ReplaceRelayPeers(ctx, "relay", []entity.RelayPeer{peer}); err != nil {
		t.Fatal(err)
	}
	if peers, err := store.RelayPeers(ctx, "relay"); err != nil || len(peers) != 1 || !reflect.DeepEqual(peers[0], peer) {
		t.Fatalf("original peer did not return: %+v, %v", peers, err)
	}
}
