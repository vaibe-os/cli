package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/entity"
)

type Codec interface {
	Seal(entity.Envelope, entity.Message, string) (string, error)
	Verify(string, func(string) (string, bool)) (entity.Envelope, error)
	Open(entity.Envelope) (entity.Message, error)
}

type Store interface {
	Enqueue(context.Context, entity.MessageRecord) error
	Receive(context.Context, entity.MessageRecord, *entity.MessageRecord, *entity.MessageRef, string, string) error
	Transition(context.Context, entity.MessageRecord, string, string, *entity.MessageRecord) (string, error)
	Claim(context.Context, entity.MessageRef, string) error
	Message(context.Context, string, entity.MessageRef) (entity.MessageRecord, error)
	Due(context.Context, time.Time) ([]entity.MessageRecord, error)
	Attempt(context.Context, entity.MessageRecord, string, string, time.Time) error
	Expire(context.Context, time.Time) error
}

type PeerKeys struct {
	Signing    string
	Encryption string
}

type Service struct {
	ID       string
	Peers    map[string]PeerKeys
	Codec    Codec
	Store    Store
	Validate func(entity.MessageType, json.RawMessage) (bool, error)
}

func Digest(wire string) string {
	digest := sha256.Sum256([]byte(wire))
	return hex.EncodeToString(digest[:])
}

func (service Service) signingKey(id string) (string, bool) {
	peer, found := service.Peers[id]
	return peer.Signing, found
}

func (service Service) Send(ctx context.Context, recipient string, message entity.Message) (string, error) {
	record, err := service.PrepareSend(recipient, message)
	if err != nil {
		return "", err
	}
	return record.Envelope.ID, service.Store.Enqueue(ctx, record)
}

func (service Service) PrepareSend(recipient string, message entity.Message) (entity.MessageRecord, error) {
	if message.Question() || message.Answer() || message.ReplyTo != nil || message.Package == entity.ProtocolPackage {
		return entity.MessageRecord{}, errors.New("use message decide to send a reply; protocol message types are reserved")
	}
	if err := service.validateOutgoing(message); err != nil {
		return entity.MessageRecord{}, err
	}
	return service.outbound(recipient, message)
}

func (service Service) validateOutgoing(message entity.Message) error {
	known, err := service.Validate(message.MessageType, message.Payload)
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("message type %s/%s v%d is not installed", message.Package, message.Name, message.Version)
	}
	return nil
}

func (service Service) outbound(recipient string, message entity.Message) (entity.MessageRecord, error) {
	peer, found := service.Peers[recipient]
	if !found || recipient == service.ID {
		return entity.MessageRecord{}, errors.New("recipient is not a trusted peer")
	}
	envelope := entity.Envelope{
		Version: entity.EnvelopeVersion, ID: uuid.NewString(), Sender: service.ID, Recipient: recipient,
		ExpiresAt: time.Now().UTC().Truncate(time.Second).Add(entity.MessageTTL),
	}
	if message.Address != nil {
		envelope.Version = entity.TeamEnvelopeVersion
	}
	wire, err := service.Codec.Seal(envelope, message, peer.Encryption)
	if err != nil {
		return entity.MessageRecord{}, err
	}
	return entity.MessageRecord{
		Envelope: envelope, Wire: wire, Digest: Digest(wire), Type: message.MessageType, State: entity.Queued,
	}, nil
}

func (service Service) Receive(ctx context.Context, wire string, expected entity.MessageRef) error {
	envelope, err := service.Codec.Verify(wire, service.signingKey)
	if err != nil {
		return fmt.Errorf("%w: %v", entity.ErrInvalidMessage, err)
	}
	now := time.Now()
	if envelope.Recipient != service.ID || envelope.Sender != expected.Sender ||
		(expected.ID != "" && envelope.ID != expected.ID) || !envelope.ExpiresAt.After(now) ||
		envelope.ExpiresAt.After(now.Add(entity.MessageTTL+time.Minute)) {
		return fmt.Errorf("%w: unexpected address, ID, or expiry", entity.ErrInvalidMessage)
	}
	message, err := service.Codec.Open(envelope)
	if err != nil {
		return fmt.Errorf("%w: %v", entity.ErrInvalidMessage, err)
	}
	record := entity.MessageRecord{
		Envelope: envelope, Wire: wire, Digest: Digest(wire), Type: message.MessageType, State: entity.Delivered,
	}
	if message.Package == entity.ProtocolPackage {
		if message.Address != nil {
			return entity.ErrInvalidMessage
		}
		return service.receiveControl(ctx, record, message)
	}
	if (message.Question() || message.Answer()) && (message.ReplyTo == nil || message.Address != nil) {
		return entity.ErrInvalidMessage
	}
	if message.ReplyTo != nil {
		if message.ReplyTo.Sender != service.ID {
			return fmt.Errorf("%w: reply refers to a different instance", entity.ErrInvalidMessage)
		}
		original, err := service.Store.Message(ctx, "out", *message.ReplyTo)
		switch {
		case errors.Is(err, entity.ErrMessageNotFound):
			return fmt.Errorf("%w: reply refers to an unknown message", entity.ErrInvalidMessage)
		case err != nil:
			return err
		case original.Envelope.Recipient != envelope.Sender || !message.Matches(original.Type):
			return fmt.Errorf("%w: reply does not match the original recipient and package", entity.ErrInvalidMessage)
		}
	}
	record.Address, record.ReplyTo = message.Address, message.ReplyTo
	known, err := service.Validate(message.MessageType, message.Payload)
	if err != nil && !known {
		return err
	}
	kind, reason := entity.ReceiptType, ""
	switch {
	case !known:
		record.State = entity.AwaitingPackage
		return service.receiveApplication(ctx, record, nil)
	case err != nil:
		kind, reason = entity.RejectionType, "invalid-payload"
		record.State, record.Reason, record.Wire = entity.Rejected, reason, ""
	}
	response, err := service.control(envelope, kind, reason)
	if err != nil {
		return err
	}
	return service.receiveApplication(ctx, record, &response)
}

