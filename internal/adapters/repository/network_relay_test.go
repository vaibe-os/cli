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
