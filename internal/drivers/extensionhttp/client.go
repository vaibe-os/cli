package extensionhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

var issueWrite = regexp.MustCompile(`^/api/issues(?:/[A-Za-z0-9_-]+-[1-9][0-9]*(?:/comments)?)?\?fields=(id|idReadable)$`)
var validOrigin = regexp.MustCompile(`^https://[a-zA-Z0-9][a-zA-Z0-9.-]*(:[0-9]{1,5})?$`)
var tokenPattern = regexp.MustCompile(`^[!-~]+$`)

func server(origin string) (string, error) {
	u, e := url.Parse(origin)
	if e != nil || !validOrigin.MatchString(origin) || u.Port() == "0" || strings.Contains(u.Host, "..") {
		return "", errors.New("expected an HTTPS origin")
	}
	if u.Port() != "" {
		port, e := strconv.Atoi(u.Port())
		if e != nil || port < 1 || port > 65535 {
			return "", errors.New("invalid port")
		}
	}
	for _, label := range strings.Split(u.Hostname(), ".") {
		if len(label) < 1 || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", errors.New("invalid host")
		}
	}
	key := strings.ToLower(u.Host)
	return strings.TrimSuffix(key, ":443"), nil
}
func config() (string, map[string]any, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", nil, e
	}
	dir := filepath.Join(home, ".config", "vaibe")
	file := filepath.Join(dir, "secrets.yml")
	cfg := map[string]any{}
	s, e := os.Lstat(file)
	if os.IsNotExist(e) {
		return file, cfg, nil
	}
	real, err := filepath.EvalSymlinks(file)
	if e != nil || err != nil || real != file || !s.Mode().IsRegular() || runtime.GOOS != "windows" && (s.Mode().Perm()&0077 != 0 || !privateOwner(s, true)) || s.Size() > 1<<20 {
		return "", nil, errors.New("unsafe credentials file")
	}
	b, e := os.ReadFile(file)
	if e != nil || yaml.Unmarshal(b, &cfg) != nil || cfg == nil {
		return "", nil, errors.New("cannot read credentials")
	}
	return file, cfg, nil
}
func Store(provider, origin, token string, replace bool) error {
	key, e := server(origin)
	if e != nil {
		return e
	}
	if !tokenPattern.MatchString(token) || len(token) > 8192 {
		return errors.New("invalid token")
	}
	file, _, e := config()
	if e != nil {
		return e
	}
	dir := filepath.Dir(file)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	real, e := filepath.EvalSymlinks(dir)
	s, statErr := os.Stat(dir)
	if e != nil || statErr != nil || real != dir || runtime.GOOS != "windows" && (s.Mode().Perm()&0022 != 0 || !privateOwner(s, false)) {
		return errors.New("unsafe configuration directory")
	}
	lock, e := os.OpenFile(file+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	lock.Close()
	defer os.Remove(file + ".lock")
	_, cfg, e := config()
	if e != nil {
		return e
	}
	hosts, ok := cfg[provider].(map[string]any)
	if !ok {
		if _, present := cfg[provider]; present {
			return errors.New("invalid server map")
		}
		hosts = map[string]any{}
		cfg[provider] = hosts
	}
	if old, ok := hosts[key]; ok && old != token && !replace {
		return errors.New("already configured, use --replace for rotation")
	}
	hosts[key] = token
	b, e := yaml.Marshal(cfg)
	if e != nil || len(b) > 1<<20 {
		return errors.New("invalid credentials file")
	}
	f, e := os.CreateTemp(dir, ".login-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e = errors.Join(e, f.Close()); e != nil {
		return e
	}
	return os.Rename(f.Name(), file)
}

type Client struct{ Transport http.RoundTripper }

func (c Client) Get(ctx context.Context, provider, origin, endpoint string) (any, error) {
	return c.request(ctx, provider, origin, endpoint, nil)
}

// PostIssue is only called by the explicit employee workflow. Extension scripts
// receive the read capability even when the user has permission to write.
func (c Client) PostIssue(ctx context.Context, origin, endpoint string, payload map[string]any) (any, error) {
	if payload == nil || !issueWrite.MatchString(endpoint) {
		return nil, errors.New("invalid issue request")
	}
	return c.request(ctx, "youtrack", origin, endpoint, payload)
}

func (c Client) request(ctx context.Context, provider, origin, endpoint string, payload map[string]any) (any, error) {
	key, e := server(origin)
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(endpoint, "/api/") || strings.ContainsAny(endpoint, "#\\\r\n") {
		return nil, errors.New("invalid endpoint")
	}
	_, cfg, e := config()
	if e != nil {
		return nil, e
	}
	servers, _ := cfg[provider].(map[string]any)
	token, _ := servers[key].(string)
	if !tokenPattern.MatchString(token) || len(token) > 8192 {
		return nil, errors.New("login_required")
	}
	method := "GET"
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil || len(b) > 2<<20 {
			return nil, errors.New("invalid payload")
		}
		body = bytes.NewReader(b)
		method = "POST"
	}
	req, e := http.NewRequestWithContext(ctx, method, origin+endpoint, body)
	if e != nil {
		return nil, errors.New("invalid endpoint")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	transport := c.Transport
	if transport == nil {
		transport = &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 65536}
	}
	client := http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("request_failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && !(payload != nil && res.StatusCode == 201) {
		return nil, fmt.Errorf("http_%d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	var data any
	if e != nil || len(b) > 2<<20 || bytes.Contains(b, []byte(token)) || json.Unmarshal(b, &data) != nil || data == nil {
		return nil, errors.New("invalid_response")
	}
	switch data.(type) {
	case map[string]any:
		return data, nil
	case []any:
		if provider == "youtrack" && payload == nil {
			return data, nil
		}
	}
	return nil, errors.New("invalid_response")
}
