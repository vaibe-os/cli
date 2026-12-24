package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/app/harness"
	"vaibe-os/cli/internal/app/installpackage"
	"vaibe-os/cli/internal/app/instanceguards"
	"vaibe-os/cli/internal/app/newinstance"
	"vaibe-os/cli/internal/app/run"
	"vaibe-os/cli/internal/app/schema"
	"vaibe-os/cli/internal/app/server"
	"vaibe-os/cli/internal/app/tui"
)

var version = "devel"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := newApp(true).Run(ctx, os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newApp(interactive bool) *cli.Command {
	app := &cli.Command{
		Name:    "vaibe",
		Usage:   "Command-line interface for vAIbe OS",
		Version: version,
		Commands: []*cli.Command{
			{
				Name: "run", Usage: "Run installed package scripts", SkipFlagParsing: true, HideHelp: true, Action: run.Main,
			}, {Name: "schema", Usage: "Inspect installed manifest schemas", Commands: schemaCommands()}, {
				Name: "server", Usage: "Serve the team API and web panel", Action: server.Main,
				Flags: []cli.Flag{&cli.StringFlag{Name: "listen", Value: "127.0.0.1:8434", Usage: "HTTP bind address behind TLS"}, &cli.StringFlag{Name: "data", Value: "./server-data", Usage: "Persistent checkout directory"}, &cli.BoolFlag{Name: "recovery", Usage: "Disable writes while reconciling backups"}},
			}, {
				Name:  "harness",
				Usage: "Manage AI harnesses for an instance",
				Commands: []*cli.Command{
					{Name: "list", Usage: "List configured harnesses and their status", Action: harness.List},
					{Name: "available", Usage: "List supported harnesses", Action: harness.Available},
					{Name: "add", Usage: "Enable a supported harness", ArgsUsage: "<harness>", Action: harness.Add},
					{Name: "del", Usage: "Remove a harness from the instance", ArgsUsage: "<harness>", Action: harness.Delete},
					{Name: "install", Usage: "Generate native files for enabled harnesses", Action: harness.Install},
				},
			},
			{
				Name:  "package",
				Usage: "Manage vAIbe OS packages",
				Commands: []*cli.Command{
					{
						Name:      "install",
						Usage:     "Install missing dependencies or add a package",
						ArgsUsage: "[<source>[@<revision>]]",
						Action:    installpackage.Main,
					},
				},
			},
			{
				Name:  "instance",
				Usage: "Manage vAIbe OS instances",
				Commands: []*cli.Command{
					{
						Name:  "guards",
						Usage: "Check instance invariants without changing files",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "format", Value: "text", Usage: "Output format (text or json)"},
							&cli.BoolFlag{Name: "verbose", Usage: "Show the status of each guard check"},
						},
						Action: instanceguards.Main,
					},
					{
						Name:                      "new",
						Usage:                     "Create a vAIbe OS instance",
						DisableSliceFlagSeparator: true,
						ArgsUsage:                 "<folder>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "name", Usage: "Instance name (defaults to the folder name)"},
							&cli.StringFlag{Name: "core", Value: "github.com/vaibe-os/core@main", Usage: "Core package path or Git URL, optionally followed by @revision"},
							&cli.StringSliceFlag{Name: "harness", Usage: "Enable a supported harness (repeatable)"},
							&cli.StringSliceFlag{Name: "package", Usage: "Install an official package or a local or Git package source (repeatable)"},
						},
						Action: newinstance.Main,
					},
				},
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Present() {
				return fmt.Errorf("unknown command %q", cmd.Args().First())
			}
			return cli.ShowRootCommandHelp(cmd)
		},
	}

	if interactive {
		app.Commands = append(app.Commands, &cli.Command{
			Name: "tui", Usage: "Run vaibe in an interactive terminal",

			Action: func(ctx context.Context, cmd *cli.Command) error {
				return tui.Main(ctx, cmd, func() *cli.Command { return newApp(false) })
			},
		})
	}
	return app
}

func schemaCommands() []*cli.Command {
	var commands []*cli.Command
	for _, spec := range []struct{ name, usage string }{
		{"list", "List installed entity kinds"},
		{"show", "Describe a manifest kind"},
		{"build", "Build the editor schema"},
		{"validate", "Check one manifest or the instance"},
		{"migrate", "Preview changes to legacy manifest values"},
	} {
		cmd := &cli.Command{Name: spec.name, Usage: spec.usage, Action: schema.Main, Flags: []cli.Flag{&cli.StringFlag{Name: "format", Value: "yaml", Usage: "yaml or json"}}}
		if spec.name == "migrate" {
			cmd.Flags = append(cmd.Flags, &cli.BoolFlag{Name: "apply", Usage: "Write validated changes"})
		}
		commands = append(commands, cmd)
	}
	return commands
}
