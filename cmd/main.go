package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/harness"
	"vaibe-os/cli/internal/app/installpackage"
	"vaibe-os/cli/internal/app/instanceguards"
	"vaibe-os/cli/internal/app/network"
	"vaibe-os/cli/internal/app/newinstance"
	"vaibe-os/cli/internal/app/run"
	"vaibe-os/cli/internal/app/schema"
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
				Name: "network", Usage: "Connect vAIbe OS instances",
				Commands: []*cli.Command{
					{Name: "init", Usage: "Create a local network identity and TLS certificate", Flags: []cli.Flag{
						&cli.StringFlag{Name: "listen", Usage: "Save the local direct HTTPS listen address"},
					}, Action: network.Init},
					{Name: "status", Usage: "Show the local public identity", Action: network.Status},
					{Name: "peers", Usage: "List peer IDs, names and descriptions", Action: network.Peers},
					{Name: "invite", Usage: "Create a one-time invitation for direct networking", Flags: pairFlags(), Action: network.Invite},
					{Name: "join", Usage: "Join a team, relay or peer using its invitation link", ArgsUsage: "<invitation>", Flags: pairFlags(), Action: network.Join},
					{Name: "start", Usage: "Start receiving and synchronizing in the background", Flags: networkTLSFlags(
						&cli.BoolFlag{Name: "foreground", Usage: "Keep the process in the foreground"},
						&cli.StringFlag{Name: "listen", Usage: "Save the instance HTTPS listen address"}), Action: network.Start},
					{Name: "stop", Usage: "Stop this instance's managed network process", Action: network.Stop},
					{Name: "serve", Usage: "Receive direct messages over HTTPS", Flags: networkTLSFlags(
						&cli.StringFlag{Name: "listen", Usage: "Save the instance HTTPS listen address"}), Action: network.Serve},
				},
			},
			{
				Name: "relay", Usage: "Operate a store-and-forward relay", Commands: []*cli.Command{
					{Name: "init", Usage: "Create or migrate vaibe.yaml for a relay", Flags: []cli.Flag{
						relayStateFlag(),
						&cli.StringFlag{Name: "core", Usage: "Validate against a local core package before initializing"},
						&cli.StringFlag{Name: "listen", Value: "127.0.0.1:8434", Usage: "Relay HTTPS listen address"},
						&cli.StringFlag{Name: "endpoint", Usage: "Relay HTTPS origin reachable by instances"},
					}, Action: network.RelayInit},
					{Name: "serve", Usage: "Run an HTTPS relay", Flags: relayServeFlags(), Action: network.RelayServe},
					{Name: "start", Usage: "Start the relay in the background", Flags: relayServeFlags(
						&cli.BoolFlag{Name: "foreground", Usage: "Keep the process in the foreground"}), Action: network.RelayStart},
					{Name: "stop", Usage: "Stop this directory's managed relay", Flags: []cli.Flag{
						relayStateFlag(),
					}, Action: network.RelayStop},
					{Name: "office", Usage: "Manage relay offices", Commands: []*cli.Command{
						{Name: "add", Usage: "Create an office", ArgsUsage: "<name>", Flags: []cli.Flag{relayStateFlag()}, Action: network.RelayOfficeAdd},
						{Name: "remove", Usage: "Remove an office and revoke its invitations", ArgsUsage: "<name>", Flags: []cli.Flag{relayStateFlag()}, Action: network.RelayOfficeRemove},
						{Name: "list", Usage: "List offices and their member counts", Flags: []cli.Flag{relayStateFlag()}, Action: network.RelayOfficeList},
					}},
					{Name: "invite", Usage: "Create a one-time relay invitation", Flags: networkTLSFlags(relayStateFlag(),
						&cli.StringFlag{Name: "office", Usage: "Enroll the instance in this office"}), Action: network.RelayInvite},
					{Name: "status", Usage: "Show relay identity and process status", Flags: []cli.Flag{relayStateFlag()}, Action: network.RelayStatus},
				}},
			{
				Name: "team", Usage: "Share a team instance's mailbox across Git clones", Commands: []*cli.Command{
					{Name: "init", Usage: "Configure the legacy direct HTTPS mailbox", Flags: []cli.Flag{
						&cli.StringFlag{Name: "listen", Usage: "Team API listen address (default 127.0.0.1:8435)"},
						&cli.StringFlag{Name: "endpoint", Usage: "Team API HTTPS origin reachable by member devices"},
					}, Action: network.TeamInit},
					{Name: "start", Usage: "Start the legacy direct HTTPS mailbox in the background", Flags: []cli.Flag{
						&cli.BoolFlag{Name: "foreground", Usage: "Keep the process in the foreground"},
					}, Action: network.TeamStart},
					{Name: "stop", Usage: "Stop this checkout's shared mailbox API", Action: network.TeamStop},
					{Name: "serve", Usage: "Set up and serve the team mailbox through the registered relay", Flags: networkTLSFlags(), Action: network.TeamServe},
					{Name: "invite", Usage: "Invite a new member with a one-time link", ArgsUsage: "<name>", Action: network.TeamInvite},
					{Name: "invite-device", Usage: "Invite another device for an existing member", ArgsUsage: "<member-id>", Action: network.TeamInviteDevice},
					{Name: "join", Usage: "Enroll this clone with a team invitation (also supported by network join)", ArgsUsage: "<invitation>", Action: network.TeamJoin},
					{Name: "members", Usage: "List team members and, on the server, devices and publication status", Action: network.TeamMembers},
					{Name: "publish", Usage: "Publish a member to connected relay peers", ArgsUsage: "<member-id>", Flags: []cli.Flag{
						&cli.BoolFlag{Name: "off", Usage: "Remove the member from the external directory"},
					}, Action: network.TeamPublish},
					{Name: "admin", Usage: "Grant a member team assignment privileges", ArgsUsage: "<member-id>", Flags: []cli.Flag{
						&cli.BoolFlag{Name: "off", Usage: "Remove team assignment privileges"},
					}, Action: network.TeamAdmin},
					{Name: "revoke", Usage: "Revoke a member or device", ArgsUsage: "<id>", Flags: []cli.Flag{
						&cli.BoolFlag{Name: "device", Usage: "Revoke this device only"},
					}, Action: network.TeamRevoke},
				}},

			{
				Name: "message", Usage: "Send and review inter-instance messages",
				Commands: []*cli.Command{
					{Name: "sync", Usage: "Send queued messages and receive relay mail", Flags: networkTLSFlags(
						&cli.BoolFlag{Name: "watch", Usage: "Keep synchronizing until stopped"}), Action: network.Sync},
					{Name: "types", Usage: "List registered application message types", Action: network.Types},
					{Name: "send", Usage: "Queue an application message", ArgsUsage: "<peer-id>", Flags: append(messagePayloadFlags(),
						&cli.StringFlag{Name: "visibility", Usage: "Recipient's team visibility: general, assigned or private"},
						&cli.StringFlag{Name: "member", Usage: "Published recipient team member ID for assigned or private visibility"},
						&cli.StringFlag{Name: "operation-id", Usage: "Reuse a UUID to retry a team send without duplicating it"}), Action: network.Send},
					{Name: "inbox", Usage: "List inbound messages", Action: network.Inbox},
					{Name: "outbox", Usage: "List outbound messages and delivery status", Action: network.Outbox},
					{Name: "show", Usage: "Read a message from the inbox", ArgsUsage: "<message-id>", Flags: []cli.Flag{
						&cli.StringFlag{Name: "sender", Usage: "Disambiguate the ID by sender"},
					}, Action: network.Show},
					{Name: "claim", Usage: "Reserve an inbox message for review", ArgsUsage: "<message-id>", Flags: []cli.Flag{
						&cli.StringFlag{Name: "sender", Usage: "Disambiguate the ID by sender"},
						&cli.StringFlag{Name: "project", Usage: "Existing local project directory name"},
					}, Action: network.Claim},
					{Name: "assign", Usage: "Set a shared message's assignee", ArgsUsage: "<message-id>", Flags: []cli.Flag{
						&cli.StringFlag{Name: "sender", Usage: "Disambiguate the origin instance"},
						&cli.StringFlag{Name: "member", Required: true, Usage: "New assignee's team member ID"},
					}, Action: network.Assign},
					{Name: "renew", Usage: "Extend this device's review lease", ArgsUsage: "<message-id>", Flags: messageLeaseFlags(), Action: network.Renew},
					{Name: "release", Usage: "Release this device's review lease", ArgsUsage: "<message-id>", Flags: messageLeaseFlags(), Action: network.Release},
					{Name: "decide", Usage: "Resolve a pending package or send an application reply", ArgsUsage: "<message-id>", Flags: append(messagePayloadFlags(),
						&cli.StringFlag{Name: "sender", Usage: "Disambiguate the ID by sender"},
						&cli.StringFlag{Name: "lease", Usage: "Team review token returned by message claim"},
						&cli.BoolFlag{Name: "retry-package", Usage: "Recheck the type after installing the package"},
						&cli.BoolFlag{Name: "reject-package", Usage: "Decline installation and reject the message"}), Action: network.Decide},
				},
			},
			{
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
			Flags: []cli.Flag{&cli.StringFlag{Name: "state-dir", Usage: "Use this relay state directory"}},
			Action: func(ctx context.Context, cmd *cli.Command) error {
				return tui.Main(ctx, cmd, func() *cli.Command { return newApp(false) })
			},
		})
	}
	return app
}

