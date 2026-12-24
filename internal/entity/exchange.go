package entity

import (
	"errors"
	"time"
)

var (
	Denied   = errors.New("access denied")
	Conflict = errors.New("conflict: reconcile before retrying")
	Invalid  = errors.New("invalid request")
)

type InstanceRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type Actor struct {
	Instance int64  `json:"instance"`
	Account  int64  `json:"account"`
	Card     string `json:"card"`
	Device   int64  `json:"device,omitempty"`
	Panel    bool   `json:"panel"`
}

type Delivery struct {
	ID        int64      `json:"id"`
	From      int64      `json:"from"`
	To        int64      `json:"to"`
	Parent    int64      `json:"parent,omitempty"`
	Reply     int64      `json:"reply-to,omitempty"`
	Sent      time.Time  `json:"sent"`
	Delivered time.Time  `json:"delivered"`
	Read      *time.Time `json:"read,omitempty"`
}

type Letter struct {
	Delivery
	Author    int64  `json:"author"`
	Text      string `json:"text"`
	Decision  string `json:"decision,omitempty"`
	Reason    string `json:"reason,omitempty"`
	DecidedBy int64  `json:"decided_by,omitempty"`
}

type Action struct {
	Kind     string `json:"-"`
	ID       int64  `json:"-"`
	To       int64  `json:"to,omitempty"`
	Text     string `json:"text,omitempty"`
	Decision string `json:"decision,omitempty"`
	Path     string `json:"path,omitempty"`
	Revision string `json:"revision,omitempty"`
	Source   string `json:"source,omitempty"`
	Issue    string `json:"issue,omitempty"`
}

type Account struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Level    int    `json:"access_level"`
	State    string `json:"state"`
}

type Dashboard struct {
	InstanceRef
	Manage   bool       `json:"manage"`
	Routes   []int64    `json:"routes"`
	People   []Actor    `json:"people"`
	Messages []Delivery `json:"messages"`
}
