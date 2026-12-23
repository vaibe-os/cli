package network

import (
	"context"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/starscript"
	"vaibe-os/cli/internal/entity"
)

// A type can opt into a pure preflight in its own installed package. The
// message cannot select the script, invoke host operations or choose a limit.
func checkDelivery(root string, entry repository.RegisteredType, payload json.RawMessage) error {
	if entry.Preflight == "" {
		return nil
	}
	scripts, e := repository.Scripts(root)
	if e != nil {
		return e
	}
	script := scripts[entry.Package][entry.Preflight]
	if script.Commands["preflight"] == "" || script.Core || script.Package != entry.Package {
		return entity.ErrInvalidMessage
	}
	input := map[string]any{"payload": payload, "type": entry.Name, "version": entry.Version}
	b, e := starscript.Execute(context.Background(), script.Code, "preflight", input, func(context.Context, string, []string) (any, error) { return nil, entity.ErrInvalidMessage })
	if e != nil {
		return errors.New("message preflight failed; check the package and source document")
	}
	var result struct {
		Text  string `json:"text"`
		Limit int    `json:"max_characters"`
	}
	if json.Unmarshal(b, &result) != nil || result.Text == "" || result.Limit <= 0 {
		return entity.ErrInvalidMessage
	}
	if utf8.RuneCountInString(result.Text) > result.Limit {
		return errors.New("content exceeds the review destination limit; agree on an accessible external document before sending")
	}
	return nil
}
