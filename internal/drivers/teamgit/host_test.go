package teamgit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"vaibe-os/cli/internal/entity"
)

func TestGitLab(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/api/v4/user" {
			if r.Header.Get("PRIVATE-TOKEN") != "panel" {
				t.Error("wrong panel identity")
			}
			fmt.Fprint(w, `{"id":2,"state":"active"}`)
			return
		}
		if r.Header.Get("PRIVATE-TOKEN") != "service" {
			t.Error("wrong service identity")
		}
		switch path {
		case "/api/v4/projects/acme/team":
			fmt.Fprintf(w, `{"id":17,"http_url_to_repo":"https://%s/acme/team.git","default_branch":"main"}`, r.Host)
		case "/api/v4/projects/17/members/all/2":
			fmt.Fprint(w, `{"id":2,"username":"alice","access_level":40,"state":"active"}`)
		case "/api/v4/projects/17/merge_requests":
			if r.Method == "POST" {
				posts.Add(1)
				w.WriteHeader(503)
				return
			}
			if r.URL.Query().Get("source_branch") != "vaibe/message-101" {
				t.Error("wrong source branch")
			}
			if posts.Load() == 0 {
				fmt.Fprint(w, "[]")
			} else {
				fmt.Fprint(w, `[{"source_project_id":17,"iid":9}]`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	h, e := NewHost(server.URL, "service")
	if e != nil {
		t.Fatal(e)
	}
	h.client.Transport = server.Client().Transport
	c := t.Context()
	if uid, e := h.Identify(c, "panel"); uid != 2 || e != nil {
		t.Fatal(uid, e)
	}
	if p, e := h.Project(c, server.URL+"/acme/team"); e != nil || p.ID != 17 {
		t.Fatal(p, e)
	}
	if _, e := h.Project(c, "https://outside.invalid/acme/repo"); e != entity.Invalid {
		t.Fatal(e)
	}
	if u, e := h.Member(c, 17, 2); e != nil || u.Level != 40 {
		t.Fatal(u, e)
	}
	if _, e := h.Member(c, 17, 3); e != entity.Denied {
		t.Fatal(e)
	}
	if _, e := h.Publish(c, 17, 101, true); e == nil {
		t.Fatal("unexpected success")
	}
	if id, e := h.Publish(c, 17, 101, false); id != 9 || e != nil || posts.Load() != 1 {
		t.Fatal(id, e, posts.Load())
	}
}
