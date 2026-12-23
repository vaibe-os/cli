package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"vaibe-os/cli/internal/entity"
)

func enrollTeamTestDevice(t *testing.T, store *NetworkStore, member, device string) entity.TeamDevice {
	t.Helper()
	ctx := t.Context()
	if err := store.TeamInvite(ctx, entity.TeamMember{ID: member, Name: member}, device+"-invite", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	actor, err := store.TeamEnroll(ctx, device+"-invite", device, device+"-secret", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return actor
}

func teamTestMessage(id string, address *entity.TeamAddress) entity.MessageRecord {
	return entity.MessageRecord{
		Envelope: entity.Envelope{Sender: "external", ID: id, Recipient: "team", ExpiresAt: time.Now().Add(time.Hour)},
		Type:     entity.MessageType{Package: "core", Name: "agent.prompt", Version: 1},
		Address:  address,
		State:    entity.Delivered,
		Digest:   id,
	}
}

func TestTeamClaimsAreAtomicAcrossStoreConnections(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenNetworkStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	other, err := OpenNetworkStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ctx := t.Context()
	if err := store.EnableTeam(ctx); err != nil {
		t.Fatal(err)
	}
	a := enrollTeamTestDevice(t, store, "alice", "alice-laptop")
	b := enrollTeamTestDevice(t, store, "bob", "bob-laptop")
	record := teamTestMessage("general", nil)
	if err := store.Receive(ctx, record, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	ref := entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}
	start := make(chan struct{})
	results := make(chan error, 2)
	var group sync.WaitGroup
	group.Add(2)
	for _, client := range []struct {
		store *NetworkStore
		actor entity.TeamDevice
	}{{store, a}, {other, b}} {
		go func() {
			defer group.Done()
			<-start
			_, _, err := client.store.TeamLease(ctx, client.actor, ref, "claim", "", client.actor.ID+"-fence", "", time.Now())
			results <- err
		}()
	}
	close(start)
	group.Wait()
	close(results)
	successes := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, entity.ErrTeamConflict):
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful claims = %d, want one", successes)
	}
}

