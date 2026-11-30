package guards

import (
	"context"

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
	ChecksRun int                   `json:"checks_run"`
	Findings  []entity.GuardFinding `json:"findings"`
	Errors    []entity.GuardError   `json:"errors"`
}

func Run(ctx context.Context, instances Instances, checks Checks, start string) Report {
	report := Report{Findings: []entity.GuardFinding{}, Errors: []entity.GuardError{}}
	root, err := instances.Find(start)
	if err != nil {
		report.Errors = append(report.Errors, entity.GuardError{Message: err.Error()})
		return report
	}
	definitions, problems := checks.Discover(root)
	report.Errors = append(report.Errors, problems...)
	for _, guard := range definitions {
		if ctx.Err() != nil {
			report.Errors = append(report.Errors, entity.GuardError{Message: ctx.Err().Error()})
			break
		}
		findings, err := checks.Check(ctx, root, guard)
		report.Findings = append(report.Findings, findings...)
		if err != nil {
			report.Errors = append(report.Errors, entity.GuardError{Guard: guard.ID, Path: guard.ManifestPath, Message: err.Error()})
			continue
		}
		report.ChecksRun++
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
