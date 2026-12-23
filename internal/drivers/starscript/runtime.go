// Package starscript executes package code with explicit host capabilities.
// The interpreter has no loader, shell, environment, filesystem or network.
package starscript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	starjson "go.starlark.net/lib/json"
	"go.starlark.net/starlark"
)

type Call func(context.Context, string, []string) (any, error)

func Execute(ctx context.Context, code []byte, command string, input any, call Call) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	thread := &starlark.Thread{Name: "extension", Print: func(*starlark.Thread, string) {}}
	thread.SetMaxExecutionSteps(5000000)
	stop := context.AfterFunc(ctx, func() { thread.Cancel("execution cancelled") })
	defer stop()
	calls := 0
	host := starlark.NewBuiltin("host", func(_ *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		calls++
		if call == nil || calls > 10000 || len(args) < 1 || len(kw) > 0 || ctx.Err() != nil {
			return nil, errors.New("host call unavailable")
		}
		values := make([]string, len(args))
		for i, a := range args {
			v, ok := starlark.AsString(a)
			if !ok {
				return nil, errors.New("expected string")
			}
			values[i] = v
		}
		out, err := call(ctx, values[0], values[1:])
		if err != nil {
			return nil, err
		}
		return decode(thread, out)
	})
	globals, err := starlark.ExecFile(thread, "main.star", code, starlark.StringDict{"host": host, "json": starjson.Module})
	if err != nil {
		return nil, err
	}
	fn, ok := globals["main"].(starlark.Callable)
	if !ok {
		return nil, errors.New("missing main(command, input)")
	}
	args, err := decode(thread, input)
	if err != nil {
		return nil, err
	}
	value, err := starlark.Call(thread, fn, starlark.Tuple{starlark.String(command), args}, nil)
	if err != nil {
		return nil, err
	}
	encoded, err := starlark.Call(thread, starjson.Module.Members["encode"], starlark.Tuple{value}, nil)
	if err != nil {
		return nil, err
	}
	text, ok := starlark.AsString(encoded)
	if !ok || len(text) > 16<<20 {
		return nil, fmt.Errorf("invalid or oversized output")
	}
	return []byte(text), ctx.Err()
}
func decode(t *starlark.Thread, v any) (starlark.Value, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) > 16<<20 {
		return nil, errors.New("host result too large")
	}
	return starlark.Call(t, starjson.Module.Members["decode"], starlark.Tuple{starlark.String(b)}, nil)
}
