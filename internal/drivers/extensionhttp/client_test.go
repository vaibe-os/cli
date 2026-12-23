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
