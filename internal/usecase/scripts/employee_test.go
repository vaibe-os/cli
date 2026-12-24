package scripts

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const sampleDir = "projects/demo/tasks/001-review"
const trackerHost = "https://tracker.test"
const op = "9b8de718-b921-4cb2-a6e3-0ca5305a85bb"

func loadTest(path string) (Record, error) {
	if path == sampleDir+"/vaibe.yaml" {
		return Record{"schema": Record{"kind": "Task"}, "project": "demo", "id": "001", "external_links": []any{
			Record{"source": "requests", "id": "KOS-1"}, Record{"source": "fixes", "id": "BUH-1"}, Record{"source": "fixes", "id": "BUH-1"}, Record{"source": "missing", "id": "BROKEN"}, Record{"source": "other", "id": "X-1"}, Record{"source": "empty", "id": "Y-1"},
		}}, nil
	}
	if path != "projects/demo/vaibe.yaml" {
		return nil, errors.New("wrong project")
	}
	return Record{"schema": Record{"kind": "Project"}, "external_sources": Record{
		"requests": Record{"provider": "youtrack", "project": "KOS", "host": trackerHost},
		"fixes":    Record{"provider": "youtrack", "project": "BUH", "host": trackerHost},
		"other":    Record{"provider": "missing"},
		"empty":    Record{"provider": "youtrack", "host": trackerHost},
	}}, nil
}

type tracker struct {
	t                 *testing.T
	status            string
	revision          float64
	deny, lost, stale bool
	logs, search      []any
	writes, reads     int
}

