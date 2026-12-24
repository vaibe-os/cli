package device

import (
	"context"
	"errors"
	"strings"
	"testing"

	"vaibe-os/cli/internal/entity"
)

type stub struct {
	state       State
	calls       int
	key, secret string
}

func (f *stub) Device() (State, error) { return f.state, nil }

func (f *stub) Save(s State) error { f.state = s; return nil }

func (f *stub) Key(hash string) (string, error) {
	if f.key == "" {
		f.key = hash
	}
	if hash != f.key {
		return "", errors.New("changed operation")
	}
	return "b27905ea-9464-495f-b91a-999032d9c790", nil
}

func (f *stub) Call(_ context.Context, server, path, secret, key string, body, out any) error {
	f.calls++
	if path == "join" {
		s := body.(map[string]string)["secret"]
		if s != f.state.Secret || len(s) != 64 || server != "https://host.test" || secret != "" {
			return errors.New("bad enrollment")
		}
		if f.calls == 1 {
			f.secret = s
			return errors.New("lost reply")
		}
		if s != f.secret {
			return errors.New("rotated secret")
		}
		*out.(*entity.Actor) = entity.Actor{Instance: 1, Account: 2, Device: 3, Card: "engineer"}
		return nil
	}
	if path != "messages/11/reply" || secret != f.secret || key != "b27905ea-9464-495f-b91a-999032d9c790" {
		return errors.New("invalid request")
	}
	if f.calls == 3 {
		return errors.New("timeout")
	}
	out.(*struct{ ID int64 }).ID = 14
	return nil
}

func TestLoss(t *testing.T) {
	f := new(stub)
	client := Client{Store: f, API: f}
	ctx := t.Context()
	code := strings.Repeat("a", 64)
	for _, link := range []string{"http://host.test/#", "https://user@host.test/#", "https://host.test/?token=#", "https://host.test/path#"} {
		if _, e := client.Join(ctx, link+code); e == nil || f.calls != 0 {
			t.Fatal(link)
		}
	}
	link := "https://host.test/#" + code
	if _, e := client.Join(ctx, link); e == nil {
		t.Fatal("confirmed lost response")
	}
	if _, e := client.Join(ctx, link); e != nil {
		t.Fatal(e)
	}
	a := entity.Action{Kind: "reply", ID: 11, Text: "result"}
	if _, _, e := client.Execute(ctx, a, ""); e == nil {
		t.Fatal("lost response")
	}
	if id, _, e := client.Execute(ctx, a, ""); e != nil || id != 14 {
		t.Fatal(id, e)
	}
}
