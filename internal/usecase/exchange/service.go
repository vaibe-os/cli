package exchange

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"

	"vaibe-os/cli/internal/entity"
)

type Service struct {
	Store    Store
	Host     Hosting
	Copies   Copies
	ReadOnly bool
}

func (s Service) manager(ctx context.Context, id, uid int64) error {
	u, err := s.Host.Member(ctx, id, uid)
	if err != nil {
		return err
	}
	if u.Level < 40 {
		return entity.Denied
	}
	return nil
}

func (s Service) Register(ctx context.Context, uid int64, raw string) (entity.InstanceRef, error) {
	i, err := s.Host.Project(ctx, raw)
	if err != nil {
		return i, err
	}
	if err = s.manager(ctx, i.ID, uid); err != nil {
		return i, err
	}
	i.Name, err = s.Copies.Refresh(ctx, i)
	if err != nil {
		return i, err
	}
	return i, s.Store.Register(ctx, i)
}

func (s Service) Boards(ctx context.Context, uid int64) ([]entity.Dashboard, error) {
	all, err := s.Store.All(ctx)
	if err != nil {
		return nil, err
	}
	out := []entity.Dashboard{}
	for _, i := range all {
		u, e := s.Host.Member(ctx, i.ID, uid)
		if e == entity.Denied {
			continue
		}
		if e != nil {
			return nil, e
		}
		b, e := s.Store.Board(ctx, i.ID, uid, u.Level >= 40)
		if e == entity.Denied {
			continue
		}
		if e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, nil
}

type Control struct {
	URL      string `json:"url"`
	Instance int64  `json:"instance"`
	Account  int64  `json:"account"`
	Device   int64  `json:"device"`
	To       int64  `json:"to"`
	Enable   bool   `json:"enable"`
}

func (s Service) Admin(ctx context.Context, uid int64, op string, c Control) (any, error) {
	if op == "instances" {
		return s.Register(ctx, uid, c.URL)
	}
	if err := s.manager(ctx, c.Instance, uid); err != nil {
		return nil, err
	}
	switch op {
	case "route":
		if c.Instance == c.To {
			return nil, entity.Invalid
		}
		if c.Enable {
			if err := s.manager(ctx, c.To, uid); err != nil {
				return nil, err
			}
		}
		return true, s.Store.Route(ctx, c.Instance, c.To, c.Enable)
	case "revoke":
		return true, s.Store.Revoke(ctx, c.Instance, c.Device)
	case "panel", "invite":
		i, err := s.Store.Instance(ctx, c.Instance)
		if err != nil {
			return nil, err
		}
		a := entity.Actor{Instance: i.ID, Account: c.Account}
		if op == "panel" && !c.Enable {
			return true, s.Store.Grant(ctx, a, false)
		}
		u, err := s.Host.Member(ctx, i.ID, c.Account)
		if err != nil {
			return nil, err
		}
		a.Card, err = s.Copies.Resolve(ctx, i, u.Username)
		if err != nil {
			return nil, err
		}
		if op == "panel" {
			return true, s.Store.Grant(ctx, a, true)
		}
		var buf [32]byte
		if _, err = rand.Read(buf[:]); err != nil {
			return nil, err
		}
		token := hex.EncodeToString(buf[:])
		return token, s.Store.Invite(ctx, a, digest(token))
	}
	return nil, entity.Invalid
}

func digest(raw string) []byte { d := sha256.Sum256([]byte(raw)); return d[:] }
func (s Service) authorized(ctx context.Context, token string, invite bool) (entity.Actor, entity.Account, error) {
	a, err := s.Store.Token(ctx, digest(token), invite)
	if err != nil {
		return a, entity.Account{}, err
	}
	u, err := s.Host.Member(ctx, a.Instance, a.Account)
	return a, u, err
}

func (s Service) Join(ctx context.Context, invite, secret string) (entity.Actor, error) {
	var empty entity.Actor
	if _, err := hex.DecodeString(secret); err != nil || len(secret) != 64 || secret == invite {
		return empty, entity.Invalid
	}
	a, u, err := s.authorized(ctx, invite, true)
	if err != nil {
		return empty, err
	}
	i, err := s.Store.Instance(ctx, a.Instance)
	if err != nil {
		return empty, err
	}
	card, err := s.Copies.Resolve(ctx, i, u.Username)
	if err != nil {
		return empty, err
	}
	if card != a.Card {
		return empty, entity.Denied
	}
	a.Device, err = s.Store.Join(ctx, digest(invite), digest(secret))
	return a, err
}

func (s Service) History(ctx context.Context, secret string, pending bool) ([]entity.Letter, error) {
	a, _, err := s.authorized(ctx, secret, false)
	if err != nil {
		return nil, err
	}
	return s.Store.History(ctx, a, pending)
}

func (s Service) Execute(ctx context.Context, secret, key string, x entity.Action) (int64, error) {
	a, u, err := s.authorized(ctx, secret, false)
	if err != nil {
		return 0, err
	}
	if _, err = uuid.Parse(key); err != nil || len(key) != 36 {
		return 0, entity.Invalid
	}
	switch x.Kind {
	case "send", "comment", "reply", "decide":
		if strings.TrimSpace(x.Text) == "" || len(x.Text) > 65536 {
			return 0, entity.Invalid
		}
		if x.Kind == "decide" && x.Decision != "accepted" && x.Decision != "rejected" {
			return 0, entity.Invalid
		}
		if x.Kind == "send" && (x.To <= 0 || x.To == a.Instance) {
			return 0, entity.Invalid
		}
	case "read":
	case "link", "publish":
		if u.Level < 40 {
			return 0, entity.Denied
		}
	default:
		return 0, entity.Invalid
	}
	return s.Store.Apply(ctx, a, key, x, func(first bool) (int64, error) {
		if s.ReadOnly {
			return 0, entity.Conflict
		}
		if x.Kind == "publish" {
			return s.Host.Publish(ctx, a.Instance, x.ID, first)
		}
		i, e := s.Store.Instance(ctx, a.Instance)
		if e != nil {
			return 0, e
		}
		return i.ID, s.Copies.Link(ctx, i, x)
	})
}
