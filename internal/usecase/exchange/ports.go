package exchange

import (
	"context"

	"vaibe-os/cli/internal/entity"
)

type Hosting interface {
	Identify(context.Context, string) (int64, error)
	Project(context.Context, string) (entity.InstanceRef, error)
	Member(context.Context, int64, int64) (entity.Account, error)
	Publish(context.Context, int64, int64, bool) (int64, error)
}

type Copies interface {
	Refresh(context.Context, entity.InstanceRef) (string, error)
	Resolve(context.Context, entity.InstanceRef, string) (string, error)
	Link(context.Context, entity.InstanceRef, entity.Action) error
}

type Store interface {
	Register(context.Context, entity.InstanceRef) error
	All(context.Context) ([]entity.InstanceRef, error)
	Instance(context.Context, int64) (entity.InstanceRef, error)
	Board(context.Context, int64, int64, bool) (entity.Dashboard, error)
	Route(context.Context, int64, int64, bool) error
	Grant(context.Context, entity.Actor, bool) error
	Invite(context.Context, entity.Actor, []byte) error
	Token(context.Context, []byte, bool) (entity.Actor, error)
	Join(context.Context, []byte, []byte) (int64, error)
	Revoke(context.Context, int64, int64) error
	History(context.Context, entity.Actor, bool) ([]entity.Letter, error)
	Apply(context.Context, entity.Actor, string, entity.Action, func(bool) (int64, error)) (int64, error)
}
