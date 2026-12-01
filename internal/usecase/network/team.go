package network

import (
	"context"
	"encoding/json"

	"vaibe-os/cli/internal/entity"
)

type TeamQueueStore interface {
	TeamQueued(ctx context.Context, actor entity.TeamDevice, key, digest string) (string, error)
	TeamQueue(ctx context.Context, actor entity.TeamDevice, key, digest string, ref entity.MessageRef,
		lease string, outgoing entity.MessageRecord) (string, error)
}

type TeamSubmission struct {
	Recipient   string
	OperationID string
	Ref         entity.MessageRef
	Lease       string
	Message     entity.Message
}

func (service Service) SubmitTeamMessage(ctx context.Context, store TeamQueueStore, actor entity.TeamDevice, submission TeamSubmission,
	inbound entity.MessageRecord, validateAddress func(string, *entity.TeamAddress) error) (string, error) {
	data, err := json.Marshal(submission)
	if err != nil {
		return "", err
	}
	key := "send:" + submission.OperationID
	if submission.Ref.ID != "" {
		key = "reply:" + submission.Lease
	}
	digest := Digest(string(data))
	id, err := store.TeamQueued(ctx, actor, key, digest)
	if err != nil || id != "" {
		return id, err
	}
	var outgoing entity.MessageRecord
	if submission.Ref.ID == "" {
		if err := validateAddress(submission.Recipient, submission.Message.Address); err != nil {
			return "", err
		}
		outgoing, err = service.PrepareSend(submission.Recipient, submission.Message)
	} else {
		if inbound.State == entity.Processed {
			return "", entity.ErrTeamConflict
		}
		outgoing, err = service.PrepareReply(inbound, submission.Message)
	}
	if err != nil {
		return "", err
	}
	return store.TeamQueue(ctx, actor, key, digest, submission.Ref, submission.Lease, outgoing)
}
