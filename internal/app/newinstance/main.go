package newinstance

import (
	"context"
	"errors"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/packageinstall"
	"vaibe-os/cli/internal/usecase/instance"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 1 || strings.TrimSpace(cmd.Args().First()) == "" {
		return errors.New("usage: vaibe instance new [options] <folder>")
	}
	return instance.Create(ctx, repository.Instances{}, packageinstall.Installer{}, cmd.Args().First(), cmd.String("name"), cmd.String("core"))
}
