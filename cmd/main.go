package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"vaibe-os/cli/internal/app/overview"
	"vaibe-os/cli/internal/app/publication"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/app/agent"
	"vaibe-os/cli/internal/app/device"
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
			{Name: "youtrack", Usage: "Preview a linked employee action from JSON on stdin", Action: run.YouTrack, Flags: []cli.Flag{
				&cli.StringFlag{Name: "task", Required: true, Usage: "Active task directory"},
				&cli.BoolFlag{Name: "confirm", Usage: "Employee explicitly requested this tracker write"},
			}},
			{Name: "repository", Usage: "Prepare and publish instance repositories", Commands: []*cli.Command{
				{Name: "init", Usage: "Initialize standalone local Git repositories without staging or publishing", ArgsUsage: "<folder> [folders...]", Action: publication.Main},
				{Name: "publish", Usage: "Preview a private project and publish the committed main branch after approval", ArgsUsage: "<folder> <https-url>", Action: publication.Main, Flags: []cli.Flag{
					&cli.StringFlag{Name: "provider", Required: true, Usage: "github, gitlab or gitea"},
					&cli.StringFlag{Name: "login", Usage: "Name of the configured tea login for Gitea"},
					&cli.BoolFlag{Name: "existing", Usage: "Verify an already created project instead of creating one"},
					&cli.BoolFlag{Name: "confirm", Usage: "User approved creating a private project and pushing local main"},
				}},
			}},
			{Name: "device", Usage: "Connect this instance folder to the team server", Commands: []*cli.Command{
				{Name: "join", Usage: "Read a private invitation from hidden input or stdin", Action: device.Main},
				{Name: "status", Usage: "Show the local device, project ID and member card", Action: device.Main},
				{Name: "forget", Usage: "Forget local access after revocation on the server", Flags: []cli.Flag{&cli.BoolFlag{Name: "confirm", Usage: "Remove the local device credential"}}, Action: device.Main},
			}},
			{Name: "message", Usage: "Exchange messages through the team server", Commands: messageCommands()},
			{
				Name: "agent", Usage: "Manage startup instructions and the vaibe-start skill for Codex and Claude Code", Commands: []*cli.Command{
					{Name: "install", Usage: "Add startup instructions and the vaibe-start skill for codex or claude", ArgsUsage: "<agent> [agent]", Description: agent.Examples("install"), Action: agent.Main},
					{Name: "uninstall", Usage: "Remove unmodified startup instructions and skill", ArgsUsage: "<agent> [agent]", Description: agent.Examples("uninstall"), Action: agent.Main},
				}},
			{Name: "run", Usage: "Run installed package scripts", SkipFlagParsing: true, HideHelp: true, Action: run.Main},
			{Name: "schema", Usage: "Inspect installed manifest schemas", Commands: schemaCommands()},
			{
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
					{Name: "list", Usage: "Show installed versions and revisions offline", Action: overview.Main},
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
					{Name: "info", Usage: "Show the instance root, enabled agents, skills and next step", Action: overview.Main},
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
						Description:               overview.Choices + "\nExample: vaibe instance new --harness codex --package project-management work",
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

	if !interactive {
		// Keep credentials, stdin and user or host changes in the normal CLI.
		for _, group := range app.Commands {
			switch group.Name {
			case "device", "message", "repository", "agent":
				group.Hidden = true
			}
		}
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

func messageCommands() []*cli.Command {
	commands := []*cli.Command{{Name: "inbox", Flags: []cli.Flag{&cli.BoolFlag{Name: "pending", Usage: "Fetch open requests, outstanding comments and unread results only"}}, Usage: "Read conversation history and delivery times without marking anything read", Action: device.Main}}
	for _, spec := range []struct{ name, usage string }{
		{"link", "Maintainer: add an external issue link to one task at the specified main revision"},
		{"publish", "Maintainer: open a draft merge request for an existing message branch"},
		{"send", "Send a message to another project"},
		{"comment", "Add a comment to a conversation"},
		{"read", "Mark only this entry as read"},
		{"decide", "Accept or reject an incoming message with a reason"},
		{"reply", "Send a result linked to the original message"},
	} {
		cmd := &cli.Command{Name: spec.name, Usage: spec.usage, Action: device.Main, Flags: []cli.Flag{&cli.StringFlag{Name: "key", Usage: "Operation UUID shared across devices. The default reuses the saved key for identical input"}}}
		if spec.name != "read" && spec.name != "publish" && spec.name != "link" {
			cmd.Flags = append(cmd.Flags, &cli.StringFlag{Name: "file", Usage: "Text file, or - for stdin", Value: "-"})
		}
		if spec.name == "link" {
			for _, flag := range []string{"path", "revision", "source", "issue"} {
				cmd.Flags = append(cmd.Flags, &cli.StringFlag{Name: flag, Required: true})
			}
		} else if spec.name == "send" {
			cmd.Flags = append(cmd.Flags, &cli.IntFlag{Name: "to", Required: true, Usage: "Destination GitLab project ID"})
		} else {
			cmd.ArgsUsage = "<id>"
		}
		if spec.name == "decide" {
			cmd.Flags = append(cmd.Flags, &cli.StringFlag{Name: "decision", Required: true, Usage: "accepted or rejected"})
		}
		commands = append(commands, cmd)
	}
	return commands
}
