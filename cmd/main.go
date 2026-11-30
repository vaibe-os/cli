package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/app/installpackage"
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
