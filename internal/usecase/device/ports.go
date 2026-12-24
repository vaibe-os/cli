package device

import (
	"context"

	"vaibe-os/cli/internal/entity"
)

type State struct {
	Server         string
	InvitationHash string
	Secret         string
	Member         entity.Actor
}
type Store interface {
	Device() (State, error)
	Save(State) error
	Key(string) (string, error)
}
type API interface {
	Call(ctx context.Context, server, path, secret, key string, body, output any) error
}
type Client struct {
	Store Store
	API   API
}
