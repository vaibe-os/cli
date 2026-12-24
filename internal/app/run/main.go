package run

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	"vaibe-os/cli/internal/adapters/repository"

	"vaibe-os/cli/internal/drivers/extensionhttp"
	"vaibe-os/cli/internal/drivers/starscript"
	"vaibe-os/cli/internal/usecase/scripts"
)

func help(args []string) bool { return len(args) == 0 || args[0] == "--help" || args[0] == "-h" }

func Main(ctx context.Context, c *cli.Command) error {
	start, e := os.Getwd()
	if e != nil {
		return e
	}
	root, e := (repository.Instances{}).Find(start)
	if e != nil {
		return e
	}
	all, e := repository.Scripts(root)
	if e != nil {
		return e
	}
	args := c.Args().Slice()
	if help(args) {
		fmt.Fprintln(c.Writer, "vaibe run <package> <command> <subcommand> [arguments]")
		for _, name := range slices.Sorted(maps.Keys(all)) {
			fmt.Fprintln(c.Writer, name)
		}
		return nil
	}
	pkg := args[0]
	group := all[pkg]
	if group == nil {
		return errors.New("unknown package command namespace")
	}
	args = args[1:]
	if help(args) {
		for _, name := range slices.Sorted(maps.Keys(group)) {
			fmt.Fprintln(c.Writer, name, group[name].Summary)
		}
		return nil
	}
	script, ok := group[args[0]]
	if !ok {
		return errors.New("unknown package command")
	}
	args = args[1:]
	if help(args) {
		for _, name := range slices.Sorted(maps.Keys(script.Commands)) {
			fmt.Fprintln(c.Writer, name, script.Commands[name])
		}
		return nil
	}
	command := args[0]
	args = args[1:]
	if _, ok = script.Commands[command]; !ok {
		return errors.New("unknown subcommand")
	}
	if len(args) > 0 && help(args) {
		fmt.Fprintln(c.Writer, script.Commands[command])
		return nil
	}
	flags := flag.NewFlagSet("extension", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	format := flags.String("format", "json", "output")
	task := flags.String("task", "", "task directory")
	host := flags.String("host", "", "server")
	stdin := flags.Bool("token-stdin", false, "read from private pipe")
	replace := flags.Bool("replace", false, "replace token")
	input := map[string]any{}
	var capability starscript.Call
	if script.Core && script.Name == "mailbox" {
		return errors.New("shared mail is available via vaibe server")
	}
	if command == "guard" {
		return errors.New("use vaibe instance guards")
	}
	if script.Name == "context" && (pkg == "gitlab" || pkg == "youtrack") {
		if flags.Parse(args) != nil || flags.NArg() != 0 {
			return errors.New("use --task <directory> or login --host <origin>")
		}
		if command == "login" {
			if *host == "" || *task != "" {
				return errors.New("login requires --host https://server")
			}
			var b []byte
			if *stdin {
				if term.IsTerminal(os.Stdin.Fd()) {
					return errors.New("use a private pipe")
				}
				b, e = io.ReadAll(io.LimitReader(os.Stdin, 8195))
				b = []byte(strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"))
			} else {
				if !term.IsTerminal(os.Stdin.Fd()) {
					return errors.New("login requires a terminal or --token-stdin")
				}
				fmt.Fprint(os.Stderr, "Access token: ")
				b, e = term.ReadPassword(os.Stdin.Fd())
				fmt.Fprintln(os.Stderr)
			}
			if e != nil {
				return errors.New("cannot read credential")
			}
			defer clear(b)
			return extensionhttp.Store(pkg, *host, string(b), *replace)
		}
		if *host != "" || *stdin || *replace {
			return errors.New("login flags are only valid with login")
		}
		if *task == "" {
			*task = start
		}
		abs, e := filepath.Abs(*task)
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(root, abs)
		if e != nil {
			return e
		}
		links, e := scripts.Links(filepath.ToSlash(rel), pkg, func(f string) (map[string]any, error) { return repository.ScriptManifest(root, f) })
		if e != nil {
			return e
		}
		input["links"] = links
		used := map[int]bool{}
		capability = func(ctx context.Context, op string, a []string) (any, error) {
			if op != "issue" || len(a) != 1 {
				return nil, errors.New("permission denied")
			}
			i, err := strconv.Atoi(a[0])
			if err != nil || i < 0 || i >= len(links) || used[i] {
				return nil, errors.New("invalid request")
			}
			used[i] = true
			if links[i]["error"] != nil {
				return nil, errors.New("invalid link")
			}
			if pkg == "youtrack" && command == "get" {
				return scripts.Discussion(ctx, extensionhttp.Client{}, links[i]), nil
			}
			return scripts.Fetch(ctx, extensionhttp.Client{}, pkg, links[i]), nil
		}
	} else {
		if len(args) >= 2 && args[0] == "--format" {
			*format = args[1]
			args = args[2:]
		}
		input["args"] = args
	}
	if *format != "json" && *format != "yaml" {
		return errors.New("expected json or yaml")
	}
	out, e := starscript.Execute(ctx, script.Code, command, input, capability)
	if e != nil {
		return e
	}
	if *format == "yaml" {
		var value any
		if e = json.Unmarshal(out, &value); e != nil {
			return e
		}
		if e = yaml.NewEncoder(c.Writer).Encode(value); e != nil {
			return e
		}
	} else if _, e = fmt.Fprintln(c.Writer, strings.TrimSpace(string(out))); e != nil {
		return e
	}
	var report struct{ Records []struct{ Error string } }
	if json.Unmarshal(out, &report) == nil {
		for _, record := range report.Records {
			if record.Error != "" {
				return errors.New("incomplete read")
			}
		}
	}
	return nil
}
