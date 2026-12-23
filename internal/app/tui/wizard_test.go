package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/app/installpackage"
)

func TestSetupMenusKeepAdvancedScoped(t *testing.T) {
	raw := &command{name: "vaibe", path: []string{"vaibe"}, children: []*command{
		{name: "instance", children: []*command{{name: "new"}}}, {name: "team"}, {name: "message"},
		{name: "relay", path: []string{"vaibe", "relay"}, children: []*command{{name: "init"}, {name: "serve"}}},
	}}
	dir := t.TempDir()
	check := func(want ...string) *command {
		t.Helper()
		tree, _ := workspaceMenu(raw, dir, "")
		menu := setupMenu(tree, dir, "")
		var got []string
		for _, child := range menu.children {
			got = append(got, child.name)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("menu = %v; want %v", got, want)
		}
		return menu
	}
	check("Create an instance", "Set up a relay")
	manifest := filepath.Join(dir, "vaibe.yaml")
	data := []byte("schema: {kind: Instance, version: 1.0}\nname: Example\n")
	if err := os.WriteFile(manifest, data, 0o600); err != nil {
		t.Fatal(err)
	}
	instance := check("Network", "Harnesses", "Packages", "Advanced")
	if browser := instance.child("Advanced"); browser.child("message") == nil || browser.child("team") == nil || browser.child("relay") != nil {
		t.Fatal("instance advanced commands are not scoped to the instance")
	}
	if _, err := instance.child("Network").load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(manifest); err != nil || string(after) != string(data) {
		t.Fatalf("opening the network menu changed the instance: %s, %v", after, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".vaibe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening the network menu wrote local state: %v", err)
	}
	legacy := []byte(`{"id":"a471a5b3-dd03-4c98-b784-779cdf0d18a7","listen":"127.0.0.1:8434","endpoint":"https://127.0.0.1:8434"}`)
	if err := os.WriteFile(filepath.Join(dir, "coordinator.json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	relay := check("Relay status", "Invitations", "Offices", "Advanced")
	if browser := relay.child("Advanced"); browser.child("serve") == nil || browser.child("instance") != nil {
		t.Fatal("relay advanced commands are not scoped to the relay")
	}
	if _, err := relay.child("Relay status").load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "relay.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening the relay menu migrated legacy state: %v", err)
	}
}

func TestRelayCheckoutWithoutRuntimeStateUsesRelayMenu(t *testing.T) {
	root := t.TempDir()
	data := []byte("schema: {kind: Relay, version: 1.0}\nid: a471a5b3-dd03-4c98-b784-779cdf0d18a7\nlisten: 127.0.0.1:8434\nendpoint: https://127.0.0.1:8434\n")
	if err := os.WriteFile(filepath.Join(root, "vaibe.yaml"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "deploy")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	tree := &command{name: "vaibe", path: []string{"vaibe"}, children: []*command{
		{name: "relay", path: []string{"vaibe", "relay"}},
		{name: "instance", children: []*command{{name: "new"}}},
	}}
	raw, _ := workspaceMenu(tree, nested, "")
	menu := setupMenu(raw, nested, "")
	status := menu.child("Relay status")
	if status == nil {
		t.Fatal("expected a relay menu")
	}
	content, err := status.load(t.Context())
	if err != nil || len(content.entries) != 1 || content.entries[0].name != "Start relay" {
		t.Fatalf("status = %+v, %v; want a stopped relay", content, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vaibe")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening the relay menu created runtime state: %v", err)
	}
}

func TestWizardRetriesOnlyFailedGeneration(t *testing.T) {
	for _, operation := range []string{"harness", "package"} {
		t.Run(operation, func(t *testing.T) {
			var changes, generations int
			newCLI := func() *cli.Command {
				recordChange := func(context.Context, *cli.Command) error {
					changes++
					if operation == "package" {
						return &installpackage.HarnessInstallError{Err: errors.New("generation blocked")}
					}
					return nil
				}
				return &cli.Command{Name: "vaibe", Commands: []*cli.Command{
					{Name: "harness", Commands: []*cli.Command{
						{Name: "add", Action: recordChange},
						{Name: "install", Action: func(context.Context, *cli.Command) error {
							generations++
							if operation == "harness" && generations == 1 {
								return errors.New("generation blocked")
							}
							return nil
						}},
					}},
					{Name: "package", Commands: []*cli.Command{{Name: "install", Action: recordChange}}},
				}}
			}
			m := newModel(t.Context(), &command{}, "Example", newCLI)
			form := harnessChange("codex", false)
			if operation == "package" {
				form = taskAction("Install", "", packageStep("example"))
			}
			run := m.openTask(form)
			for run != nil {
				run = finishWizardCommand(m, run)
			}
			if m.status != "Could not regenerate harness files" || m.taskRun.next != 1 {
				t.Fatalf("progress = %d, status = %q", m.taskRun.next, m.status)
			}
			run = m.taskOutputKey(tea.KeyPressMsg{Code: 'r', Text: "r"})
			finishWizardCommand(m, run)
			wantGenerations := 2
			if operation == "package" {
				wantGenerations = 1
			}
			if changes != 1 || generations != wantGenerations || m.status != "Completed" {
				t.Fatalf("changes = %d, generations = %d, status = %q", changes, generations, m.status)
			}
		})
	}
}

func TestPackageMenusUseCurrentInstalledDependencies(t *testing.T) {
	dir := t.TempDir()
	const core = "github.com/vaibe-os/core@main"
	const projectManager = "github.com/vaibe-os/project-management@v3.0.0"
	files := map[string]string{
		"vaibe.yaml": "schema: {kind: Instance, version: 1.0}\nname: Example\ndependencies:\n  - " +
			core + "\n  - " + projectManager + "\n",
		".vaibe/packages/core/.vaibe-package-source":  core,
		".vaibe/packages/stale/.vaibe-package-source": "github.com/example/stale@v1.0.0",
	}
	for path, content := range files {
		filename := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	menu := packagesMenu(dir)
	add := menu.child("Add a package").load
	installed := menu.child("Installed packages").load
	check := func(wantAdd, wantInstalled []string) {
		t.Helper()
		addMenu, err := add(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var added []string
		for _, item := range addMenu.entries {
			added = append(added, item.name)
		}
		if !slices.Equal(added, wantAdd) {
			t.Fatalf("Add a package = %v; want %v", added, wantAdd)
		}
		installedMenu, err := installed(t.Context())
		if err != nil || !slices.Equal(installedMenu.notes, wantInstalled) {
			t.Fatalf("Installed packages = %v, %v; want %v", installedMenu.notes, err, wantInstalled)
		}
	}
	check([]string{"project-management", "gitlab", "youtrack", "Enter a package source"}, []string{"core"})

	projectDir := filepath.Join(dir, ".vaibe", "packages", "project-management")
	if err := os.Mkdir(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, ".vaibe-package-source"), []byte(projectManager), 0o600); err != nil {
		t.Fatal(err)
	}
	check([]string{"gitlab", "youtrack", "Enter a package source"}, []string{"core", "project-management"})
}

func finishWizardCommand(m *model, cmd tea.Cmd) tea.Cmd {
	batch := cmd().(tea.BatchMsg)
	_, next := m.Update(batch[0]())
	return next
}
