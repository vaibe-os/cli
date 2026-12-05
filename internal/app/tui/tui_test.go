package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"
)

func TestCatalogAndInvocation(t *testing.T) {
	tree, err := catalog(&cli.Command{Name: "vaibe", Commands: []*cli.Command{
		{Name: "tui"},
		{Name: "relay", Usage: "Operate a store-and-forward relay", Commands: []*cli.Command{
			{Name: "office", Commands: []*cli.Command{
				{Name: "add", ArgsUsage: "<name>", Flags: []cli.Flag{
					&cli.StringFlag{Name: "state-dir", Usage: "Relay state directory", Value: ".vaibe/var/relay"},
					&cli.BoolFlag{Name: "example"},
				}},
			}},
		}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.children) != 1 || tree.children[0].usage != "Operate a store-and-forward relay" {
		t.Fatalf("unexpected root choices: %#v", tree.children)
	}
	command := tree.children[0].children[0].children[0]
	if f := command.fields[1]; f.label != "--state-dir" || f.usage != "Relay state directory" || f.defaultValue != ".vaibe/var/relay" {
		t.Fatalf("unexpected flag metadata: %+v", f)
	}
	body := []value{{text: "Команда A", set: true}, {}, {text: "false", set: true}}
	args, _, err := command.invocation(body)
	want := []string{"vaibe", "relay", "office", "add", "--example=false", "--", "Команда A"}
	if err != nil || !slices.Equal(args, want) {
		t.Fatalf("invocation = %q, %v; want %q", args, err, want)
	}
}

func TestWizardPassesStdinAndPreservesExitStatus(t *testing.T) {
	var gotArg, gotPayload string
	newCLI := func() *cli.Command {
		return &cli.Command{Name: "vaibe", Commands: []*cli.Command{{
			Name: "message", Commands: []*cli.Command{{
				Name: "send", ArgsUsage: "<peer-id>", Flags: []cli.Flag{&cli.StringFlag{Name: "file"}},
				Action: func(_ context.Context, cmd *cli.Command) error {
					gotArg = cmd.Args().First()
					payload, err := io.ReadAll(cmd.Reader)
					if err != nil {
						return err
					}
					gotPayload = string(payload)
					fmt.Fprintln(cmd.Writer, "\x1b[31moutput\x1b[0m")
					return cli.Exit("", 2)
				},
			}},
		}}}
	}
	tree, err := catalog(newCLI(), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.Context(), tree, "Example", newCLI)
	m.menuKey("enter")
	m.menuKey("enter")
	m.line.SetValue("peer with whitespace")
	m.fieldKey(key("enter"))
	m.reviewKey("down")
	m.reviewKey("down")
	m.reviewKey("enter")
	m.line.SetValue("-")
	m.fieldKey(key("enter"))
	if m.page != fieldPage || m.command.fields[m.field].kind != stdin {
		t.Fatal("expected stdin editor")
	}
	payload := "{\n  \"prompt\": \"Привет\"\n}"
	m.multi.SetValue(payload)
	m.fieldKey(key("ctrl+d"))
	if strings.Contains(m.View().Content, "Привет") {
		t.Fatal("stdin leaked into parameter review")
	}
	m.reviewKey("enter")
	<-m.done
	m.refreshOutput()
	if gotArg != "peer with whitespace" || gotPayload != payload {
		t.Fatalf("handler received argument %q and stdin %q", gotArg, gotPayload)
	}
	content, _ := m.log.snapshot(0)
	if content != "output\n" {
		t.Fatalf("unexpected transcript: %q", content)
	}
	// The same runner must preserve an empty cli.Exit message without exiting the TUI.
	var out bytes.Buffer
	got := execute(t.Context(), newCLI(), []string{"vaibe", "message", "send", "--file=-", "--", "peer"}, payload, &out)
	if got.code != 2 || got.cancelled {
		t.Fatalf("result = %+v", got)
	}
}

func TestCancelActiveCommand(t *testing.T) {
	started := make(chan struct{})
	newCLI := func() *cli.Command {
		return &cli.Command{Name: "vaibe", Commands: []*cli.Command{{
			Name: "watch",
			Action: func(ctx context.Context, _ *cli.Command) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
		}}}
	}
	tree, err := catalog(newCLI(), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.Context(), tree, "Example", newCLI)
	m.menuKey("enter")
	<-started
	m.key(key("ctrl+c"))
	m.stopAndWait()
	if m.status != "Cancelling…" {
		t.Fatalf("cancellation status = %q", m.status)
	}
}

func key(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	default:
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
}
