package extensionhttp

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type round func(*http.Request) (*http.Response, error)

func (f round) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCredentialsAndRedirect(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const token = "test-private-token"
	if e := Store("gitlab", "https://example.test", token, false); e != nil {
		t.Fatal(e)
	}
	if e := Store("gitlab", "https://example.test", "other", false); e == nil {
		t.Fatal("unexpected rotation")
	}
	calls := 0
	c := Client{Transport: round(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer "+token || r.Method != "GET" || r.Host != "example.test" {
			t.Fatal("request scope")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	for _, origin := range []string{"https://example.test", "https://example.test@other.test", "http://example.test", "https://other.test"} {
		if _, e := c.Get(t.Context(), "gitlab", origin, "/api/v4/projects"); e == nil || strings.Contains(e.Error(), token) {
			t.Fatal("unexpected success or disclosure")
		}
	}
	if calls != 1 {
		t.Fatalf("unexpected requests: %d", calls)
	}
	if e := os.Chmod(filepath.Join(home, ".config/vaibe/secrets.yml"), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Get(t.Context(), "gitlab", "https://example.test", "/api/v4/projects"); e == nil || calls != 1 {
		t.Fatal("insecure file accepted")
	}
}

func TestEmployeeRequest(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const host = "https://tracker.test"
	if err := Store("youtrack", host, "private-test-token", false); err != nil {
		t.Fatal(err)
	}
	calls := 0
	c := Client{Transport: round(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Host != "tracker.test" || r.Header.Get("Authorization") != "Bearer private-test-token" {
			t.Fatal("wrong origin or credential")
		}
		if r.Method == "GET" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]"))}, nil
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.URL.Path != "/api/issues/TEST-1/comments" {
			t.Fatal(r.Method, r.URL)
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"id":"0-1"}`))}, nil
	})}
	for _, path := range []string{"/api/admin/projects", "/api/issues/../users", "/api/issuesx"} {
		if _, err := c.PostIssue(t.Context(), host, path, map[string]any{}); err == nil {
			t.Fatal(path)
		}
	}
	if _, err := c.Get(t.Context(), "youtrack", host, "/api/issues/TEST-1/comments"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PostIssue(t.Context(), host, "/api/issues/TEST-1/comments?fields=id", map[string]any{"text": "test"}); err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
}
