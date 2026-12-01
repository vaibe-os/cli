package network

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/entity"
)

func TestEnvelopeAuthenticatesSenderAndEncryptsForRecipient(t *testing.T) {
	sender, recipient, third := identityForTest(t), identityForTest(t), identityForTest(t)
	signing, _, err := sender.PublicKeys()
	if err != nil {
		t.Fatal(err)
	}
	_, encryption, err := recipient.PublicKeys()
	if err != nil {
		t.Fatal(err)
	}
	message := entity.Message{
		MessageType: entity.MessageType{Package: "project-manager", Name: "task.proposal", Version: 1},
		Payload:     json.RawMessage(`{"title":"confidential"}`),
	}
	header := entity.Envelope{Version: 1, ID: uuid.NewString(), Sender: sender.ID, Recipient: recipient.ID, ExpiresAt: time.Now().Add(time.Hour)}
	wire, err := sender.Seal(header, message, encryption)
	if err != nil {
		t.Fatal(err)
	}
	keys := func(id string) (string, bool) { return signing, id == sender.ID }
	packet, err := Verify(wire, keys)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(packet.Ciphertext), "confidential") || strings.Contains(string(packet.Ciphertext), "task.proposal") {
		t.Fatal("wire ciphertext contains application data")
	}
	if _, err := third.Open(packet); err == nil {
		t.Error("third party decrypted the message")
	}
	got, err := recipient.Open(packet)
	if err != nil || got.MessageType != message.MessageType || string(got.Payload) != string(message.Payload) {
		t.Fatalf("Open = %+v, %v", got, err)
	}
	parts := strings.Split(wire, ".")
	raw, err := encoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	parts[1] = encoding.EncodeToString([]byte(strings.Replace(string(raw), recipient.ID, third.ID, 1)))
	if _, err := Verify(strings.Join(parts, "."), keys); err == nil {
		t.Error("accepted a modified recipient")
	}
	if _, err := Verify(wire, func(string) (string, bool) { return "", false }); err == nil {
		t.Error("accepted an unknown sender")
	}
}

func identityForTest(t *testing.T) Identity {
	t.Helper()
	identity, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return identity
}
