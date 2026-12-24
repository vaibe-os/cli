package run

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"
	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/extensionhttp"
	"vaibe-os/cli/internal/usecase/scripts"
)

// YouTrack performs explicit employee actions outside the package interpreter.
func YouTrack(ctx context.Context, c *cli.Command) error {
	if c.NArg() != 0 {
		return errors.New("pass a single JSON request on stdin")
	}
	task, err := filepath.Abs(c.String("task"))
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := (repository.Instances{}).Find(cwd)
	if err != nil {
		return err
	}
	installed, err := repository.Scripts(root)
	if err != nil {
		return err
	}
	if installed["youtrack"]["context"].Package != "youtrack" {
		return errors.New("install youtrack in this instance")
	}
	rel, err := filepath.Rel(root, task)
	if err != nil {
		return err
	}
	in := io.LimitedReader{R: c.Reader, N: (2 << 20) + 1}
	decoder := json.NewDecoder(&in)
	decoder.DisallowUnknownFields()
	var x scripts.Change
	if decoder.Decode(&x) != nil || decoder.Decode(new(any)) != io.EOF || in.N <= 0 {
		return errors.New("expected one employee change as JSON on stdin (max 2 MiB)")
	}
	load := func(f string) (scripts.Record, error) { return repository.ScriptManifest(root, f) }
	result, err := x.Apply(ctx, filepath.ToSlash(rel), load, extensionhttp.Client{}, c.Bool("confirm"), repository.ReserveTrackerWrite)
	if result != nil {
		if e := json.NewEncoder(c.Writer).Encode(result); e != nil {
			return e
		}
	}
	return err
}
