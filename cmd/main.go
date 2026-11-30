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
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := &cli.Command{
		Name:  "vaibe",
		Usage: "Command-line interface for vAIbe OS",
		Commands: []*cli.Command{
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
						Name:      "new",
						Usage:     "Create a vAIbe OS instance",
						ArgsUsage: "<folder>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "name", Usage: "Instance name (defaults to the folder name)"},
							&cli.StringFlag{Name: "core", Value: "github.com/vaibe-os/core@1.0.0", Usage: "Core package path or Git URL, optionally followed by @revision"},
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

	if err := app.Run(ctx, os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
