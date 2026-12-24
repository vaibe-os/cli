package scripts

import "context"

// EmployeeAPI is never passed to a package script.
type EmployeeAPI interface {
	Reader
	PostIssue(context.Context, string, string, Record) (any, error)
}

// Reserve persists an attempt before a non-idempotent write.
type Reserve func(origin, operation string) error
