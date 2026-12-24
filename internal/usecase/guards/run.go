package guards

import (
	"context"
	"errors"

	"vaibe-os/cli/internal/entity"
)

type Instances interface {
	Find(start string) (string, error)
}

type Checks interface {
	Discover(root string) ([]entity.Guard, []entity.GuardError)
	Check(ctx context.Context, root string, guard entity.Guard) ([]entity.GuardFinding, error)
}

type Report struct {
	Skipped   []CheckResult         `json:"skipped,omitempty"`
	ChecksRun int                   `json:"checks_run"`
	Findings  []entity.GuardFinding `json:"findings"`
	Errors    []entity.GuardError   `json:"errors"`
	Checks    []CheckResult         `json:"-"`
}

type CheckResult struct {
	Reason   string `json:"reason,omitempty"`
	Guard    string `json:"guard"`
	Check    string `json:"check,omitempty"`
	Path     string `json:"path"`
	Status   string `json:"status"`
	Findings int    `json:"findings"`
}

func Run(ctx context.Context, instances Instances, checks Checks, start string) Report {
	report := Report{
		Findings: []entity.GuardFinding{},
		Errors:   []entity.GuardError{},
		Checks:   []CheckResult{},
	}
	root, err := instances.Find(start)
	if err != nil {
		report.Errors = append(report.Errors, entity.GuardError{Message: err.Error()})
		return report
	}
	definitions, problems := checks.Discover(root)
	report.Errors = append(report.Errors, problems...)
	if len(definitions) == 0 && len(problems) == 0 {
		report.Errors = append(report.Errors, entity.GuardError{Path: "vaibe.yaml", Message: "no guard definitions found; check the selected core and guard directories", Recommendation: "review"})
	}
	for _, problem := range problems {
		if problem.Guard != "" {
			report.Checks = append(report.Checks, CheckResult{
				Guard: problem.Guard, Path: problem.Path, Status: "incomplete",
			})
		}
	}
	for _, guard := range definitions {
		if ctx.Err() != nil {
			report.Errors = append(report.Errors, entity.GuardError{Message: ctx.Err().Error()})
			break
		}
		findings, err := checks.Check(ctx, root, guard)
		report.Findings = append(report.Findings, findings...)
		result := CheckResult{
			Guard: guard.ID, Check: guard.Check, Path: guard.ManifestPath, Findings: len(findings),
			Status: "passed",
		}
		var skip entity.GuardSkipped
		if errors.As(err, &skip) {
			result.Status = "skipped"
			result.Reason = skip.Error()
			report.Skipped = append(report.Skipped, result)
		} else if err != nil {
			result.Status = "incomplete"
			report.Errors = append(report.Errors, entity.GuardError{Guard: guard.ID, Path: guard.ManifestPath, Message: err.Error()})
		} else {
			report.ChecksRun++
			if len(findings) > 0 {
				result.Status = "warning"
				for _, finding := range findings {
					if finding.Severity == "error" {
						result.Status = "failed"
						break
					}
				}
			}
		}
		if err == nil {
			switch guard.Check {
			case "portable-paths":
				result.Reason = "Git index in this folder only. Untracked files are excluded."
			case "knowledge-deletions":
				result.Reason = "Tracked knowledge compared with HEAD in this worktree."
			}
		}
		report.Checks = append(report.Checks, result)
	}
	return report
}

func (report Report) ExitCode() int {
	if len(report.Errors) > 0 {
		return 2
	}
	for _, finding := range report.Findings {
		if finding.Severity == "error" {
			return 1
		}
	}
	return 0
}
