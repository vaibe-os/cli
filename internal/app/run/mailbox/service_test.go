//go:build linux || darwin

package mailbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type round func(*http.Request) (*http.Response, error)

func (f round) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPublicationAndReconciliation(t *testing.T) {
	base, head := strings.Repeat("1", 40), strings.Repeat("2", 40)
	const instance = "00000000-0000-4000-8000-000000000001"
	const branch = "mailbox/00000000-0000-4000-8000-000000000002/00000000-0000-4000-8000-000000000003"
	users := []obj{{"id": 1, "username": "bot", "state": "active", "access_level": 30}, {"id": 2, "username": "maya", "state": "active", "access_level": 30}, {"id": 3, "username": "lee", "state": "active", "access_level": 50}}
	rows := []obj{}
	posts := 0
	private := true
	created := false
	g := &service{origin: "https://example.test", bot: "bot", id: 12, secret: "not-an-actual-token"}
	g.transport = round(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("PRIVATE-TOKEN") != g.secret || r.Host != "example.test" {
			t.Fatal("wrong origin or authorization")
		}
		route := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/12")
		var result any
		status := 200
		switch {
		case route == "":
			visibility := "private"
			if !private {
				visibility = "public"
			}
			result = obj{"id": 12, "visibility": visibility, "default_branch": "main"}
		case route == "/api/v4/user":
			result = users[0]
		case route == "/api/v4/users":
			for _, u := range users {
				if u["username"] == r.URL.Query().Get("username") {
					result = []obj{u}
				}
			}
		case strings.HasPrefix(route, "/members/all/"):
			result = users[int(route[len(route)-1]-'1')]
		case route == "/repository/branches/main":
			result = obj{"name": "main", "commit": obj{"id": base}}
		case route == "/repository/files/vaibe.yaml":
			result = obj{"file_path": "vaibe.yaml", "commit_id": base, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte("schema: {kind: Instance}\nnetwork: {id: " + instance + "}"))}
		case route == "/repository/branches/"+branch:
			if created {
				result = obj{"name": branch, "commit": obj{"id": head}}
			} else {
				status = 404
			}
		case route == "/merge_requests" && r.Method == "GET":
			result = rows
		case route == "/repository/commits" && r.Method == "POST":
			var data obj
			if json.NewDecoder(r.Body).Decode(&data) != nil || data["branch"] != branch || data["allow_empty"] != true || data["start_sha"] != base {
				t.Fatal("unexpected commit")
			}
			posts++
			created = true
			result = obj{"id": head, "parent_ids": []string{base}}
		case route == "/merge_requests" && r.Method == "POST":
			var data obj
			if json.NewDecoder(r.Body).Decode(&data) != nil || !strings.HasPrefix(field(data, "title"), "Draft:") || data["squash"] != true || data["remove_source_branch"] != true {
				t.Fatal("unexpected draft")
			}
			posts++
			data["iid"] = 4
			data["author"] = users[0]
			data["assignee"] = users[1]
			data["reviewers"] = users[2:]
			data["source_project_id"] = 12
			data["target_project_id"] = 12
			data["draft"] = true
			data["state"] = "opened"
			data["sha"] = head
			result = data
			rows = append(rows, data)
		default:
			t.Fatalf("unexpected request %s", route)
		}
		b, _ := json.Marshal(result)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})
	s := session{git: g, head: base, instance: instance, reviewer: "lee"}
	ctx := t.Context()
	private = false
	if _, e := s.destination(ctx, branch, "maya"); e == nil {
		t.Fatal("allowed public project")
	}
	private = true
	created = true
	if _, e := s.destination(ctx, branch, "maya"); e == nil {
		t.Fatal("adopted orphan")
	}
	created = false
	d, e := s.destination(ctx, branch, "maya")
	if e != nil {
		t.Fatal(e)
	}
	result, e := s.create(ctx, d, branch, "description")
	if e != nil || result["reused"] != false {
		t.Fatalf("%v %v", result, e)
	}
	d, e = s.destination(ctx, branch, "maya")
	if e != nil || d.prior["reused"] != true || posts != 2 {
		t.Fatalf("retry %v %v", d, e)
	}
	t.Run("core workflow", func(t *testing.T) {
		saved := rows
		defer func() { rows = saved }()
		rows = []obj{}
		created = false
		posts = 0
		fresh := session{git: g, head: base}
		exercisePublication(t, &fresh, &posts)
	})
	rows[0]["author"] = users[1]
	if _, e = s.destination(ctx, branch, "maya"); e == nil {
		t.Fatal("foreign draft accepted")
	}
}

func TestMailboxReadAndJournal(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	if e := os.Chmod(state, 0700); e != nil {
		t.Fatal(e)
	}
	j, e := openJournal(state, root, "instance")
	if e != nil {
		t.Fatal(e)
	}
	defer j.close()
	if _, e = openJournal(state, root, "instance"); e == nil {
		t.Fatal("second lock acquired")
	}
	if e = j.set("sender", "message", "publishing", 0); e != nil {
		t.Fatal(e)
	}
	if phase, _, e := j.get("sender", "message"); e != nil || phase != "publishing" {
		t.Fatal("missing receipt")
	}
	dir := filepath.Join(root, "members/maya")
	if e = os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "vaibe.yaml"), []byte("schema: {kind: Member, version: 1.0}\nusername: maya\nrole: internal\ncontacts: [{channel: gitlab, contact: maya}]"), 0600); e != nil {
		t.Fatal(e)
	}
	const member = "00000000-0000-4000-8000-000000000004"
	const device = "00000000-0000-4000-8000-000000000005"
	d := obj{"members": []any{obj{"id": member, "name": "maya"}}, "devices": []any{obj{"member_id": member, "device_id": device}}}
	if name, e := recipient(root, d, member); e != nil || name != "maya" {
		t.Fatalf("recipient %q %v", name, e)
	}
	d["devices"] = []any{}
	if _, e = recipient(root, d, member); e == nil {
		t.Fatal("inactive recipient")
	}
	s := session{invoke: func(context.Context, any, ...string) error { return invalid }}
	if s.check(t.Context()) == nil {
		t.Fatal("no server")
	}
}

func TestPendingReceiptHasNoMergeRequestID(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	j, err := openJournal(dir, t.TempDir(), "instance")
	if err != nil {
		t.Fatal(err)
	}
	defer j.close()
	for _, phase := range []string{"publishing", "model_started"} {
		if err := j.set("sender", "message", phase, 0); err != nil {
			t.Fatal(err)
		}
		var missing bool
		if err := j.db.QueryRow("SELECT iid IS NULL FROM receipts").Scan(&missing); err != nil || !missing {
			t.Fatalf("expected NULL pending receipt id: %v", err)
		}
	}
}
