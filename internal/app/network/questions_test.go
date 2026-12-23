package network

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

func TestTeamQuestionsRelay(t *testing.T) {
	ctx := t.Context()
	fixture := newNetworkFixture(t, 2, true)
	sender, receiver := fixture.nodes[0], fixture.nodes[1]
	enroll := func(n *networkNode) entity.TeamDevice {
		must(t, n.store.EnableTeam(ctx))
		id := uuid.NewString()
		must(t, n.store.TeamInvite(ctx, entity.TeamMember{ID: id, Name: id}, id, time.Now().Add(time.Hour)))
		a, e := n.store.TeamEnroll(ctx, id, uuid.NewString(), uuid.NewString(), time.Now())
		must(t, e)
		must(t, n.store.TeamPublish(ctx, id, true))
		n.service.Validate = func(k entity.MessageType, b json.RawMessage) (bool, error) { return true, nil }
		return a
	}
	author, other, owner := enroll(sender), enroll(sender), enroll(receiver)
	must(t, sender.store.TeamPublish(ctx, author.MemberID, false))
	task := proposal(strings.Repeat("Требования ", 24000))
	task.Version = 2
	task.Address = &entity.TeamAddress{Visibility: entity.TeamAssigned, MemberID: owner.MemberID}
	id, e := sender.service.SubmitTeamMessage(ctx, sender.store, author, usecase.TeamSubmission{Recipient: receiver.identity.ID, OperationID: uuid.NewString(), Message: task}, entity.MessageRecord{}, func(string, *entity.TeamAddress) error { return nil })
	must(t, e)
	syncNode(t, sender)
	syncNode(t, receiver)
	syncNode(t, sender)
	root := entity.MessageRef{Sender: sender.identity.ID, ID: id}
	d := Discussion{&runtime{service: receiver.service, store: receiver.store}, root, owner.MemberID}
	for _, note := range []int{1, 2} {
		q, e := d.Ask(ctx, note, 2, "Какой адрес?")
		must(t, e)
		again, e := d.Ask(ctx, note, 2, "Повтор")
		must(t, e)
		if again != q {
			t.Fatal("duplicate question")
		}
	}
	syncNode(t, receiver)
	syncNode(t, sender)
	syncNode(t, receiver)
	if items, e := sender.store.TeamList(ctx, "in", other); e != nil || len(items) != 0 {
		t.Fatal("question disclosed to another member")
	}
	qs, e := d.List(ctx)
	must(t, e)
	if len(qs) != 2 {
		t.Fatal(qs)
	}
	for _, q := range qs {
		ref := entity.MessageRef{Sender: receiver.identity.ID, ID: q.ID}
		mail, e := sender.store.TeamMessage(ctx, "in", author, ref)
		must(t, e)
		msg, e := sender.service.View(mail.Record)
		must(t, e)
		if msg.ReplyTo == nil || *msg.ReplyTo != root || !msg.Question() {
			t.Fatal(msg)
		}
		a := runtime{store: sender.store, service: sender.service}
		claimed, e := a.teamAction(ctx, author, teamRequest{Action: "claim", Ref: ref})
		must(t, e)
		mail, e = sender.store.TeamMessage(ctx, "in", author, ref)
		must(t, e)
		answer := entity.Message{MessageType: entity.MessageType{Package: task.Package, Name: "task.proposal.answer", Version: 1}, Payload: json.RawMessage(`{"text":"/medicine/"}`)}
		_, e = a.teamAction(ctx, author, teamRequest{Action: "reply", Ref: ref, Message: &answer, Lease: claimed.(teamMessageView).Lease})
		must(t, e)
	}
	syncNode(t, sender)
	syncNode(t, receiver)
	syncNode(t, sender)
	qs, e = d.List(ctx)
	must(t, e)
	if lookup(t, receiver, "in", root).State != entity.Delivered {
		t.Fatal("premature decision")
	}
	if _, e := receiver.service.Reply(ctx, root, entity.Message{MessageType: resultType, Payload: json.RawMessage(`{"decision":"rejected"}`)}); e == nil {
		t.Fatal("premature final decision")
	}
	for _, q := range qs {
		text, e := d.Answer(ctx, q)
		must(t, e)
		if text != "/medicine/" {
			t.Fatal("lost answer")
		}
		must(t, d.Mark(ctx, q))
	}
	must(t, receiver.service.Claim(ctx, root, "Site"))
	_, e = receiver.service.Reply(ctx, root, entity.Message{MessageType: resultType, Payload: json.RawMessage(`{"decision":"rejected"}`)})
	must(t, e)
	if _, e = d.Ask(ctx, 3, 2, "late"); e == nil {
		t.Fatal("question after decision")
	}
	syncNode(t, receiver)
	syncNode(t, sender)
}
