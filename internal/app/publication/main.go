package publication

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/hosting"
	"vaibe-os/cli/internal/usecase/publication"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	if cmd.NArg() < 1 || cmd.Name == "publish" && cmd.NArg() != 2 {
		return errors.New("provide instance folders to init or one folder and its HTTPS URL to publish")
	}
	cliRunner := hosting.CLI{}
	for i, arg := range cmd.Args().Slice() {
		if cmd.Name == "publish" && i > 0 {
			break
		}
		dir, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		if _, err = (repository.Instances{}).Dependencies(dir); err != nil {
			return fmt.Errorf("%s: open the instance root created by vaibe instance new: %w", dir, err)
		}
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		if os.IsNotExist(err) && cmd.Name == "init" {
			if _, err = cliRunner.Run(ctx, dir, "git", "init", "-b", "main"); err != nil {
				return err
			}
		} else if err != nil || !info.IsDir() {
			return errors.New("use a standalone instance repository. Run vaibe repository init first")
		}
		top, err := cliRunner.Run(ctx, dir, "git", "rev-parse", "--show-toplevel")
		if err != nil || filepath.Clean(top) != dir {
			return fmt.Errorf("check the Git worktree in %s", dir)
		}
		if cmd.Name == "init" {
			fmt.Fprintf(cmd.Writer, "Local repository: %s. Review git status and commit selected files locally. No remote changes.\n", dir)
			continue
		}
		plan := publication.Plan{Folder: dir, Provider: cmd.String("provider"), URL: cmd.Args().Get(1), Login: cmd.String("login"), Confirm: cmd.Bool("confirm"), Existing: cmd.Bool("existing")}
		result, err := (publication.Service{Runner: cliRunner}).Publish(ctx, plan)
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.Writer, result)
	}
	return nil
}
