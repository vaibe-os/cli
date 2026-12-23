package scripts

import (
	"context"
	"testing"
)

type mock struct {
	calls    int
	endpoint string
}

func (m *mock) Get(_ context.Context, provider, origin, endpoint string) (any, error) {
	m.calls++
	m.endpoint = endpoint
	return Record{}, nil
}
func TestOnlyBoundIssues(t *testing.T) {
	dir := "projects/Example/tasks/001-Example"
	task := Record{"schema": Record{"kind": "Task"}, "id": "001", "project": "Example"}
	source := Record{"provider": "gitlab", "project": "team/app", "host": "https://example.test"}
	project := Record{"schema": Record{"kind": "Project"}, "external_sources": Record{"delivery": source}}
	get := func(f string) (Record, error) {
		if f == dir+"/vaibe.yaml" {
			return task, nil
		}
		return project, nil
	}
	links, e := Links(dir, "gitlab", get)
	if e != nil || len(links) != 0 {
		t.Fatal("empty links")
	}
	link := Record{"source": "delivery", "id": "5"}
	task["external_links"] = []any{link, link}
	links, e = Links(dir, "gitlab", get)
	if e != nil || len(links) != 1 {
		t.Fatal("duplicate issue")
	}
	m := new(mock)
	Fetch(t.Context(), m, "gitlab", links[0])
	if m.endpoint != "/api/v4/projects/team%2Fapp/issues/5" {
		t.Fatal(m.endpoint)
	}
	links[0]["id"] = "../secrets"
	Fetch(t.Context(), m, "gitlab", links[0])
	if m.calls != 1 {
		t.Fatal("invalid id reached transport")
	}
	if _, e = Links("projects/../tasks/001-Example", "gitlab", get); e == nil {
		t.Fatal("path traversal")
	}
}