func (m *tracker) Get(_ context.Context, provider, origin, path string) (any, error) {
	if provider != "youtrack" || origin != trackerHost {
		m.t.Fatal("wrong origin")
	}
	switch {
	case strings.HasPrefix(path, "/api/users/me?"):
		return Record{"login": "sam"}, nil
	case strings.Contains(path, "/comments?"):
		if m.deny {
			return nil, errors.New("http_403")
		}
		if strings.Contains(path, "$skip=0") {
			return m.logs, nil
		}
		return []any{}, nil
	case strings.HasPrefix(path, "/api/issues?"):
		return m.search, nil
	case strings.HasPrefix(path, "/api/admin/projects/BUH?"):
		return Record{"id": "0-1", "shortName": "BUH"}, nil
	case strings.HasPrefix(path, "/api/issues/BUH-2?"):
		return m.search[0], nil
	case strings.HasPrefix(path, "/api/issues/KOS-1?"):
		return Record{"idReadable": "KOS-1", "project": Record{"shortName": "KOS"}}, nil
	case strings.HasPrefix(path, "/api/issues/BUH-1?"):
		m.reads++
		if m.stale && m.reads == 2 {
			m.revision++
		}
		return Record{"idReadable": "BUH-1", "project": Record{"shortName": "BUH"}, "updated": m.revision, "customFields": []any{Record{"$type": "StateIssueCustomField", "name": "State", "value": Record{"name": m.status}}}}, nil
	}
	m.t.Fatalf("unexpected read %s", path)
	return nil, nil
}
func (m *tracker) PostIssue(_ context.Context, origin, path string, payload Record) (any, error) {
	m.writes++
	if m.deny {
		return nil, errors.New("http_403")
	}
	if origin != trackerHost {
		m.t.Fatal("wrong server")
	}
	switch {
	case strings.HasPrefix(path, "/api/issues/BUH-1?"):
		if len(payload) != 1 {
			m.t.Fatal("unrelated change")
		}
		m.status = read(manifest(payload["customFields"].([]Record)[0], "value"), "name")
		m.revision++
	case strings.HasPrefix(path, "/api/issues/BUH-1/comments?"):
		m.logs = []any{Record{"id": "3-5", "text": payload["text"], "author": Record{"login": "sam"}, "created": float64(36720000)}}
	case strings.HasPrefix(path, "/api/issues?"):
		m.search = []any{Record{"idReadable": "BUH-2", "summary": payload["summary"], "project": Record{"shortName": "BUH"}, "description": payload["description"], "reporter": Record{"login": "sam"}}}
	default:
		m.t.Fatal(path)
	}
	if m.lost {
		return nil, errors.New("timeout")
	}
	return Record{"idReadable": "BUH-2"}, nil
}
func TestIndependentStatus(t *testing.T) {
	for _, test := range []struct {
		resolution      string
		updated         int64
		stale, conflict bool
		writes          int
	}{
		{"", 0, false, true, 0}, {"keep", 5, false, false, 0}, {"send", 5, false, false, 1}, {"rebase", 5, false, false, 1}, {"send", 4, false, true, 0}, {"rebase", 5, true, true, 0},
	} {
		m := &tracker{t: t, revision: 5, status: "Testing", stale: test.stale}
		x := Change{Action: "status", Source: "fixes", ID: "BUH-1", Actor: "sam", Base: "Open", Current: "Testing", Desired: "Fixed", Resolution: test.resolution, Updated: test.updated}
		r, e := x.Apply(t.Context(), sampleDir, loadTest, m, true, nil)
		if (e != nil) != test.conflict || m.writes != test.writes || r["base"] != "Open" || r["desired"] != "Fixed" || test.conflict && r["conflict"] != true {
			t.Fatal(test, r, e)
		}
		if m.writes == 1 && m.status != "Fixed" {
			t.Fatal(m.status)
		}
	}
	m := &tracker{t: t, revision: 5, status: "Open", deny: true}
	x := Change{Action: "status", Source: "fixes", ID: "BUH-1", Actor: "sam", Base: "Open", Desired: "Fixed"}
	if _, e := x.Apply(t.Context(), sampleDir, loadTest, m, false, nil); e != nil || m.writes != 0 {
		t.Fatal("preview")
	}
	if _, e := x.Apply(t.Context(), sampleDir, loadTest, m, true, nil); e == nil || m.status != "Open" {
		t.Fatal("denied")
	}
	x.Actor = "other"
	if _, e := x.Apply(t.Context(), sampleDir, loadTest, m, true, nil); e == nil || m.writes != 1 {
		t.Fatal("identity")
	}
}
func TestFindBeforeRetry(t *testing.T) {
	for _, action := range []string{"fix", "comment"} {
		m := &tracker{t: t, lost: true}
		x := Change{Action: action, Source: "requests", ID: "KOS-1", Actor: "sam", Target: "fixes", Title: "Fix", Text: "details", Operation: op}
		if action == "comment" {
			x.ID = "BUH-1"
			x.Source = "fixes"
		}
		requests := 0
		submit := func() (Record, error) {
			return x.Apply(t.Context(), sampleDir, loadTest, m, true, func(host, key string) error {
				requests++
				if requests > 1 || key != op || host != trackerHost {
					t.Fatal("duplicate reservation")
				}
				return nil
			})
		}
		_, _ = submit()
		r, e := submit()
		if e != nil || m.writes != 1 || r["author"] != "sam" {
			t.Fatal(r, e)
		}
		if action == "fix" {
			if r["id"] != "BUH-2" {
				t.Fatal("lost issue")
			}
			m.search[0].(Record)["description"] = "KOS-1"
			r, e = submit()
			if e == nil || r["candidates"] == nil || m.writes != 1 {
				t.Fatal("existing issue ignored", r, e)
			}
		}
	}
}
func TestReadComments(t *testing.T) {
	links, e := Links(sampleDir, "youtrack", loadTest)
	if e != nil || len(links) != 5 || links[2]["error"] != "unknown_source" || links[3]["error"] != "unsupported_provider" || links[4]["error"] != "incomplete_source_or_link" {
		t.Fatal(links, e)
	}
	m := &tracker{t: t, logs: []any{Record{"id": "3-1", "text": "confirmed", "created": float64(36720000), "author": Record{"login": "sam"}}}}
	r := Discussion(t.Context(), m, links[0])
	if r["comments_verified"] != true || r["comments"].([]Record)[0]["created"] != "1970-01-01T10:12:00Z" {
		t.Fatal(r)
	}
	m.deny = true
	r = Discussion(t.Context(), m, links[0])
	if r["comments_error"] != "http_403" || r["data"] == nil {
		t.Fatal(r)
	}
	if _, e = Links("projects/demo/tasks/000-archive/001-review", "youtrack", loadTest); e == nil {
		t.Fatal("archive")
	}
}
