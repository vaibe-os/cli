package repository

import (
	"errors"
	"testing"
	"time"

	"vaibe-os/cli/internal/entity"
)

func TestRelayQuotaAndExpiredMailbox(t *testing.T) {
	store, err := OpenRelayStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	now := time.Now()
	_, err = store.db.ExecContext(ctx, `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < ?)
		INSERT INTO mailbox(sender,id,recipient,expires,wire,digest)
		SELECT 'sender',n,'recipient',?,'envelope','digest' FROM seq`, mailboxLimit, now.Add(time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	newMessage := entity.Envelope{Sender: "another", ID: "new", Recipient: "recipient", ExpiresAt: now.Add(time.Hour)}
	if err := store.Put(ctx, newMessage, "new envelope", "new digest"); !errors.Is(err, entity.ErrMailboxFull) {
		t.Fatalf("put at mailbox quota = %v", err)
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE mailbox SET expires=? WHERE id='1'", now.Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, newMessage, "new envelope", "new digest"); err != nil {
		t.Fatal(err)
	}
	items, err := store.Mailbox(ctx, "recipient")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 16 || items[0].ID != "2" {
		t.Fatalf("unexpected mailbox batch: %+v", items)
	}
}

func TestRelayInvitationBindsOneMemberAndItsKeys(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenRelayStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if err := store.AddOffice(ctx, "team"); err != nil {
		t.Fatal(err)
	}
	member := RelayMember{ID: "alice", SigningKey: "original-key", Fingerprint: "original-certificate"}
	if err := store.Invite(ctx, "unknown", "bad-link", time.Now().Add(time.Minute)); !errors.Is(err, ErrRelayOfficeNotFound) {
		t.Fatalf("invite to unknown isolation = %v", err)
	}
	if err := store.Invite(ctx, "team", "link", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.Join(ctx, "link", member); err != nil {
			t.Fatal(err)
		}
	}
	other := RelayMember{ID: "bob", SigningKey: "other-key", Fingerprint: "other-certificate"}
	if err := store.Join(ctx, "link", other); !errors.Is(err, ErrRelayInvitationUnavailable) {
		t.Fatalf("reused link = %v", err)
	}
	if err := store.Invite(ctx, "team", "new-link", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	altered := member
	altered.Fingerprint = "different-certificate"
	if err := store.Join(ctx, "new-link", altered); !errors.Is(err, ErrRelayInvitationUnavailable) {
		t.Fatalf("replacement certificate = %v", err)
	}
	if err := store.Invite(ctx, "team", "expired-link", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.Join(ctx, "expired-link", other); !errors.Is(err, ErrRelayInvitationUnavailable) {
		t.Fatalf("expired link = %v", err)
	}
	if persisted, found, err := store.Member(ctx, member.ID); err != nil || !found || persisted != member {
		t.Fatalf("original member = %+v, %v, %v", persisted, found, err)
	}
}

func TestOverlappingIsolationsOnlyAllowDirectCommonMembership(t *testing.T) {
	for _, test := range []struct {
		name    string
		groups  map[string][]string
		blocked [][2]string
		allowed [][2]string
	}{
		{"non-transitive bridge", map[string][]string{"ab": {"a", "b"}, "bc": {"b", "c"}},
			[][2]string{{"a", "c"}, {"c", "a"}}, [][2]string{{"a", "b"}, {"b", "a"}, {"b", "c"}, {"c", "b"}}},
		{"overlapping group and pairs", map[string][]string{"abc": {"a", "b", "c"}, "ad": {"a", "d"}, "dc": {"d", "c"}},
			[][2]string{{"b", "d"}, {"d", "b"}}, [][2]string{{"a", "b"}, {"a", "c"}, {"b", "c"}, {"a", "d"}, {"d", "a"}, {"d", "c"}, {"c", "d"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, err := OpenRelayStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			ctx := t.Context()
			expires := time.Now().Add(time.Hour)
			for group, members := range test.groups {
				if err := store.AddOffice(ctx, group); err != nil {
					t.Fatal(err)
				}
				for _, id := range members {
					token := group + "/" + id
					if err := store.Invite(ctx, group, token, expires); err != nil {
						t.Fatal(err)
					}
					if err := store.Join(ctx, token, RelayMember{ID: id, SigningKey: "key-" + id, Fingerprint: "cert-" + id}); err != nil {
						t.Fatal(err)
					}
					if err := store.PublishPeer(ctx, entity.RelayPeer{ID: id, Name: id, SigningKey: "key-" + id, EncryptionKey: "encryption-" + id}); err != nil {
						t.Fatal(err)
					}
				}
			}
			scoped := IsolatedRelayMailbox{Store: store}
			for _, pair := range test.blocked {
				directory, err := store.Peers(ctx, pair[0])
				if err != nil {
					t.Fatal(err)
				}
				for _, peer := range directory {
					if peer.ID == pair[1] {
						t.Fatalf("%s discovered isolated peer %s", pair[0], pair[1])
					}
				}
				msg := entity.Envelope{ID: "blocked", Sender: pair[0], Recipient: pair[1], ExpiresAt: expires}
				if err := scoped.Put(ctx, msg, "blocked", "digest"); !errors.Is(err, entity.ErrInvalidMessage) {
					t.Fatalf("%s to %s must be isolated, got %v", pair[0], pair[1], err)
				}
				if err := store.Put(ctx, msg, "preexisting", "old-digest"); err != nil {
					t.Fatal(err)
				}
				if items, err := scoped.Mailbox(ctx, pair[1]); err != nil || len(items) != 0 {
					t.Fatalf("legacy message leaked into %s: %+v, %v", pair[1], items, err)
				}
				if err := scoped.Acknowledge(ctx, pair[1], entity.MessageRef{Sender: pair[0], ID: msg.ID}); err != nil {
					t.Fatal(err)
				}
				if items, err := store.Mailbox(ctx, pair[1]); err != nil || len(items) != 1 {
					t.Fatalf("legacy message was affected: %+v, %v", items, err)
				}
			}
			for _, pair := range test.allowed {
				directory, err := store.Peers(ctx, pair[0])
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, peer := range directory {
					found = found || peer.ID == pair[1]
				}
				if !found {
					t.Fatalf("%s did not discover %s", pair[0], pair[1])
				}
				msg := entity.Envelope{ID: pair[0] + pair[1], Sender: pair[0], Recipient: pair[1], ExpiresAt: expires}
				if err := scoped.Put(ctx, msg, "allowed", "digest"); err != nil {
					t.Fatalf("%s to %s should work: %v", pair[0], pair[1], err)
				}
				if items, err := scoped.Mailbox(ctx, pair[1]); err != nil || len(items) != 1 || items[0].ID != msg.ID {
					t.Fatalf("unexpected mailbox for %s: %+v, %v", pair[1], items, err)
				}
				if err := scoped.Acknowledge(ctx, pair[1], entity.MessageRef{Sender: pair[0], ID: msg.ID}); err != nil {
					t.Fatal(err)
				}
			}
			groups, err := store.Offices(ctx)
			if err != nil || len(groups) != len(test.groups) {
				t.Fatalf("isolations = %+v, %v", groups, err)
			}
			for _, group := range groups {
				if group.Members != len(test.groups[group.Name]) {
					t.Fatalf("unexpected count for %+v", group)
				}
			}
		})
	}
}

func TestUnscopedRelayClosesWhenFirstIsolationIsCreated(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenRelayStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	expires := time.Now().Add(time.Hour)
	for _, name := range []string{"alice", "bob"} {
		if err := store.Invite(ctx, "", name, expires); err != nil {
			t.Fatal(err)
		}
		if err := store.Join(ctx, name, RelayMember{ID: name, SigningKey: "key-" + name, Fingerprint: "cert-" + name}); err != nil {
			t.Fatal(err)
		}
		if err := store.PublishPeer(ctx, entity.RelayPeer{ID: name, Name: name, SigningKey: "key-" + name, EncryptionKey: "encryption-" + name}); err != nil {
			t.Fatal(err)
		}
	}
	directory, err := store.Peers(ctx, "alice")
	if err != nil || len(directory) != 1 || directory[0].ID != "bob" {
		t.Fatalf("unscoped directory = %+v, %v", directory, err)
	}
	mailbox := IsolatedRelayMailbox{Store: store}
	message := entity.Envelope{ID: "first", Sender: "alice", Recipient: "bob", ExpiresAt: expires}
	if err := mailbox.Put(ctx, message, "encrypted envelope", "digest"); err != nil {
		t.Fatal(err)
	}
	if err := store.Invite(ctx, "", "pending", expires); err != nil {
		t.Fatal(err)
	}
	if err := store.AddOffice(ctx, "team"); err != nil {
		t.Fatal(err)
	}
	if err := store.Invite(ctx, "", "new", expires); !errors.Is(err, ErrRelayOfficeRequired) {
		t.Fatalf("open invite = %v", err)
	}
	if err := store.Join(ctx, "pending", RelayMember{ID: "outsider", SigningKey: "unknown", Fingerprint: "unknown"}); !errors.Is(err, ErrRelayInvitationUnavailable) {
		t.Fatalf("old invite = %v", err)
	}
	if directory, err := store.Peers(ctx, "alice"); err != nil || len(directory) != 0 {
		t.Fatalf("isolation still reveals peers: %+v, %v", directory, err)
	}
	if messages, err := mailbox.Mailbox(ctx, "bob"); err != nil || len(messages) != 0 {
		t.Fatalf("isolation still reveals messages: %+v, %v", messages, err)
	}
}

func TestRemovingLastOfficeKeepsRelayClosed(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenRelayStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	ctx := t.Context()
	expires := time.Now().Add(time.Hour)
	if err := store.AddOffice(ctx, "studio"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alice", "bob"} {
		if err := store.Invite(ctx, "studio", id, expires); err != nil {
			t.Fatal(err)
		}
		if err := store.Join(ctx, id, RelayMember{ID: id, SigningKey: id, Fingerprint: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Invite(ctx, "studio", "unused", expires); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveOffice(ctx, "studio"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenRelayStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, active, err := store.Member(ctx, "alice"); err != nil || active {
		t.Fatalf("former office member is active: %v, %v", active, err)
	}
	if err := store.Invite(ctx, "", "open", expires); !errors.Is(err, ErrRelayOfficeRequired) {
		t.Fatalf("open enrollment after removing the last office: %v", err)
	}
	if err := store.AddOffice(ctx, "studio"); err != nil {
		t.Fatal(err)
	}
	if err := store.Join(ctx, "unused", RelayMember{ID: "charlie"}); !errors.Is(err, ErrRelayInvitationUnavailable) {
		t.Fatalf("invitation survived removal and re-creation: %v", err)
	}
}
