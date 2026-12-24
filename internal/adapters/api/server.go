package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vaibe-os/cli/internal/entity"
	"vaibe-os/cli/internal/usecase/exchange"
)

//go:embed panel
var files embed.FS

func New(s exchange.Service) http.Handler {
	mux := http.NewServeMux()
	dir, _ := fs.Sub(files, "panel")
	mux.Handle("/", http.FileServerFS(dir))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if _, e := s.Store.All(c); e != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		c, cancel := context.WithTimeout(r.Context(), 55*time.Second)
		defer cancel()
		v, e := request(c, s, r)
		if e != nil {
			code := 503
			msg := "service unavailable"
			switch {
			case errors.Is(e, entity.Invalid):
				code = 400
				msg = entity.Invalid.Error()
			case errors.Is(e, entity.Denied):
				code = 403
				msg = entity.Denied.Error()
			case errors.Is(e, entity.Conflict):
				code = 409
				msg = entity.Conflict.Error()
			}
			w.WriteHeader(code)
			v = map[string]string{"error": msg}
		}
		_ = json.NewEncoder(w).Encode(v)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

func decode(r *http.Request, out any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return entity.Invalid
	}
	return nil
}

func request(c context.Context, s exchange.Service, r *http.Request) (any, error) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	post := r.Method == "POST"
	if !post && r.Method != "GET" {
		return nil, entity.Invalid
	}
	if post && s.ReadOnly {
		return nil, entity.Conflict
	}
	if path == "join" && post {
		var input struct{ Invite, Secret string }
		if e := decode(r, &input); e != nil {
			return nil, e
		}
		return s.Join(c, input.Invite, input.Secret)
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if token == "" {
		return nil, entity.Denied
	}
	if path == "panel" || strings.HasPrefix(path, "panel/") {
		if scheme != "GitLab" {
			return nil, entity.Denied
		}
		uid, e := s.Host.Identify(c, token)
		if e != nil {
			return nil, e
		}
		if !post && path == "panel" {
			return s.Boards(c, uid)
		}
		var input exchange.Control
		if !post || decode(r, &input) != nil {
			return nil, entity.Invalid
		}
		return s.Admin(c, uid, strings.TrimPrefix(path, "panel/"), input)
	}
	if scheme != "Bearer" {
		return nil, entity.Denied
	}
	if !post && (path == "messages" || path == "messages/pending") {
		return s.History(c, token, path == "messages/pending")
	}
	var x entity.Action
	if !post || decode(r, &x) != nil {
		return nil, entity.Invalid
	}
	switch path {
	case "messages":
		x.Kind = "send"
	case "link":
		x.Kind = "link"
	default:
		p := strings.Split(path, "/")
		if len(p) != 3 || p[0] != "messages" {
			return nil, entity.Invalid
		}
		var e error
		x.ID, e = strconv.ParseInt(p[1], 10, 64)
		if e != nil || x.ID < 1 {
			return nil, entity.Invalid
		}
		switch p[2] {
		case "comment", "read", "decide", "reply", "publish":
			x.Kind = p[2]
		default:
			return nil, entity.Invalid
		}
	}
	id, e := s.Execute(c, token, r.Header.Get("Idempotency-Key"), x)
	return map[string]int64{"id": id}, e
}