func (service Service) receiveApplication(ctx context.Context, record entity.MessageRecord, response *entity.MessageRecord) error {
	err := service.Store.Receive(ctx, record, response, nil, "", "")
	if !errors.Is(err, entity.ErrTeamRecipient) {
		return err
	}
	rejection, err := service.control(record.Envelope, entity.RejectionType, "recipient-unavailable")
	if err != nil {
		return err
	}
	record.State, record.Reason, record.Wire = entity.Rejected, "recipient-unavailable", ""
	return service.Store.Receive(ctx, record, &rejection, nil, "", "")
}

func (service Service) control(envelope entity.Envelope, kind, reason string) (entity.MessageRecord, error) {
	payload, err := json.Marshal(controlPayload{Reason: reason})
	if err != nil {
		return entity.MessageRecord{}, err
	}
	return service.outbound(envelope.Sender, entity.Message{
		MessageType: entity.MessageType{Package: entity.ProtocolPackage, Name: kind, Version: entity.TypeVersion},
		Payload:     payload, ReplyTo: &entity.MessageRef{Sender: envelope.Sender, ID: envelope.ID},
	})
}

type controlPayload struct {
	Reason string `json:"reason,omitempty"`
}

func (service Service) receiveControl(ctx context.Context, record entity.MessageRecord, message entity.Message) error {
	if message.Version != entity.TypeVersion || message.ReplyTo == nil || message.ReplyTo.Sender != service.ID {
		return fmt.Errorf("%w: invalid protocol response", entity.ErrInvalidMessage)
	}
	var payload controlPayload
	if err := json.Unmarshal(message.Payload, &payload); err != nil || string(message.Payload) == "null" {
		return fmt.Errorf("%w: invalid protocol payload", entity.ErrInvalidMessage)
	}
	var state string
	switch message.Name {
	case entity.ReceiptType:
		if payload.Reason != "" {
			return entity.ErrInvalidMessage
		}
		state = entity.Delivered
	case entity.RejectionType:
		if payload.Reason != "invalid-payload" && payload.Reason != "package-declined" && payload.Reason != "recipient-unavailable" {
			return entity.ErrInvalidMessage
		}
		state = entity.Rejected
	default:
		return fmt.Errorf("%w: unknown protocol message", entity.ErrInvalidMessage)
	}
	record.Wire = ""
	return service.Store.Receive(ctx, record, nil, message.ReplyTo, state, payload.Reason)
}

func (service Service) View(record entity.MessageRecord) (entity.Message, error) {
	if record.Wire == "" {
		return entity.Message{}, errors.New("message has no retained payload")
	}
	envelope, err := service.Codec.Verify(record.Wire, service.signingKey)
	if err != nil {
		return entity.Message{}, err
	}
	return service.Codec.Open(envelope)
}

func (service Service) ResolvePackage(ctx context.Context, ref entity.MessageRef, decline bool) (string, error) {
	record, err := service.Store.Message(ctx, "in", ref)
	if err != nil {
		return "", err
	}
	if decline && record.State == entity.Rejected {
		return record.ResultID, nil
	}
	if !decline && record.State == entity.Delivered {
		return record.ResultID, nil
	}
	if record.State != entity.AwaitingPackage || !record.Envelope.ExpiresAt.After(time.Now()) {
		return "", errors.New("message is no longer awaiting a package")
	}
	state, kind, reason := entity.Delivered, entity.ReceiptType, ""
	if decline {
		state, kind, reason = entity.Rejected, entity.RejectionType, "package-declined"
	} else {
		message, err := service.View(record)
		if err != nil {
			return "", err
		}
		record.ReplyTo = message.ReplyTo
		known, err := service.Validate(message.MessageType, message.Payload)
		if err != nil && !known {
			return "", err
		}
		if !known {
			return "", fmt.Errorf("message type %s/%s v%d is still unavailable", record.Type.Package, record.Type.Name, record.Type.Version)
		}
		if err != nil {
			state, kind, reason = entity.Rejected, entity.RejectionType, "invalid-payload"
		}
	}
	response, err := service.control(record.Envelope, kind, reason)
	if err != nil {
		return "", err
	}
	return service.Store.Transition(ctx, record, state, reason, &response)
}

