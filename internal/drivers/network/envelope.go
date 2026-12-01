package network

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
	"github.com/google/uuid"

	"vaibe-os/cli/internal/entity"
)

const protectedHeader = `{"alg":"Ed25519"}`

var encoding = base64.RawURLEncoding

type Identity struct {
	ID               string `json:"id" yaml:"id"`
	SigningSeed      []byte `json:"signing_seed" yaml:"signing_seed"`
	EncryptionSecret string `json:"encryption_secret" yaml:"encryption_secret"`
}

func NewIdentity() (Identity, error) {
	_, signing, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	key, err := age.GenerateX25519Identity()
	if err != nil {
		return Identity{}, err
	}
	return Identity{ID: uuid.NewString(), SigningSeed: signing.Seed(), EncryptionSecret: key.String()}, nil
}

func (identity Identity) PublicKeys() (string, string, error) {
	if len(identity.SigningSeed) != ed25519.SeedSize || !ValidID(identity.ID) {
		return "", "", errors.New("invalid local signing identity")
	}
	key, err := age.ParseX25519Identity(identity.EncryptionSecret)
	if err != nil {
		return "", "", err
	}
	sign := ed25519.NewKeyFromSeed(identity.SigningSeed).Public().(ed25519.PublicKey)
	return encoding.EncodeToString(sign), key.Recipient().String(), nil
}

func ValidateKeys(signing, encryption string) error {
	_, err := signingKey(signing)
	_, ageErr := age.ParseX25519Recipient(encryption)
	return errors.Join(err, ageErr)
}

func ValidateSigningKey(value string) error {
	_, err := signingKey(value)
	return err
}

func signingKey(key string) (ed25519.PublicKey, error) {
	data, err := encoding.DecodeString(key)
	if err != nil || len(data) != ed25519.PublicKeySize {
		return nil, errors.New("invalid Ed25519 public key")
	}
	return ed25519.PublicKey(data), nil
}

func ValidID(id string) bool {
	value, err := uuid.Parse(id)
	return err == nil && value.Version() == 4 && value.Variant() == uuid.RFC4122 && value.String() == id
}

func (identity Identity) Seal(envelope entity.Envelope, message entity.Message, encryptionKey string) (string, error) {
	if len(identity.SigningSeed) != ed25519.SeedSize || envelope.Sender != identity.ID {
		return "", errors.New("invalid local signing identity")
	}
	key, err := age.ParseX25519Recipient(encryptionKey)
	if err != nil {
		return "", err
	}
	var cipher bytes.Buffer
	writer, err := age.Encrypt(&cipher, key)
	if err != nil {
		return "", err
	}
	if err := json.NewEncoder(writer).Encode(message); err != nil {
		writer.Close()
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	envelope.Ciphertext = cipher.Bytes()
	data, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	signed := encoding.EncodeToString([]byte(protectedHeader)) + "." + encoding.EncodeToString(data)
	signature := ed25519.Sign(ed25519.NewKeyFromSeed(identity.SigningSeed), []byte(signed))
	wire := signed + "." + encoding.EncodeToString(signature)
	if len(wire) > entity.MessageLimit {
		return "", errors.New("message exceeds the 256 KiB envelope limit")
	}
	return wire, nil
}

func Verify(wire string, keyFor func(string) (string, bool)) (entity.Envelope, error) {
	var envelope entity.Envelope
	if len(wire) > entity.MessageLimit {
		return envelope, errors.New("envelope exceeds the size limit")
	}
	parts := strings.SplitN(wire, ".", 4)
	if len(parts) != 3 || parts[0] != encoding.EncodeToString([]byte(protectedHeader)) {
		return envelope, errors.New("invalid JWS header")
	}
	data, err := encoding.DecodeString(parts[1])
	if err != nil {
		return envelope, errors.New("invalid JWS payload")
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return envelope, errors.New("invalid envelope")
	}
	if (envelope.Version != entity.EnvelopeVersion && envelope.Version != entity.TeamEnvelopeVersion) || !ValidID(envelope.ID) || !ValidID(envelope.Sender) || !ValidID(envelope.Recipient) ||
		envelope.Sender == envelope.Recipient || envelope.ExpiresAt.IsZero() || len(envelope.Ciphertext) == 0 {
		return envelope, errors.New("invalid envelope metadata")
	}
	value, ok := keyFor(envelope.Sender)
	if !ok {
		return envelope, errors.New("unknown sender")
	}
	key, err := signingKey(value)
	if err != nil {
		return envelope, err
	}
	signature, err := encoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), signature) {
		return envelope, errors.New("invalid envelope signature")
	}
	return envelope, nil
}

func (Identity) Verify(wire string, keyFor func(string) (string, bool)) (entity.Envelope, error) {
	return Verify(wire, keyFor)
}

func (identity Identity) Open(envelope entity.Envelope) (entity.Message, error) {
	var message entity.Message
	if envelope.Recipient != identity.ID {
		return message, errors.New("envelope has a different recipient")
	}
	key, err := age.ParseX25519Identity(identity.EncryptionSecret)
	if err != nil {
		return message, err
	}
	reader, err := age.Decrypt(bytes.NewReader(envelope.Ciphertext), key)
	if err != nil {
		return message, fmt.Errorf("decrypt message: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(reader, entity.MessageLimit+1))
	if err != nil {
		return message, err
	}
	if len(data) > entity.MessageLimit {
		return message, errors.New("message exceeds the plaintext size limit")
	}
	if err := json.Unmarshal(data, &message); err != nil {
		return message, errors.New("invalid message body")
	}
	if !message.MessageType.Valid() || len(message.Payload) == 0 {
		return message, errors.New("invalid message type or missing payload")
	}
	if (message.Address != nil) != (envelope.Version == entity.TeamEnvelopeVersion) {
		return message, errors.New("team address requires a team envelope")
	}
	if message.ReplyTo != nil && (!ValidID(message.ReplyTo.ID) || !ValidID(message.ReplyTo.Sender)) {
		return message, errors.New("invalid reply reference")
	}
	return message, nil
}
