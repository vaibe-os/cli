package overview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
)

const Choices = "Core provides shared rules, skills and checks. Project-management adds projects, members, tasks and plans. You can install it later. Move the manifest and your files together, then restore packages."

func Main(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() != 0 {
		return errors.New("run this command from the instance folder")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := (repository.Instances{}).Find(cwd)
	if err != nil {
		return fmt.Errorf("%w. Open the folder containing vaibe.yaml or run vaibe instance new --help", err)
	}
	return Show(cmd.Writer, root, cmd.Name == "list")
}

func Show(out io.Writer, root string, packagesOnly bool) error {
	versions, err := repository.PackageVersions(root)
	if err != nil {
		return err
	}
	if !packagesOnly {
		fmt.Fprintf(out, "Open this folder in your editor: %s\n", root)
	}
	fmt.Fprintln(out, "Installed packages:")
	for _, v := range versions {
		if !packagesOnly {
			v, _, _ = strings.Cut(v, " (")
		}
		fmt.Fprintln(out, "  "+v)
	}
	if packagesOnly {
		return nil
	}
	resources, err := (repository.Resources{}).Load(root)
	if err != nil {
		return fmt.Errorf("%w. Check the package sources and run vaibe package install from %s", err, root)
	}
	configured, err := (repository.Instances{}).Harnesses(root)
	if err != nil {
		return err
	}
	var agents, skills []string
	for k, v := range configured {
		if v.Enabled {
			agents = append(agents, k)
		}
	}
	slices.Sort(agents)
	for _, r := range resources {
		if r.Kind == "skill" {
			skills = append(skills, r.Name)
		}
	}
	if len(agents) > 0 {
		fmt.Fprintln(out, "Agents:", strings.Join(agents, ", "))
	} else {
		fmt.Fprintln(out, "No agent enabled. Choose one with vaibe harness available, then run vaibe harness add <agent> and vaibe harness install.")
	}
	fmt.Fprintln(out, "Verify in the editor terminal:\n  vaibe instance info")
	if slices.Contains(skills, "project-create") {
		fmt.Fprintln(out, `First message: "Use project-create to help me plan my first project."`)
	} else {
		fmt.Fprintln(out, `First message: "Show me what I can do with the skills in this folder."`)
		fmt.Fprintln(out, "For projects, tasks and plans: vaibe package install project-management")
	}
	fmt.Fprintln(out, "Skills:")
	for _, skill := range skills {
		fmt.Fprintln(out, "  "+skill)
	}
	fmt.Fprintln(out, "Full revisions: vaibe package list")
	return nil
}
