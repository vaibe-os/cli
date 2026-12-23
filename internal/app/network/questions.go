package network

import (
	"context"
	"encoding/json"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/entity"
)

// Discussion binds a server operation to one local delivery and assignment.
type Discussion struct {
	instance *runtime
	ref      entity.MessageRef
	member   string
}

func OpenDiscussion(root, instance string, ref entity.MessageRef, member string) (*Discussion, error) {
	r, e := openRuntimeAt(root)
	if e != nil {
		return nil, e
	}
	if r.service.ID != instance {
		r.store.Close()
		return nil, entity.ErrTeamConflict
	}
	return &Discussion{r, ref, member}, nil
}

func (d *Discussion) Close() { d.instance.store.Close() }

func (d *Discussion) Ask(ctx context.Context, note, assignee int, text string) (string, error) {
	r := d.instance
	record, e := r.store.Message(ctx, "in", d.ref)
	if e != nil {
		return "", e
	}
	payload, e := json.Marshal(map[string]string{"text": text})
	if e != nil {
		return "", e
	}
	out, e := r.service.PrepareQuestion(record, payload)
	if e != nil {
		return "", e
	}
	return r.store.QueueQuestion(ctx, d.ref, d.member, note, assignee, out)
}

func (d *Discussion) List(ctx context.Context) ([]repository.Question, error) {
	return d.instance.store.Questions(ctx, d.ref)
}

func (d *Discussion) Answer(ctx context.Context, q repository.Question) (string, error) {
	r := d.instance
	record, e := r.store.Message(ctx, "in", entity.MessageRef{Sender: d.ref.Sender, ID: q.Answer})
	if e != nil {
		return "", e
	}
	msg, e := r.service.View(record)
	var payload struct {
		Text string `json:"text"`
	}
	if e != nil || !msg.Answer() || msg.ReplyTo == nil || msg.ReplyTo.ID != q.ID || msg.ReplyTo.Sender != r.service.ID || json.Unmarshal(msg.Payload, &payload) != nil || payload.Text == "" {
		return "", entity.ErrInvalidMessage
	}
	return payload.Text, nil
}

func (d *Discussion) Mark(ctx context.Context, q repository.Question) error {
	return d.instance.store.MarkAnswer(ctx, q)
}
