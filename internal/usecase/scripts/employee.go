package scripts

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Change is read from private stdin. The task and source determine the origin.
// For a fix, ID and Source identify the original request, Target the destination.
type Change struct {
	Action, Source, ID, Actor, Target, Title, Text, Operation string
	Base, Desired, Resolution, Current                        string
	Updated                                                   int64
}

func (x Change) Apply(ctx context.Context, dir string, load Manifest, api EmployeeAPI, confirm bool, reserve Reserve) (Record, error) {
	links, err := Links(dir, "youtrack", load)
	if err != nil {
		return nil, err
	}
	var item Record
	for _, l := range links {
		if read(l, "source") == x.Source && read(l, "id") == x.ID && l["error"] == nil {
			item = l
		}
	}
	if item == nil || x.Actor == "" {
		return nil, errors.New("expected a linked issue and employee login")
	}
	origin := read(item, "host")
	me, err := api.Get(ctx, "youtrack", origin, "/api/users/me?fields=login")
	if err != nil {
		return nil, err
	}
	person, _ := me.(Record)
	if read(person, "login") != x.Actor {
		return nil, errors.New("employee login mismatch")
	}
	issue, err := readIssue(ctx, api, item)
	if err != nil {
		return nil, err
	}
	if x.Action == "status" {
		return x.status(ctx, api, item, issue, confirm)
	}
	if x.Action != "fix" && x.Action != "comment" {
		return nil, errors.New("expected fix, comment or status")
	}
	key, e := uuid.Parse(x.Operation)
	if e != nil || key.String() != x.Operation || key == uuid.Nil || strings.TrimSpace(x.Text) == "" {
		return nil, errors.New("provide text and a stable operation UUID")
	}
	if x.Action == "comment" {
		return x.comment(ctx, api, origin, confirm, reserve)
	}
	project, err := load("projects/" + strings.Split(dir, "/")[1] + "/vaibe.yaml")
	if err != nil {
		return nil, err
	}
	target := manifest(manifest(project, "external_sources"), x.Target)
	short := read(target, "project")
	if !alias.MatchString(x.Target) || read(target, "provider") != "youtrack" || read(target, "host") != origin || !validProject(short) || strings.TrimSpace(x.Title) == "" {
		return nil, errors.New("provide a title and configured target project on the same origin")
	}
	return x.fix(ctx, api, origin, short, confirm, reserve)
}

