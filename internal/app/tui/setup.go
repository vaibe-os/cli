package tui

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/usecase/harness"
	"vaibe-os/cli/internal/usecase/packagesource"
)

func setupMenu(advanced *command, directory, relayOverride string) *command {
	browser := *advanced
	browser.name = "Advanced"
	browser.usage = "Open the CLI command browser"
	switch {
	case advanced.name == "relay":
		dir := repository.ResolveRelayDirectory(directory, relayOverride)
		if relayOverride == "" && repository.HasRelayState(directory) {
			dir = directory
		}
		return taskGroup("Manage this relay", "", relayStatusMenu(dir), relayInvitationsMenu(dir), relayOfficesMenu(dir), &browser)
	case advanced.child("instance") != nil:
		root, _ := (repository.Instances{}).Find(directory)
		return taskGroup("Configure this instance", "", networkMenu(root), harnessMenu(root), packagesMenu(root), &browser)
	default:
		return taskGroup("Set up vAIbe-OS", "", instanceSetup(directory), relaySetup(repository.ResolveRelayDirectory(directory, relayOverride)))
	}
}

func taskGroup(title, description string, entries ...*command) *command {
	return &command{name: title, heading: title, usage: description, children: entries}
}

func dynamicGroup(title, description string, load func(context.Context) (taskMenuContent, error)) *command {
	return &command{name: title, heading: title, usage: description, load: load}
}

func packageNames() []string {
	var names []string
	for _, pkg := range packagesource.OfficialPackages() {
		names = append(names, pkg.Name)
	}
	return names
}

func instanceSetup(directory string) *command {
	const title = "Create an instance"
	return taskForm(title, "Create a workspace and choose its tools", []field{
		{label: "Instance folder", usage: "Choose a name or path for the new folder.", required: true},
		{label: "Instance name", usage: "Press Enter to use the folder name.", prompt: true},
		{label: "Choose AI harnesses", name: "harness", kind: listFlag, choices: harness.Available()},
		{label: "Choose packages", name: "package", kind: listFlag, choices: packageNames()},
	}, func(m *model) tea.Cmd {
		folder := strings.TrimSpace(m.values[0].text)
		args := []string{"vaibe", "instance", "new"}
		if name := strings.TrimSpace(m.values[1].text); name != "" {
			args = append(args, "--name="+name)
		}
		for _, name := range m.values[2].items {
			args = append(args, "--harness="+name)
		}
		for _, source := range m.values[3].items {
			args = append(args, "--package="+source)
		}
		path := folder
		if !filepath.IsAbs(path) {
			path = filepath.Join(directory, path)
		}
		return m.startTask(title, taskStep{label: "create the instance", args: append(args, "--", folder),
			summary: "Instance created at\n" + singleLine(filepath.Clean(path)) + "\n\nOpen that folder to configure the instance."})
	})
}

func harnessMenu(root string) *command {
	const title = "Harnesses"
	repo := repository.Instances{}
	return dynamicGroup(title, "Set up the AI tools used in this instance", func(context.Context) (taskMenuContent, error) {
		configured, err := repo.Harnesses(root)
		if err != nil {
			return taskMenuContent{}, err
		}
		add := dynamicGroup("Add a harness", "Choose a supported AI tool", func(context.Context) (taskMenuContent, error) {
			configured, err := repo.Harnesses(root)
			if err != nil {
				return taskMenuContent{}, err
			}
			var content taskMenuContent
			for _, name := range harness.Available() {
				if !configured[name].Enabled {
					content.entries = append(content.entries, harnessChange(name, false))
				}
			}
			if len(content.entries) == 0 {
				content.notes = []string{"All supported harnesses are enabled."}
			}
			return content, nil
		})
		content := taskMenuContent{entries: []*command{
			add, taskAction("Regenerate harness files", "", harnessGeneration()),
		}}
		for _, name := range slices.Sorted(maps.Keys(configured)) {
			item := harnessChange(name, true)
			status := "Disabled"
			if configured[name].Enabled {
				status = "Enabled"
			}
			item.name, item.usage = name, status+" / Enter to remove"
			content.entries = append(content.entries, item)
		}
		if len(configured) == 0 {
			content.notes = []string{"No harnesses configured."}
		}
		return content, nil
	})
}

func harnessGeneration() taskStep {
	return taskStep{label: "regenerate harness files", args: []string{"vaibe", "harness", "install"}, summary: "Native harness files are up to date."}
}

func harnessChange(name string, remove bool) *command {
	action, label := "add", "enable "+name
	if remove {
		action, label = "del", "remove "+name
	}
	form := taskAction(name, "", taskStep{label: label, args: []string{"vaibe", "harness", action, "--", name}}, harnessGeneration())
	if remove {
		form.confirm = fmt.Sprintf("Remove %s from this instance and regenerate its harness files?", name)
	}
	return form
}

func addablePackageNames(root string) ([]string, error) {
	installed, err := repository.InstalledPackageNames(root)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(packageNames(), func(name string) bool { return slices.Contains(installed, name) }), nil
}

func packagesMenu(root string) *command {
	custom := taskForm("Enter a package source", "Use a Git URL or local path", []field{{
		label: "Package source", usage: "Enter a Git URL or directory. Append @revision for a tag or branch.", required: true,
	}}, func(m *model) tea.Cmd {
		return m.startTask("Add a package", packageStep(strings.TrimSpace(m.values[0].text)))
	})
	add := dynamicGroup("Add a package", "Choose from the catalog or enter a source", func(context.Context) (taskMenuContent, error) {
		names, err := addablePackageNames(root)
		var content taskMenuContent
		for _, name := range names {
			content.entries = append(content.entries, taskAction(name, "Official package", packageStep(name)))
		}
		if err == nil && len(names) == 0 {
			content.notes = []string{"All official packages are installed."}
		}
		content.entries = append(content.entries, custom)
		return content, err
	})
	installed := dynamicGroup("Installed packages", "View packages available in this instance", func(context.Context) (taskMenuContent, error) {
		names, err := repository.InstalledPackageNames(root)
		if err == nil && len(names) == 0 {
			names = []string{"No packages installed."}
		}
		return taskMenuContent{notes: names}, err
	})
	return taskGroup("Packages", "Add packages or refresh installed dependencies", add,
		taskAction("Update installed packages", "Refresh branch revisions and install missing dependencies", packageStep("")), installed)
}

func packageStep(source string) taskStep {
	step := taskStep{label: "update installed packages", summary: "Package dependencies are up to date.",
		args: []string{"vaibe", "package", "install"}}
	if source != "" {
		step.label, step.summary = "install the package", "Package installed."
		step.args = append(step.args, "--", source)
	}
	return step
}
