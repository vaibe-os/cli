package schema

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

func Main(_ context.Context, c *cli.Command) error {
	start, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := (repository.Instances{}).Find(start)
	if err != nil {
		return err
	}
	r, err := repository.LoadSchemas(root)
	if err != nil {
		return err
	}
	if len(r.Kinds) == 0 {
		return errors.New("no schemas installed")
	}
	if c.NArg() > 1 || c.NArg() == 1 && (c.Name == "list" || c.Name == "build" || c.Name == "migrate") {
		return errors.New("unexpected arguments")
	}
	if c.String("format") != "yaml" && c.String("format") != "json" {
		return errors.New("format must be yaml or json")
	}
	var result any
	switch c.Name {
	case "migrate":
		result, err = r.Migrate(root, c.Bool("apply"))
	case "list":
		result = slices.Sorted(maps.Keys(r.Kinds))
	case "show":
		var ok bool
		result, ok = r.Kinds[c.Args().First()]
		if !ok {
			return fmt.Errorf("unknown kind %q", c.Args().First())
		}
	case "build":
		err = repository.BuildSchemas(root)
		result = "built"
	case "validate":
		file := ""
		if c.NArg() == 1 {
			p, e := filepath.Abs(c.Args().First())
			if e != nil {
				return e
			}
			file, e = filepath.Rel(root, p)
			if e != nil {
				return e
			}
			file = filepath.ToSlash(file)
		}
		err = r.Check(root, file)
		result = "valid"
	}
	if c.String("format") == "json" {
		if err != nil {
			result = map[string]string{"error": err.Error()}
		}
		if e := json.NewEncoder(c.Writer).Encode(result); e != nil {
			return e
		}
		return err
	}
	if err != nil {
		return err
	}
	// Convert json.Number to native YAML numbers rather than quoted strings.
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	var value any
	if err = yaml.Unmarshal(data, &value); err != nil {
		return err
	}
	return yaml.NewEncoder(c.Writer).Encode(value)
}
