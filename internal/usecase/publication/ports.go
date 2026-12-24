package publication

import "context"

type Runner interface {
	Run(context.Context, string, string, ...string) (string, error)
}