func (service Service) Reply(ctx context.Context, ref entity.MessageRef, message entity.Message) (string, error) {
	record, err := service.Store.Message(ctx, "in", ref)
	if err != nil {
		return "", err
	}
	if record.State == entity.Processed {
		return record.ResultID, nil
	}
	response, err := service.PrepareReply(record, message)
	if err != nil {
		return "", err
	}
	return service.Store.Transition(ctx, record, entity.Processed, "", &response)
}

func (service Service) PrepareReply(record entity.MessageRecord, message entity.Message) (entity.MessageRecord, error) {
	if message.Question() {
		return entity.MessageRecord{}, errors.New("only the mailbox can ask an intermediate question")
	}
	return service.prepareResponse(record, message)
}
func (service Service) PrepareQuestion(record entity.MessageRecord, text json.RawMessage) (entity.MessageRecord, error) {
	return service.prepareResponse(record, entity.Message{MessageType: entity.MessageType{Package: record.Type.Package, Name: record.Type.Name + ".question", Version: 1}, Payload: text})
}
func (service Service) prepareResponse(record entity.MessageRecord, message entity.Message) (entity.MessageRecord, error) {
	if (record.State != entity.Delivered && record.State != entity.Reviewing) ||
		message.Package != record.Type.Package || message.Package == entity.ProtocolPackage ||
		message.Address != nil || message.ReplyTo != nil {
		return entity.MessageRecord{}, errors.New("reply requires a delivered message and a registered type from the same package")
	}
	original, err := service.View(record)
	if err != nil {
		return entity.MessageRecord{}, err
	}
	if (original.ReplyTo != nil && !original.Question()) || !message.Matches(original.MessageType) {
		return entity.MessageRecord{}, errors.New("message is already a reply")
	}
	if err := service.validateOutgoing(message); err != nil {
		return entity.MessageRecord{}, err
	}
	message.ReplyTo = &entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}
	return service.outbound(record.Envelope.Sender, message)
}

func (service Service) Claim(ctx context.Context, ref entity.MessageRef, project string) error {
	record, err := service.Store.Message(ctx, "in", ref)
	if err != nil {
		return err
	}
	if record.State != entity.Delivered {
		return errors.New("only an unclaimed delivered message can be claimed")
	}
	message, err := service.View(record)
	if err != nil {
		return err
	}
	if message.ReplyTo != nil && !message.Question() {
		return errors.New("a reply cannot be claimed")
	}
	return service.Store.Claim(ctx, entity.MessageRef{Sender: record.Envelope.Sender, ID: record.Envelope.ID}, project)
}

type MailboxItem struct {
	entity.MessageRef
	Wire string `json:"envelope"`
}

type Transport interface {
	Push(context.Context, string, string) (bool, error)
	Pull(context.Context) ([]MailboxItem, error)
	Acknowledge(context.Context, entity.MessageRef) error
}

func (service Service) Sync(ctx context.Context, transport Transport) error {
	now := time.Now()
	if err := service.Store.Expire(ctx, now); err != nil {
		return err
	}
	batch, pullErr := transport.Pull(ctx)
	var failures []error
	if pullErr != nil {
		failures = append(failures, pullErr)
	}
	for _, item := range batch {
		err := service.Receive(ctx, item.Wire, item.MessageRef)
		if err != nil && !errors.Is(err, entity.ErrInvalidMessage) && !errors.Is(err, entity.ErrMessageConflict) {
			failures = append(failures, fmt.Errorf("receive %s: %w", item.ID, err))
			continue
		}
		if err := transport.Acknowledge(ctx, item.MessageRef); err != nil {
			failures = append(failures, fmt.Errorf("acknowledge %s: %w", item.ID, err))
		}
	}

	records, err := service.Store.Due(ctx, now)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, record := range records {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		relayed, err := transport.Push(ctx, record.Envelope.Recipient, record.Wire)
		state, reason := record.State, ""
		wait := time.Duration(1<<min(record.Attempts, 8)) * 5 * time.Second
		switch {
		case err != nil:
			reason = err.Error()
			failures = append(failures, fmt.Errorf("send %s: %w", record.Envelope.ID, err))
			if errors.Is(err, entity.ErrMessageConflict) || errors.Is(err, entity.ErrInvalidMessage) {
				state = entity.Rejected
			}
		case record.Type.Package == entity.ProtocolPackage:
			state = entity.Sent
		case relayed:
			state = entity.Relayed
			wait = time.Minute
		default:
			wait = time.Minute
		}
		if err := service.Store.Attempt(ctx, record, state, strings.TrimSpace(reason), time.Now().Add(wait)); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
