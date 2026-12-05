package tui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"
)

func TestHarnessPickerUsesInstanceConfiguration(t *testing.T) {
	dir := t.TempDir()
	manifest := "schema: {kind: Instance, version: 1.0}\nname: Example\nharnesses:\n  cursor: {enabled: true}\n  kilo: {enabled: false}\n"
	if err := os.WriteFile(filepath.Join(dir, "vaibe.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	tree, err := catalog(&cli.Command{Name: "vaibe", Commands: []*cli.Command{{
		Name: "harness", Commands: []*cli.Command{
			{Name: "add", ArgsUsage: "<harness>"},
			{Name: "del", ArgsUsage: "<harness>"},
		},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name       string
		menuIndex  int
		wantAbsent string
	}{
		{name: "add", wantAbsent: "cursor"},
		{name: "del", menuIndex: 1, wantAbsent: "codex"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newModel(t.Context(), tree, "Example", nil)
			m.directory = dir
			m.menuKey("enter")
			m.frame().cursor = tt.menuIndex
			load := m.menuKey("enter")
			if load == nil || m.editingText() {
				t.Fatal("expected a picker")
			}
			m.Update(load())
			m.cursor = slices.IndexFunc(m.options, func(opt option) bool { return opt.text == "kilo" })
			if m.cursor < 0 || slices.ContainsFunc(m.options, func(opt option) bool { return opt.text == tt.wantAbsent }) {
				t.Fatalf("unexpected %s choices: %+v", tt.name, m.options)
			}
			m.fieldKey(key("enter"))
			args, _, err := m.command.invocation(m.values)
			want := []string{"vaibe", "harness", tt.name, "--", "kilo"}
			if m.page != reviewPage || err != nil || !slices.Equal(args, want) {
				t.Fatalf("page %v, invocation = %q, %v; want %q", m.page, args, err, want)
			}
		})
	}
}

func TestInboxPickerPreservesSelectedSender(t *testing.T) {
	tree, err := catalog(&cli.Command{Name: "vaibe", Commands: []*cli.Command{{
		Name: "message", Commands: []*cli.Command{{
			Name: "show", ArgsUsage: "<message-id>", Flags: []cli.Flag{&cli.StringFlag{Name: "sender"}},
		}},
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(t.Context(), tree, "Example", nil)
	m.menuKey("enter")
	m.menuKey("enter")
	m.Update(optionsLoaded{request: m.optionRequest, options: []option{
		{text: "message-id", updates: map[string]string{"--sender": "alice"}},
		{text: "message-id", updates: map[string]string{"--sender": "bob"}},
	}})
	m.fieldKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.fieldKey(key("enter"))
	args, _, err := m.command.invocation(m.values)
	want := []string{"vaibe", "message", "show", "--sender=bob", "--", "message-id"}
	if err != nil || !slices.Equal(args, want) {
		t.Fatalf("invocation = %q, %v; want %q", args, err, want)
	}
}
