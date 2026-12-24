package teamgit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"vaibe-os/cli/internal/entity"
)

type Host struct {
	Origin, Token string
	client        *http.Client
}

func NewHost(origin, token string) (*Host, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || origin != "https://"+u.Host || token == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("set VAIBE_GITLAB to an HTTPS origin and VAIBE_GITLAB_TOKEN to its service token")
	}
	return &Host{origin, token, &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (h *Host) call(c context.Context, path, token string, data any, out any) error {
	method := "GET"
	var body io.Reader
	if data != nil {
		b, e := json.Marshal(data)
		if e != nil {
			return e
		}
		method = "POST"
		body = bytes.NewReader(b)
	}
	r, e := http.NewRequestWithContext(c, method, h.Origin+"/api/v4"+path, body)
	if e != nil {
		return e
	}
	r.Header.Set("PRIVATE-TOKEN", token)
	r.Header.Set("Content-Type", "application/json")
	res, e := h.client.Do(r)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403, 404:
		return entity.Denied
	case 409:
		return entity.Conflict
	}
	if res.StatusCode/100 != 2 {
		return errors.New("GitLab unavailable")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

func (h *Host) Identify(c context.Context, token string) (int64, error) {
	var u entity.Account
	if e := h.call(c, "/user", token, nil, &u); e != nil {
		return 0, e
	}
	if u.ID < 1 || u.State != "active" {
		return 0, entity.Denied
	}
	return u.ID, nil
}

var projectPath = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)+$`)

func (h *Host) Project(c context.Context, raw string) (i entity.InstanceRef, err error) {
	path, ok := strings.CutPrefix(strings.TrimSuffix(raw, ".git"), h.Origin+"/")
	if !ok || !projectPath.MatchString(path) {
		return i, entity.Invalid
	}
	var p struct {
		ID     int64
		Repo   string `json:"http_url_to_repo"`
		Branch string `json:"default_branch"`
	}
	if err = h.call(c, "/projects/"+url.PathEscape(path), h.Token, nil, &p); err != nil {
		return
	}
	if p.ID <= 0 || p.Repo != h.Origin+"/"+path+".git" || p.Branch != "main" {
		return i, entity.Conflict
	}
	return entity.InstanceRef{ID: p.ID, URL: p.Repo}, nil
}

func (h *Host) Member(c context.Context, i, uid int64) (u entity.Account, err error) {
	if uid < 1 || i < 1 {
		return u, entity.Invalid
	}
	err = h.call(c, fmt.Sprintf("/projects/%d/members/all/%d", i, uid), h.Token, nil, &u)
	if err == nil && (u.ID != uid || u.Level < 20 || u.Username == "" || u.State != "active") {
		err = entity.Denied
	}
	return
}

// Publish uses an existing, reviewable branch. A retry never blindly creates a new MR.
func (h *Host) Publish(c context.Context, i, id int64, first bool) (int64, error) {
	branch := fmt.Sprintf("vaibe/message-%d", id)
	path := fmt.Sprintf("/projects/%d/merge_requests", i)
	type mr struct {
		IID    int64
		Source int64 `json:"source_project_id"`
	}
	var list []mr
	if e := h.call(c, path+"?scope=all&state=all&target_branch=main&source_branch="+url.QueryEscape(branch), h.Token, nil, &list); e != nil {
		return 0, e
	}
	if len(list) == 1 && list[0].Source == i && list[0].IID > 0 {
		return list[0].IID, nil
	}
	if len(list) != 0 || !first {
		return 0, entity.Conflict
	}
	var result mr
	e := h.call(c, path, h.Token, map[string]string{"source_branch": branch, "target_branch": "main", "title": fmt.Sprintf("Draft: Message %d", id)}, &result)
	if e != nil {
		return 0, e
	}
	if result.IID <= 0 || result.Source != i {
		return 0, entity.Conflict
	}
	return result.IID, nil
}
