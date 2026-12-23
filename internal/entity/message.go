package entity

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

var (
	ErrMessageNotFound = errors.New("message not found")
	ErrMessageConflict = errors.New("message ID already exists with different content")
	ErrInvalidMessage  = errors.New("invalid network message")
	ErrTeamRecipient   = errors.New("recipient unavailable")
	ErrTeamAccess      = errors.New("team access denied")
	ErrTeamConflict    = errors.New("team mailbox state changed or lease is unavailable")
	ErrMailboxFull     = errors.New("recipient mailbox is full")
)

const (
	MessageLimit        = 16 << 20
	MessageTTL          = 7 * 24 * time.Hour
	EnvelopeVersion     = 1
	TeamEnvelopeVersion = 2
	ProtocolPackage     = "vaibe"
	ReceiptType         = "delivery.receipt"
	RejectionType       = "message.rejected"
	TypeVersion         = 1

	Queued          = "queued"
	Relayed         = "relayed"
	Delivered       = "delivered"
	AwaitingPackage = "awaiting-package"
	Rejected        = "rejected"
	Processed       = "processed"
	Reviewing       = "reviewing"
	Expired         = "expired"
	Sent            = "sent"
)

type MessageType struct {
	Package string `json:"package"`
	Name    string `json:"type"`
	Version int    `json:"type_version"`
}

var messagePackageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var messageTypeName = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)

func (kind MessageType) Valid() bool {
	return messagePackageName.MatchString(kind.Package) && len(kind.Name) <= 128 &&
		messageTypeName.MatchString(kind.Name) && kind.Version > 0
}

type MessageRef struct {
	Sender string `json:"sender"`
	ID     string `json:"message_id"`
}

type RelayPeer struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Summary       string       `json:"summary,omitempty"`
	SigningKey    string       `json:"signing_key"`
	EncryptionKey string       `json:"encryption_key"`
	Members       []TeamMember `json:"members,omitempty"`
}

type Message struct {
	MessageType
	Payload json.RawMessage `json:"payload"`
	ReplyTo *MessageRef     `json:"reply_to,omitempty"`
	Address *TeamAddress    `json:"team_address,omitempty"`
}

type Envelope struct {
	Version    int       `json:"version"`
	ID         string    `json:"message_id"`
	Sender     string    `json:"sender"`
	Recipient  string    `json:"recipient"`
	ExpiresAt  time.Time `json:"expires_at"`
	Ciphertext []byte    `json:"ciphertext"`
}

type MessageRecord struct {
	Envelope Envelope     `json:"-"`
	Wire     string       `json:"-"`
	Digest   string       `json:"-"`
	Type     MessageType  `json:"message_type"`
	State    string       `json:"status"`
	Reason   string       `json:"reason,omitempty"`
	ResultID string       `json:"result_message_id,omitempty"`
	Project  string       `json:"review_project,omitempty"`
	Attempts int          `json:"-"`
	Address  *TeamAddress `json:"-"`
	ReplyTo  *MessageRef  `json:"-"`
}

// A question is a non-terminal reply, itself claimable for one answer.
func (m MessageType) Question() bool { return strings.HasSuffix(m.Name, ".question") }
func (m MessageType) Answer() bool   { return strings.HasSuffix(m.Name, ".answer") }
func (m MessageType) Matches(parent MessageType) bool {
	if m.Package != parent.Package || parent.Answer() {
		return false
	}
	if parent.Question() {
		return m.Name == strings.TrimSuffix(parent.Name, ".question")+".answer"
	}
	if m.Question() {
		return m.Name == parent.Name+".question"
	}
	return !m.Answer()
}
