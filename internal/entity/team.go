package entity

import "time"

const (
	TeamGeneral        = "general"
	TeamAssigned       = "assigned"
	TeamPrivate        = "private"
	TeamDirectoryLimit = 200
	TeamLeaseTTL       = 15 * time.Minute
)

type TeamAddress struct {
	Visibility string `json:"visibility"`
	MemberID   string `json:"member_id,omitempty"`
}

type TeamMember struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TeamDevice struct {
	MemberID string `json:"member_id" yaml:"member_id"`
	ID       string `json:"device_id" yaml:"device_id"`
}

type TeamMail struct {
	Record     MessageRecord
	Address    TeamAddress
	Actor      string
	LeaseUntil time.Time
}
