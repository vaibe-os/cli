package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/devicehttp"
	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/device"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	var a entity.Action
	a.Kind = cmd.Name
	switch cmd.Name {
	case "read", "comment", "decide", "reply", "publish":
		id, err := strconv.ParseInt(cmd.Args().First(), 10, 64)
		if err != nil || id <= 0 || cmd.NArg() != 1 {
			return errors.New("provide one positive message ID")
		}
		a.ID = id
	default:
		if cmd.NArg() != 0 {
			return errors.New("unexpected argument. Use --help and keep invitations and text out of command arguments")
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repo := repository.Instances{}
	root, err := repo.Find(cwd)
	if err != nil {
		return fmt.Errorf("%w. Open the instance folder first", err)
	}
	if _, err = repo.Dependencies(root); err != nil {
		return err
	}
	store, err := repository.DeviceStore(root)
	if err != nil {
		return err
	}
	c := device.Client{Store: store, API: devicehttp.Client{}}
	out := json.NewEncoder(cmd.Writer)
	switch cmd.Name {
	case "join":
		var data []byte
		if f, ok := cmd.Reader.(*os.File); ok && term.IsTerminal(f.Fd()) {
			fmt.Fprint(cmd.ErrWriter, "Paste the private invitation (hidden): ")
			data, err = term.ReadPassword(f.Fd())
			fmt.Fprintln(cmd.ErrWriter)
		} else {
			data, err = io.ReadAll(io.LimitReader(cmd.Reader, 4097))
		}
		if err != nil || len(data) > 4096 {
			return errors.New("could not read the invitation")
		}
		a, e := c.Join(ctx, string(data))
		if e != nil {
			return e
		}
		return out.Encode(a)
	case "status":
		st, e := store.Device()
		if e != nil {
			return e
		}
		if st.Member.Device == 0 {
			if st.Secret != "" {
				return errors.New("pending invitation. Retry vaibe device join with the same link")
			}
			return errors.New("no local device. Run vaibe device join")
		}
		return out.Encode(map[string]any{"server": st.Server, "local": st.Member})
	case "forget":
		if !cmd.Bool("confirm") {
			return errors.New("revoke the device on the server first, then use --confirm to remove the local secret")
		}
		return store.Forget()
	case "inbox":
		rows, e := c.History(ctx, cmd.Bool("pending"))
		if e != nil {
			return e
		}
		return out.Encode(rows)
	case "link":
		a.Path = cmd.String("path")
		a.Source = cmd.String("source")
		a.Issue = cmd.String("issue")
		a.Revision = cmd.String("revision")
	case "send":
		a.To = int64(cmd.Int("to"))
	case "decide":
		a.Decision = cmd.String("decision")
	}
	if cmd.Name != "read" && cmd.Name != "link" && cmd.Name != "publish" {
		var in io.Reader = cmd.Reader
		if name := cmd.String("file"); name != "" && name != "-" {
			f, e := os.Open(name)
			if e != nil {
				return e
			}
			defer f.Close()
			in = f
		} else if file, ok := in.(*os.File); ok && term.IsTerminal(file.Fd()) {
			fmt.Fprintln(cmd.ErrWriter, "Enter text, then send EOF (Ctrl+D on Unix or Ctrl+Z and Enter on Windows).")
		}
		data, e := io.ReadAll(io.LimitReader(in, 65538))
		if e != nil {
			return e
		}
		if !utf8.Valid(data) {
			return errors.New("use a UTF-8 message file")
		}
		a.Text = string(data)
	}
	id, key, err := c.Execute(ctx, a, cmd.String("key"))
	if err != nil {
		if key != "" {
			fmt.Fprintln(cmd.ErrWriter, "Operation key:", key)
		}
		return err
	}
	return out.Encode(map[string]any{"id": id, "key": key})
}
