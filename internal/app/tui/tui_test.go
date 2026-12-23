package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
				Name: "test", ArgsUsage: "<peer-id>", Flags: []cli.Flag{&cli.StringFlag{Name: "file"}},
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
	got := execute(t.Context(), newCLI(), []string{"vaibe", "message", "test", "--file=-", "--", "peer"}, payload, &out)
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

func TestWorkspaceMenuFiltersCommands(t *testing.T) {
	newCLI := func() *cli.Command {
		return &cli.Command{Name: "vaibe", Commands: []*cli.Command{
			{Name: "network"},
			{Name: "instance", Commands: []*cli.Command{{Name: "new"}}},
			{Name: "relay", Commands: []*cli.Command{
				{Name: "init", Flags: []cli.Flag{&cli.StringFlag{Name: "state-dir"}}},
				{Name: "office", Commands: []*cli.Command{{Name: "list", Flags: []cli.Flag{&cli.StringFlag{Name: "state-dir"}}}}},
			}},
		}}
	}
	load := func(t *testing.T, directory, override string) *command {
		t.Helper()
		tree, err := catalog(newCLI(), nil)
		if err != nil {
			t.Fatal(err)
		}
		menu, _ := workspaceMenu(tree, directory, override)
		return menu
	}

	directory := t.TempDir()
	first := load(t, directory, "")
	if len(first.children) != 2 || !slices.Equal(first.children[0].path, []string{"vaibe", "instance", "new"}) ||
		!slices.Equal(first.children[1].path, []string{"vaibe", "relay", "init"}) {
		t.Fatalf("unexpected setup catalog: %#v", first.children)
	}
	if err := os.WriteFile(filepath.Join(directory, "vaibe.yaml"), []byte("schema: {kind: Instance, version: 1.0}\nname: Example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	instance := load(t, directory, "")
	if instance.child("relay") != nil || instance.child("network") == nil {
		t.Fatal("instance catalog is not scoped")
	}

	relayDir := filepath.Join(directory, "relay state")
	if err := os.Mkdir(relayDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(relayDir, "relay.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, location := range [][2]string{{directory, "relay state"}, {relayDir, ""}} {
		relay := load(t, location[0], location[1])
		if relay.name != "relay" || relay.child("instance") != nil {
			t.Fatal("relay catalog is not scoped")
		}
		args, _, err := relay.child("office").child("list").invocation([]value{{}})
		if err != nil || !slices.Contains(args, "--state-dir="+relayDir) {
			t.Fatalf("invocation = %q, %v", args, err)
		}
	}
}

func TestInstanceWizardCollectsRepeatableFlags(t *testing.T) {
	newCLI := func() *cli.Command {
		return &cli.Command{Name: "vaibe", Commands: []*cli.Command{{
			Name: "instance", Commands: []*cli.Command{{
				Name: "new", ArgsUsage: "<folder>", Flags: []cli.Flag{
					&cli.StringSliceFlag{Name: "harness"}, &cli.StringSliceFlag{Name: "package"},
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
	m.line.SetValue("Demo")
	m.fieldKey(key("enter"))
	m.cursor = 1
	m.fieldKey(key("enter"))
	m.cursor = 2
	m.fieldKey(key("enter"))
	m.cursor = 0
	m.fieldKey(key("enter"))
	m.cursor = 1
	m.fieldKey(key("enter"))
	m.cursor = 0
	m.fieldKey(key("enter"))
	args, _, err := m.command.invocation(m.values)
	want := []string{"vaibe", "instance", "new", "--harness=claude", "--harness=codex", "--package=project-management", "--", "Demo"}
	if m.page != reviewPage || err != nil || !slices.Equal(args, want) {
		t.Fatalf("page %v, invocation = %q, %v", m.page, args, err)
	}
}

func TestViewCentersLogoAndMenu(t *testing.T) {
	tree, err := catalog(&cli.Command{Name: "vaibe", Commands: []*cli.Command{
		{Name: "network", Usage: "Connect vAIbe OS instances"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.Context(), tree, "Studio", nil)
	m.resize(100, 30)
	rendered := m.View().Content
	lines := strings.Split(ansi.Strip(rendered), "\n")
	start := slices.IndexFunc(lines, func(line string) bool { return line != "" })
	if start <= 0 || start != (30-(len(lines)-start))/2 {
		t.Fatalf("screen is not centered vertically: %q", lines)
	}
	for i, row := range logo {
		if !strings.Contains(rendered, row.left+accent.Render(row.highlight)+row.right) {
			t.Fatalf("logo row %d does not use the accent for AI", i)
		}
		plain := row.left + row.highlight + row.right
		if ansi.StringWidth(plain) != logoWidth || lines[start+i] != strings.Repeat(" ", (100-logoWidth)/2)+plain {
			t.Fatalf("logo is not horizontally centered: %q", lines[start+i])
		}
	}
	for _, line := range lines {
		if strings.Contains(line, "Choose a command") && !strings.HasPrefix(line, strings.Repeat(" ", 23)+"◆") {
			t.Fatalf("menu is not centered: %q", line)
		}
	}

	for _, size := range []struct{ width, height int }{{39, 30}, {100, 12}} {
		m.resize(size.width, size.height)
		compact := ansi.Strip(m.View().Content)
		if !strings.Contains(compact, "vAIbe-OS") || !strings.Contains(compact, "network") {
			t.Fatalf("expected a compact logo and the menu: %q", compact)
		}
		for _, line := range strings.Split(compact, "\n") {
			if ansi.StringWidth(line) > size.width {
				t.Fatalf("compact screen wraps: %q", line)
			}
		}
	}
}

func TestQuitKeyRespectsLayoutAndTextInput(t *testing.T) {
	tree, err := catalog(&cli.Command{Name: "vaibe", Commands: []*cli.Command{
		{Name: "new", ArgsUsage: "<folder>"},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.Context(), tree, "Example", nil)
	for _, k := range []tea.Key{{Code: 'q'}, {Code: 'й'}, {Code: 'φ', BaseCode: 'q'}} {
		cmd := m.key(tea.KeyPressMsg(k))
		if cmd == nil {
			t.Fatalf("quit action missing for key %+v", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("key %+v did not quit", k)
		}
	}
	if quitKey(tea.Key{Code: 'q', Mod: tea.ModCtrl}) {
		t.Fatal("modified key activated the quit shortcut")
	}
	m.menuKey("enter")
	for _, r := range "qй" {
		m.key(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.line.Value() != "qй" || m.page != fieldPage {
		t.Fatalf("quit shortcut interfered with typing: %q", m.line.Value())
	}
}
