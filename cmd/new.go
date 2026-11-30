package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"
)

const defaultCore = "github.com/vaibe-os/core@1.0.0"

func newInstanceCommand() *cli.Command {
	return &cli.Command{
		Name:      "new",
		Usage:     "Create a vAIbe OS instance",
		ArgsUsage: "<folder>",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "name", Usage: "Instance name (defaults to the folder name)"},
			&cli.StringFlag{Name: "core", Value: defaultCore, Usage: "Core package path or Git URL, optionally followed by @revision"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.NArg() != 1 || strings.TrimSpace(cmd.Args().First()) == "" {
				return errors.New("usage: vaibe new [options] <folder>")
			}
			return createInstance(ctx, cmd.Args().First(), cmd.String("name"), cmd.String("core"))
		},
	}
}

type instanceManifest struct {
	Schema struct {
		Kind    string
		Version yaml.Node
	}
	Name         string
	Dependencies []string
}

func createInstance(ctx context.Context, folder, name, dependency string) (err error) {
	target, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	if name == "" {
		name = filepath.Base(target)
	}
	source, err := parseCoreSource(dependency, target)
	if err != nil {
		return err
	}
	manifest := instanceManifest{Name: name, Dependencies: []string{source.dependency}}
	manifest.Schema.Kind = "Instance"
	manifest.Schema.Version = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: "1.0"}
	data, err := yaml.Marshal(manifest)
	if err != nil {
		return err
	}

	if err := os.Mkdir(target, 0o755); err != nil {
		return fmt.Errorf("create instance folder: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(target))
		}
	}()

	for _, directory := range []string{"skills", "rules", "agents", "mcps", "commands"} {
		keep := filepath.Join(target, ".vaibe", "instance", directory, ".gitkeep")
		if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(keep, nil, 0o644); err != nil {
			return err
		}
	}

	packages := filepath.Join(target, ".vaibe", "packages")
	if err := os.Mkdir(packages, 0o755); err != nil {
		return err
	}
	if err := source.install(ctx, filepath.Join(packages, "core")); err != nil {
		return fmt.Errorf("install core package: %w", err)
	}
	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte("/.vaibe/packages/\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, "vaibe.yaml"), data, 0o644)
}