func networkTLSFlags(extra ...cli.Flag) []cli.Flag {
	return append(extra,
		&cli.StringFlag{Name: "tls-cert", Sources: cli.EnvVars("VAIBE_TLS_CERT"), Usage: "Path to a PEM TLS certificate"},
		&cli.StringFlag{Name: "tls-key", Sources: cli.EnvVars("VAIBE_TLS_KEY"), Usage: "Path to a PEM TLS private key"},
		&cli.StringFlag{Name: "tls-ca", Sources: cli.EnvVars("VAIBE_TLS_CA"), Usage: "Path to a trusted PEM CA bundle"},
	)
}

func pairFlags() []cli.Flag {
	return networkTLSFlags(&cli.StringFlag{Name: "endpoint", Usage: "HTTPS origin where peers can reach this instance"})
}

func relayStateFlag() cli.Flag {
	return &cli.StringFlag{Name: "state-dir", Value: repository.RelayDirectory, Usage: "Directory for relay keys, mailbox and process state"}
}

func relayServeFlags(extra ...cli.Flag) []cli.Flag {
	return networkTLSFlags(append(extra,
		&cli.StringFlag{Name: "listen", Sources: cli.EnvVars("VAIBE_RELAY_LISTEN"), Usage: "Relay HTTPS listen address (saved to vaibe.yaml in managed mode)"},
		&cli.StringFlag{Name: "endpoint", Sources: cli.EnvVars("VAIBE_RELAY_ENDPOINT"), Usage: "Public HTTPS origin to save in vaibe.yaml"},
		&cli.StringFlag{Name: "config", Usage: "Manual CA-based membership YAML file"},
		relayStateFlag(),
	)...)
}

func messagePayloadFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "package", Usage: "Installed package name"},
		&cli.StringFlag{Name: "type", Usage: "Declared application message type"},
		&cli.IntFlag{Name: "version", Value: 1, Usage: "Payload schema version"},
		&cli.StringFlag{Name: "file", Usage: "JSON payload file, or - for stdin"},
	}
}

func messageLeaseFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringFlag{Name: "sender", Usage: "Disambiguate the origin instance"},
		&cli.StringFlag{Name: "lease", Required: true, Usage: "Team review token returned by message claim"},
	}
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
