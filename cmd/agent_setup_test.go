package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func TestAgentSetupExamples(t *testing.T) {
	base := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "claude"))
	for _, action := range []string{"install", "remove"} {
		for _, args := range [][]string{{"--help"}, {}, {"both"}, {"codex", "unknown"}} {
			var output bytes.Buffer
			app := newApp(true)
			app.Writer, app.ErrWriter = &output, &output
			app.ExitErrHandler = func(context.Context, *cli.Command, error) {}
			err := app.Run(t.Context(), append([]string{"vaibe", "agent", action}, args...))
			help := len(args) == 1 && args[0] == "--help"
			if (err == nil) != help {
				t.Fatalf("%s %v returned %v", action, args, err)
			}
			if err != nil {
				output.WriteString(err.Error())
			}
			for _, names := range []string{"codex", "claude", "codex claude"} {
				if !strings.Contains(output.String(), "vaibe agent "+action+" "+names) {
					t.Fatalf("%s %v missing example for %s in %q", action, args, names, output.String())
				}
			}
		}
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("help or invalid input changed profiles: %v, %v", entries, err)
	}
}

// The system installers cannot assume a terminal or a particular agent profile.
func TestInstallersLeaveAgentSetupToCLI(t *testing.T) {
	for _, name := range []string{"install.sh", "install.ps1"} {
		script, err := os.ReadFile(filepath.Join("..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(script))
		for _, token := range []string{"agent install", "agent remove", "/dev/tty", "read-host", "vaibe-start"} {
			if strings.Contains(text, token) {
				t.Errorf("%s unexpectedly includes %q", name, token)
			}
		}
	}
}
