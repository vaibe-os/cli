package main

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestTeamServerInboxAddresses(t *testing.T) {
	f := newTeamRelayFixture(t)
	enroll := func(server, name string) (string, string) {
		dir := f.clone(server)
		joined := f.run(dir, "network", "join", f.run(server, "team", "invite", name))
		return dir, f.field(joined, "member_id")
	}
	alice, _ := enroll(f.a, "Alice")
	bob, bobID := enroll(f.b, "Bob")
	carol, carolID := enroll(f.b, "Carol")
	f.run(f.b, "team", "publish", bobID)
	f.run(f.b, "message", "sync")
	f.run(f.a, "message", "sync")

	idA := f.field(f.run(f.a, "network", "status"), "id")
	idB := f.field(f.run(f.b, "network", "status"), "id")
	send := func(visibility string) string {
		writeTeamFile(t, alice, "request.json", `{"prompt":"`+visibility+`"}`)
		args := []string{"message", "send", "--package", "core", "--type", "agent.prompt", "--file", "request.json"}
		if visibility != entity.TeamGeneral {
			args = append(args, "--visibility", visibility, "--member", bobID)
		}
		return f.field(f.run(alice, append(args, idB)...), "message_id")
	}
	general := send(entity.TeamGeneral)
	assigned := send(entity.TeamAssigned)
	private := send(entity.TeamPrivate)
	f.run(f.a, "message", "sync")
	f.run(f.b, "message", "sync")
	lease := f.field(f.run(bob, "message", "claim", "--sender", idA, private), "lease")

	type view struct {
		ID      string            `json:"message_id"`
		Address map[string]string `json:"team_address"`
		Payload json.RawMessage   `json:"payload"`
	}
	decode := func(raw string, dst any) {
		t.Helper()
		for _, forbidden := range []string{lease, `"lease"`, `"secret"`, `"device_id"`, `"token"`, `"wire"`, `"digest"`} {
			if strings.Contains(raw, forbidden) {
				t.Fatal("mailbox output exposed internal credentials or transport data")
			}
		}
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			t.Fatal(err)
		}
	}
	checkServer := func(assignee string) {
		t.Helper()
		want := map[string]map[string]string{
			general:  {"visibility": entity.TeamGeneral},
			assigned: {"visibility": entity.TeamAssigned, "member_id": assignee},
			private:  {"visibility": entity.TeamPrivate, "member_id": bobID},
		}
		var inbox []view
		decode(f.run(f.b, "message", "inbox"), &inbox)
		for _, row := range inbox {
			address, ok := want[row.ID]
			if !ok || !maps.Equal(row.Address, address) || row.Payload != nil {
				t.Fatal("unexpected inbox address, duplicate message or exposed payload")
			}
			var shown view
			decode(f.run(f.b, "message", "show", "--sender", idA, row.ID), &shown)
			if shown.ID != row.ID || !maps.Equal(shown.Address, address) {
				t.Fatal("message show did not report the current mailbox address")
			}
			delete(want, row.ID)
		}
		if len(want) != 0 {
			t.Fatal("server inbox omitted a message")
		}
	}

	checkServer(bobID)
	f.run(f.b, "message", "assign", "--sender", idA, "--member", carolID, assigned)
	if _, err := f.execute(f.b, "message", "assign", "--sender", idA, "--member", carolID, private); err == nil {
		t.Fatal("a private message was reassigned")
	}
	checkServer(carolID)

	var recipient view
	decode(f.run(bob, "message", "show", "--sender", idA, private), &recipient)
	if recipient.Address["visibility"] != entity.TeamPrivate || recipient.Address["member_id"] != bobID || recipient.Payload == nil {
		t.Fatal("original recipient lost access to the private message")
	}
	visible := f.run(carol, "message", "inbox")
	if strings.Contains(visible, private) || !strings.Contains(visible, general) || !strings.Contains(visible, assigned) {
		t.Fatal("second device saw the wrong subset of messages")
	}
	out, err := f.execute(carol, "message", "show", "--sender", idA, private)
	if err == nil || !strings.Contains(err.Error(), entity.ErrMessageNotFound.Error()) || out != "" {
		t.Fatal("another member could detect or read the private message")
	}
}
