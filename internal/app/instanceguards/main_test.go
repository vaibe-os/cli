package instanceguards

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/usecase/guards"
)

func TestGuardOutputFormats(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("vaibe.yaml", []byte("schema: {kind: Instance, version: 1.0}\nname: test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := ".vaibe/instance/guards/entrypoints/vaibe.yaml"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`schema: {kind: Guard, version: 1.0}
name: entrypoints
summary: Verify rule entrypoints.
version: 1.0.0
guard:
  check: resource-entrypoint
  severity: error
  options: {kind: Rule}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("text", func(t *testing.T) {
		summary := "1 checks completed, 0 findings, 0 run errors\n"
		if got := runGuardCommand(t); got != summary {
			t.Errorf("default text = %q, want %q", got, summary)
		}
		got := runGuardCommand(t, "--verbose")
		if !strings.HasPrefix(got, "[passed] instance/entrypoints (0 findings) "+path+"\n") || !strings.HasSuffix(got, summary) {
			t.Errorf("unexpected verbose text: %q", got)
		}
	})

	t.Run("json", func(t *testing.T) {
		var report struct {
			ChecksRun int                  `json:"checks_run"`
			Checks    []guards.CheckResult `json:"checks"`
		}
		if err := json.Unmarshal([]byte(runGuardCommand(t, "--format", "json")), &report); err != nil {
			t.Fatal(err)
		}
		if report.ChecksRun != 1 || report.Checks != nil {
			t.Errorf("unexpected default JSON report: %+v", report)
		}
		if err := json.Unmarshal([]byte(runGuardCommand(t, "--format", "json", "--verbose")), &report); err != nil {
			t.Fatal(err)
		}
		want := guards.CheckResult{Guard: "instance/entrypoints", Check: "resource-entrypoint", Path: path, Status: "passed"}
		if report.ChecksRun != 1 || len(report.Checks) != 1 || report.Checks[0] != want {
			t.Errorf("report = %+v, want one check %+v", report, want)
		}
	})
}

func runGuardCommand(t *testing.T, args ...string) string {
	t.Helper()
	var output bytes.Buffer
	cmd := &cli.Command{
		Name: "guards", Writer: &output, Action: Main,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "format", Value: "text"},
			&cli.BoolFlag{Name: "verbose"},
		},
	}
	if err := cmd.Run(t.Context(), append([]string{"guards"}, args...)); err != nil {
		t.Fatal(err)
	}
	return output.String()
}
