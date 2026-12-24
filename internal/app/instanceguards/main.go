package instanceguards

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/app/run"
	native "vaibe-os/cli/internal/drivers/harness"
	"vaibe-os/cli/internal/usecase/guards"
)

func Main(ctx context.Context, cmd *cli.Command) error {
	format := cmd.String("format")
	if cmd.NArg() != 0 || (format != "text" && format != "json") {
		return cli.Exit("usage: vaibe instance guards [--format text|json] [--verbose]", 2)
	}
	start, err := os.Getwd()
	if err != nil {
		return cli.Exit(err, 2)
	}

	report := guards.Run(ctx, repository.Instances{}, repository.Guards{Renderer: native.Renderer{}, Execute: run.Guard}, start)
	if format == "json" {
		encoder := json.NewEncoder(cmd.Writer)
		if cmd.Bool("verbose") {
			err = encoder.Encode(struct {
				guards.Report
				Checks []guards.CheckResult `json:"checks"`
			}{Report: report, Checks: report.Checks})
		} else {
			err = encoder.Encode(report)
		}
	} else {
		err = printReport(cmd.Writer, report, cmd.Bool("verbose"))
	}
	if err != nil {
		return cli.Exit(err, 2)
	}
	if code := report.ExitCode(); code != 0 {
		return cli.Exit("", code)
	}
	return nil
}

func printReport(out io.Writer, report guards.Report, verbose bool) error {
	for _, check := range report.Checks {
		if verbose || check.Status == "skipped" {
			reason := check.Reason
			if reason != "" {
				reason = " " + reason
			}
			if _, err := fmt.Fprintf(out, "[%s] %s (%d findings) %s%s\n", check.Status, check.Guard, check.Findings, check.Path, reason); err != nil {
				return err
			}
		}
	}
	for _, finding := range report.Findings {
		if finding.Recommendation != "" {
			finding.Message += " [" + finding.Recommendation + "]"
		}
		if _, err := fmt.Fprintf(out, "%s %s %s: %s\n", finding.Severity, finding.Guard, finding.Path, finding.Message); err != nil {
			return err
		}
	}
	for _, problem := range report.Errors {
		if problem.Recommendation != "" {
			problem.Message += " [" + problem.Recommendation + "]"
		}
		if _, err := fmt.Fprintf(out, "incomplete %s %s: %s\n", problem.Guard, problem.Path, problem.Message); err != nil {
			return err
		}
	}
	extra := ""
	if len(report.Skipped) > 0 {
		extra = fmt.Sprintf(", %d skipped", len(report.Skipped))
	}
	_, err := fmt.Fprintf(out, "%d checks completed, %d findings, %d run errors%s\n", report.ChecksRun, len(report.Findings), len(report.Errors), extra)
	return err
}