func TestTeamPrivateMessageAndReplyStayScoped(t *testing.T) {
	store, err := OpenNetworkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	a := enrollTeamTestDevice(t, store, "alice", "alice-laptop")
	b := enrollTeamTestDevice(t, store, "bob", "bob-laptop")
	if err := store.TeamPublish(ctx, a.MemberID, true); err != nil {
		t.Fatal(err)
	}
	if err := store.TeamAdmin(ctx, b.MemberID, true); err != nil {
		t.Fatal(err)
	}
	old := teamTestMessage("before-team", nil)
	if err := store.Receive(ctx, old, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := store.EnableTeam(ctx); err != nil {
		t.Fatal(err)
	}
	record := teamTestMessage("private", &entity.TeamAddress{Visibility: entity.TeamPrivate, MemberID: a.MemberID})
	ref := entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}
	if err := store.Receive(ctx, record, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.TeamList(ctx, "in", a); err != nil || len(rows) != 1 {
		t.Fatalf("owner inbox includes old local rows: %+v, %v", rows, err)
	}
	expectHidden := func(ctx context.Context, direction string, actor entity.TeamDevice, ref entity.MessageRef) {
		t.Helper()
		if _, err := store.TeamMessage(ctx, direction, actor, ref); !errors.Is(err, entity.ErrMessageNotFound) {
			t.Fatalf("expected hidden message, got %v", err)
		}
	}
	expectHidden(ctx, "in", b, ref)
	if err := store.TeamAssign(ctx, b, ref, b.MemberID); !errors.Is(err, entity.ErrMessageNotFound) {
		t.Fatalf("admin can detect private message: %v", err)
	}
	if _, _, err := store.TeamLease(ctx, a, ref, "claim", "", "alice-fence", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.TeamLease(ctx, a, ref, "claim", "", "another-session", "", time.Now()); !errors.Is(err, entity.ErrTeamConflict) {
		t.Fatalf("second review on the same device acquired a lease: %v", err)
	}
	answer := teamTestMessage("reply", nil)
	answer.Envelope.Sender, answer.Envelope.Recipient, answer.State = "team", "external", entity.Queued
	for range 2 {
		id, err := store.TeamQueue(ctx, a, "reply:alice-fence", "approved", ref, "alice-fence", answer)
		if err != nil || id != "reply" {
			t.Fatalf("queue = %q, %v", id, err)
		}
	}
	expectHidden(ctx, "out", b, entity.MessageRef{Sender: "team", ID: "reply"})
	if err := store.TeamRevoke(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	expectHidden(ctx, "in", b, ref)
	if _, err := store.TeamAuthenticate(ctx, a.ID, a.ID+"-secret"); !errors.Is(err, entity.ErrTeamAccess) {
		t.Fatalf("revoked device authenticated: %v", err)
	}
	if _, err := store.TeamQueue(ctx, a, "reply:alice-fence", "approved", ref, "alice-fence", answer); !errors.Is(err, entity.ErrTeamAccess) {
		t.Fatalf("revoked device retried reply: %v", err)
	}
}

func TestServerInboxKeepsLocalAndTeamAddressesSeparate(t *testing.T) {
	ctx := t.Context()
	store, err := OpenNetworkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	receive := func(sender string) {
		t.Helper()
		record := teamTestMessage("same-id", nil)
		record.Envelope.Sender = sender
		record.Wire = "payload"
		if err := store.Receive(ctx, record, nil, nil, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	receive("legacy")
	if err := store.EnableTeam(ctx); err != nil {
		t.Fatal(err)
	}
	receive("team")
	member := enrollTeamTestDevice(t, store, "alice", "laptop")
	ref := entity.MessageRef{Sender: "team", ID: "same-id"}
	if err := store.TeamAssign(ctx, entity.TeamDevice{}, ref, member.MemberID); err != nil {
		t.Fatal(err)
	}
	want := entity.TeamAddress{Visibility: entity.TeamAssigned, MemberID: member.MemberID}
	records, err := store.List(ctx, "in")
	if err != nil || len(records) != 2 {
		t.Fatalf("inbox size=%d, error=%v", len(records), err)
	}
	if records[0].Address == nil || *records[0].Address != want || records[1].Address != nil || records[0].Wire != "" || records[1].Wire != "" {
		t.Fatal("incorrect routing or body exposed in inbox")
	}
	if _, err := store.Message(ctx, "in", entity.MessageRef{ID: ref.ID}); err == nil {
		t.Fatal("expected ambiguous message ID")
	}
	for _, row := range records {
		message, err := store.Message(ctx, "in", entity.MessageRef{Sender: row.Envelope.Sender, ID: ref.ID})
		if err != nil || message.Wire != "payload" || (row.Address == nil) != (message.Address == nil) || (row.Address != nil && *row.Address != *message.Address) {
			t.Fatalf("show differs from list for %s: %v", row.Envelope.Sender, err)
		}
	}
	out := teamTestMessage(ref.ID, nil)
	out.Envelope.Sender = ref.Sender
	if err := store.Enqueue(ctx, out); err != nil {
		t.Fatal(err)
	}
	outbox, err := store.List(ctx, "out")
	if err != nil || len(outbox) != 1 || outbox[0].Address != nil {
		t.Fatalf("inbox address leaked to outbox: %v", err)
	}
}

func TestExpiredReviewerReclaimsOriginalProject(t *testing.T) {
	store, err := OpenNetworkStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if err := store.EnableTeam(ctx); err != nil {
		t.Fatal(err)
	}
	actor := enrollTeamTestDevice(t, store, "alice", "laptop")
	record := teamTestMessage("proposal", nil)
	if err := store.Receive(ctx, record, nil, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	ref := entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}
	now := time.Now()
	if _, _, err := store.TeamLease(ctx, actor, ref, "claim", "", "old", "site", now); err != nil {
		t.Fatal(err)
	}
	later := now.Add(entity.TeamLeaseTTL + time.Second)
	if _, _, err := store.TeamLease(ctx, actor, ref, "renew", "old", "", "", later); !errors.Is(err, entity.ErrTeamConflict) {
		t.Fatalf("expired renewal: %v", err)
	}
	mail, _, err := store.TeamLease(ctx, actor, ref, "claim", "", "fresh", "", later)
	if err != nil || mail.Record.Project != "site" {
		t.Fatalf("project=%q err=%v", mail.Record.Project, err)
	}
	if _, _, err := store.TeamLease(ctx, actor, ref, "release", "old", "", "", later); !errors.Is(err, entity.ErrTeamConflict) {
		t.Fatalf("stale release: %v", err)
	}
}
