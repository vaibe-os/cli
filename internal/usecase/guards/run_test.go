package guards

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestRunReportsCheckOutcomes(t *testing.T) {
	runError := errors.New("check interrupted")
	warning := entity.GuardFinding{Guard: "links", Severity: "warning", Path: "RULE.md"}
	violation := entity.GuardFinding{Guard: "links", Severity: "error", Path: "SKILL.md"}
	for _, tc := range []struct {
		name      string
		findings  []entity.GuardFinding
		err       error
		status    string
		completed int
		exitCode  int
	}{
		{name: "passed", status: "passed", completed: 1},
		{name: "warning", findings: []entity.GuardFinding{warning}, status: "warning", completed: 1},
		{name: "error finding takes precedence", findings: []entity.GuardFinding{warning, violation}, status: "failed", completed: 1, exitCode: 1},
		{name: "run error retains partial findings", findings: []entity.GuardFinding{violation}, err: runError, status: "incomplete", exitCode: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guard := entity.Guard{ID: "links", Check: "internal-links", ManifestPath: "guards/links/vaibe.yaml"}
			checks := &stubChecks{definitions: []entity.Guard{guard}, findings: tc.findings, err: tc.err}
			report := Run(t.Context(), instanceRoot("root"), checks, "nested")
			want := CheckResult{Guard: guard.ID, Check: guard.Check, Path: guard.ManifestPath, Status: tc.status, Findings: len(tc.findings)}
			if !reflect.DeepEqual(report.Checks, []CheckResult{want}) {
				t.Errorf("checks = %+v, want %+v", report.Checks, want)
			}
			if report.ChecksRun != tc.completed || len(report.Findings) != len(tc.findings) || report.ExitCode() != tc.exitCode {
				t.Errorf("report = %+v, exit code = %d, want %d", report, report.ExitCode(), tc.exitCode)
			}
			if tc.err != nil {
				wantError := entity.GuardError{Guard: guard.ID, Path: guard.ManifestPath, Message: tc.err.Error()}
				if !reflect.DeepEqual(report.Errors, []entity.GuardError{wantError}) {
					t.Errorf("errors = %+v, want %+v", report.Errors, wantError)
				}
			}
		})
	}
}

func TestRunContinuesAfterInvalidDefinition(t *testing.T) {
	invalid := entity.GuardError{Guard: "broken", Path: "guards/broken/vaibe.yaml", Message: "invalid definition"}
	checks := &stubChecks{
		definitions: []entity.Guard{{ID: "valid"}},
		problems:    []entity.GuardError{invalid, {Path: "vaibe.yaml", Message: "missing dependency"}},
	}
	report := Run(t.Context(), instanceRoot("root"), checks, "nested")
	want := []CheckResult{{Guard: "broken", Path: invalid.Path, Status: "incomplete"}, {Guard: "valid", Status: "passed"}}
	if !reflect.DeepEqual(report.Checks, want) || report.ChecksRun != 1 || report.ExitCode() != 2 {
		t.Fatalf("report = %+v, want checks %+v, one completed check and exit code 2", report, want)
	}
}

type instanceRoot string

func (root instanceRoot) Find(string) (string, error) { return string(root), nil }

type stubChecks struct {
	definitions []entity.Guard
	problems    []entity.GuardError
	findings    []entity.GuardFinding
	err         error
}

func (stub *stubChecks) Discover(string) ([]entity.Guard, []entity.GuardError) {
	return stub.definitions, stub.problems
}

func (stub *stubChecks) Check(context.Context, string, entity.Guard) ([]entity.GuardFinding, error) {
	return stub.findings, stub.err
}

func TestNoChecksIsIncomplete(t *testing.T) {
	r := Run(t.Context(), instanceRoot("root"), &stubChecks{}, "root")
	if r.ExitCode() != 2 || len(r.Errors) != 1 || r.Errors[0].Recommendation != "review" {
		t.Fatal(r)
	}
}