func validProject(p string) bool {
	return segment.MatchString(p) && !strings.Contains(p, ".") && strings.ContainsAny(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
}

func readIssue(ctx context.Context, api Reader, item Record) (Record, error) {
	result := Fetch(ctx, api, "youtrack", item)
	if err := read(result, "error"); err != "" {
		return nil, errors.New(err)
	}
	data, _ := result["data"].(Record)
	if read(data, "idReadable") != read(item, "id") || read(manifest(data, "project"), "shortName") != read(item, "project") {
		return nil, errors.New("unexpected issue")
	}
	return data, nil
}

func state(issue Record) (string, string, int64, error) {
	fields, _ := issue["customFields"].([]any)
	var name, value string
	for _, f := range fields {
		field, _ := f.(Record)
		kind := read(field, "$type")
		if kind == "StateMachineIssueCustomField" || kind == "StateIssueCustomField" && name != "" {
			return "", "", 0, errors.New("ambiguous or workflow-managed state")
		}
		if kind == "StateIssueCustomField" {
			name = read(field, "name")
			value = read(manifest(field, "value"), "name")
		}
	}
	updated, _ := issue["updated"].(float64)
	if value == "" || name == "" || updated <= 0 {
		return "", "", 0, errors.New("no verifiable editable state")
	}
	return name, value, int64(updated), nil
}

func (x Change) status(ctx context.Context, api EmployeeAPI, item, issue Record, confirm bool) (Record, error) {
	field, current, updated, err := state(issue)
	if err != nil {
		return nil, err
	}
	if x.Base == "" || strings.TrimSpace(x.Desired) == "" {
		return nil, errors.New("provide base and desired status")
	}
	r := Record{"id": x.ID, "base": x.Base, "current": current, "desired": x.Desired, "updated": updated, "sent": false}
	staleChoice := x.Resolution != "" && (x.Current != current || x.Updated != updated)
	needsDecision := x.Resolution == "" && current != x.Base && current != x.Desired
	if staleChoice || needsDecision {
		r["conflict"] = true
		return r, errors.New("review the latest state before choosing keep, send or rebase")
	}
	if current == x.Desired || x.Resolution == "keep" {
		return r, nil
	}
	if x.Resolution != "" && x.Resolution != "send" && x.Resolution != "rebase" {
		return r, errors.New("unknown resolution")
	}
	if !confirm {
		return r, nil
	}
	if x.Resolution == "rebase" {
		fresh, e := readIssue(ctx, api, item)
		if e != nil {
			return r, e
		}
		n, v, u, e := state(fresh)
		if e != nil {
			return r, e
		}
		if n != field || v != current || u != updated {
			r["conflict"] = true
			r["current"] = v
			r["updated"] = u
			return r, errors.New("changed again during rebase")
		}
	}
	patch := Record{"customFields": []Record{{"name": field, "$type": "StateIssueCustomField", "value": Record{"name": x.Desired}}}}
	_, writeErr := api.PostIssue(ctx, read(item, "host"), "/api/issues/"+x.ID+"?fields=idReadable", patch)
	delete(r, "sent")
	fresh, e := readIssue(ctx, api, item)
	if e != nil {
		return r, errors.New("write unverified: refresh before retry")
	}
	_, actual, revision, e := state(fresh)
	if e != nil {
		return r, e
	}
	r["current"] = actual
	r["updated"] = revision
	if writeErr != nil {
		return r, fmt.Errorf("write unconfirmed: %w", writeErr)
	}
	if actual != x.Desired {
		return r, errors.New("state not confirmed")
	}
	r["sent"] = true
	return r, nil
}

func (x Change) comment(ctx context.Context, api EmployeeAPI, origin string, confirm bool, reserve Reserve) (Record, error) {
	text := x.Text + "\n\n[vaibe:" + x.Operation + "]"
	find := func() (Record, error) {
		rows, e := comments(ctx, api, origin, x.ID)
		if e != nil {
			return nil, e
		}
		for _, row := range rows {
			if strings.Contains(read(row, "text"), "[vaibe:"+x.Operation+"]") {
				if read(row, "author") != x.Actor || read(row, "text") != text {
					return nil, errors.New("comment operation conflict")
				}
				return row, nil
			}
		}
		return nil, nil
	}
	row, err := find()
	if row != nil || err != nil {
		return row, err
	}
	if !confirm {
		return Record{"id": x.ID, "preview": text}, nil
	}
	if err = reserve(origin, x.Operation); err != nil {
		return nil, err
	}
	_, writeErr := api.PostIssue(ctx, origin, "/api/issues/"+x.ID+"/comments?fields=id", Record{"text": text})
	row, err = find()
	if err != nil || row == nil {
		return nil, errors.Join(errors.New("comment unverified, reconcile before retry"), err, writeErr)
	}
	return row, nil
}

func (x Change) fix(ctx context.Context, api EmployeeAPI, origin, short string, confirm bool, reserve Reserve) (Record, error) {
	marker := "[vaibe:" + x.Operation + "]"
	body := x.Text + "\n\n" + x.ID + " " + marker
	// Search by the client request, including tickets created outside this workflow.
	query := url.QueryEscape("project: " + short + " " + x.ID)
	path := "/api/issues?fields=idReadable,summary,description,project(shortName),reporter(login)&$top=100&query=" + query
	raw, err := api.Get(ctx, "youtrack", origin, path)
	if err != nil {
		return nil, err
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) >= 100 {
		return nil, errors.New("incomplete search, inspect the target project")
	}
	var matches []string
	for _, v := range rows {
		row, _ := v.(Record)
		if read(manifest(row, "project"), "shortName") != short || read(row, "idReadable") == "" {
			return nil, errors.New("invalid search result")
		}
		if strings.Contains(read(row, "description"), marker) {
			if read(row, "description") != body || read(row, "summary") != x.Title || read(manifest(row, "reporter"), "login") != x.Actor {
				return nil, errors.New("fix operation conflict")
			}
			return x.verifyFix(ctx, api, origin, short, read(row, "idReadable"), body)
		}
		matches = append(matches, read(row, "idReadable"))
	}
	if len(matches) > 0 {
		return Record{"candidates": matches, "source": x.Target}, errors.New("verify candidates before linking, no issue created")
	}
	if !confirm {
		return Record{"project": short, "summary": x.Title, "description": body}, nil
	}
	raw, err = api.Get(ctx, "youtrack", origin, "/api/admin/projects/"+short+"?fields=id,shortName")
	if err != nil {
		return nil, err
	}
	project, _ := raw.(Record)
	if read(project, "shortName") != short || read(project, "id") == "" {
		return nil, errors.New("target project mismatch")
	}
	if err = reserve(origin, x.Operation); err != nil {
		return nil, err
	}
	raw, err = api.PostIssue(ctx, origin, "/api/issues?fields=idReadable", Record{"project": Record{"id": project["id"]}, "summary": x.Title, "description": body})
	if err != nil {
		return nil, fmt.Errorf("verify by operation before retry: %w", err)
	}
	created, _ := raw.(Record)
	return x.verifyFix(ctx, api, origin, short, read(created, "idReadable"), body)
}

func (x Change) verifyFix(ctx context.Context, api EmployeeAPI, origin, short, id, body string) (Record, error) {
	issue, err := readIssue(ctx, api, Record{"host": origin, "project": short, "id": id})
	if err != nil {
		return nil, err
	}
	if read(issue, "description") != body || read(issue, "summary") != x.Title || read(manifest(issue, "reporter"), "login") != x.Actor {
		return nil, errors.New("fix could not be verified")
	}
	return Record{"source": x.Target, "id": id, "author": x.Actor}, nil
}
