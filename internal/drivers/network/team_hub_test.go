package network

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
)

func hubRequest(action string, team string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/team/"+action, nil)
	r.Header.Set("X-Vaibe-Team", team)
	r.Header.Set("X-Vaibe-Route", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "vaibe-team/1")
	id := team
	if action == "connect" {
		id = uuid.NewString()
	}
	cert := &x509.Certificate{
		URIs:      []*url.URL{{Scheme: "urn", Opaque: "vaibe:instance:" + id}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
	return r
}

func hubMember(r *http.Request) (string, error) {
	id, _ := RequestCertificate(r)
	return id, nil
}

func TestTeamHubRejectsInvalidRequests(t *testing.T) {
	mux := http.NewServeMux()
	RegisterTeamRelay(mux, hubMember)
	for _, test := range []struct {
		name, action string
		mutate       func(*http.Request)
		want         int
	}{
		{"wrong team", "listen", func(r *http.Request) { r.Header.Set("X-Vaibe-Team", uuid.NewString()) }, 403},
		{"missing member", "listen", func(r *http.Request) { r.TLS = nil }, 403},
		{"missing device", "connect", func(r *http.Request) { r.TLS = nil }, 403},
		{"expired device", "connect", func(r *http.Request) { r.TLS.PeerCertificates[0].NotAfter = time.Now().Add(-time.Minute) }, 403},
		{"server only", "connect", func(r *http.Request) {
			r.TLS.PeerCertificates[0].ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		}, 403},
		{"malformed team", "listen", func(r *http.Request) { r.Header.Set("X-Vaibe-Team", "not-a-uuid") }, 400},
		{"missing route", "connect", func(r *http.Request) { r.Header.Del("X-Vaibe-Route") }, 400},
		{"duplicate route", "connect", func(r *http.Request) { r.Header.Add("X-Vaibe-Route", r.Header.Get("X-Vaibe-Route")) }, 400},
		{"noncanonical route", "connect", func(r *http.Request) { r.Header.Set("X-Vaibe-Route", strings.Repeat("B", 43)) }, 400},
		{"HTTP2", "listen", func(r *http.Request) { r.ProtoMajor = 2 }, 400},
		{"body", "connect", func(r *http.Request) { r.ContentLength = 1 }, 400},
		{"chunked", "connect", func(r *http.Request) { r.TransferEncoding = []string{"chunked"} }, 400},
		{"no upgrade", "listen", func(r *http.Request) { r.Header.Del("Connection") }, 400},
		{"wrong protocol", "connect", func(r *http.Request) { r.Header.Set("Upgrade", "websocket") }, 400},
		{"wrong method", "connect", func(r *http.Request) { r.Method = http.MethodGet }, 405},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := hubRequest(test.action, uuid.NewString())
			test.mutate(r)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != test.want {
				t.Fatalf("got %d, want %d", w.Code, test.want)
			}
		})
	}
}

func TestTeamHubIsolatesRoutesAndTeams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		RegisterTeamRelay(mux, hubMember)
		team := uuid.NewString()
		server := httptest.NewRecorder()
		start := time.Now()
		done := make(chan struct{})
		go func() {
			defer close(done)
			mux.ServeHTTP(server, hubRequest("listen", team))
		}()
		synctest.Wait()
		wrongRoute := hubRequest("connect", team)
		wrongRoute.Header.Set("X-Vaibe-Route", base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32))))
		for _, r := range []*http.Request{wrongRoute, hubRequest("connect", uuid.NewString())} {
			client := httptest.NewRecorder()
			before := time.Now()
			mux.ServeHTTP(client, r)
			if client.Code != 503 || time.Since(before) != time.Second {
				t.Fatalf("connect got %d after %v", client.Code, time.Since(before))
			}
		}
		<-done
		if server.Code != 204 || time.Since(start) != 6*time.Second {
			t.Fatalf("listen got %d after %v", server.Code, time.Since(start))
		}
	})
}

func TestTeamHubRechecksMembership(t *testing.T) {
	for _, tc := range []struct {
		name   string
		failAt int
		err    error
		want   int
	}{
		{"revoked", 2, nil, http.StatusForbidden},
		{"unavailable at listen", 1, context.Canceled, http.StatusServiceUnavailable},
		{"unavailable at upgrade", 2, context.Canceled, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mux := http.NewServeMux()
				checks := 0
				RegisterTeamRelay(mux, func(r *http.Request) (string, error) {
					checks++
					if checks == tc.failAt {
						return "", tc.err
					}
					return hubMember(r)
				})
				team := uuid.NewString()
				server, client := httptest.NewRecorder(), httptest.NewRecorder()
				go mux.ServeHTTP(server, hubRequest("listen", team))
				synctest.Wait()
				mux.ServeHTTP(client, hubRequest("connect", team))
				synctest.Wait()
				if server.Code != tc.want || client.Code != 503 || checks != tc.failAt {
					t.Fatalf("listen=%d, connect=%d, checks=%d", server.Code, client.Code, checks)
				}
			})
		})
	}
}

func TestTeamHubLimitsAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &teamHub{memberIdentity: hubMember, slots: make(map[hubRoute]*hubSlot)}
		ctx, cancel := context.WithCancel(t.Context())
		team := uuid.NewString()
		for i := range hubMaxPerRole {
			if i%hubMaxPerRoute == 0 {
				team = uuid.NewString()
			}
			go h.handle(hubDevice)(httptest.NewRecorder(), hubRequest("connect", team).WithContext(ctx))
			if i == hubMaxPerRoute-1 || i == hubMaxPerRole-1 {
				synctest.Wait()
				if i == hubMaxPerRole-1 {
					team = uuid.NewString()
				}
				w := httptest.NewRecorder()
				h.handle(hubDevice)(w, hubRequest("connect", team))
				if w.Code != 429 {
					t.Fatalf("accepted extra device at count %d", i+1)
				}
			}
		}
		cancel()
		synctest.Wait()
		if len(h.slots) != 0 || h.count != [2]int{} {
			t.Fatalf("leaked slots: %d, counts %v", len(h.slots), h.count)
		}
	})
}

type hubWriter struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (w hubWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

func TestTeamHubBridgesOneSession(t *testing.T) {
	for _, finish := range []string{"disconnect", "cancel server", "cancel device", "deadline"} {
		t.Run(finish, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mux := http.NewServeMux()
				RegisterTeamRelay(mux, hubMember)
				team := uuid.NewString()
				server, sconn := net.Pipe()
				device, dconn := net.Pipe()
				defer server.Close()
				defer device.Close()
				sctx, cancelServer := context.WithCancel(t.Context())
				defer cancelServer()
				dctx, cancelDevice := context.WithCancel(t.Context())
				defer cancelDevice()
				done := make(chan struct{}, 2)
				run := func(ctx context.Context, action string, conn net.Conn) {
					mux.ServeHTTP(hubWriter{httptest.NewRecorder(), conn}, hubRequest(action, team).WithContext(ctx))
					done <- struct{}{}
				}
				go run(dctx, "connect", dconn)
				synctest.Wait()
				go run(sctx, "listen", sconn)
				for _, conn := range []net.Conn{server, device} {
					res, err := http.ReadResponse(bufio.NewReader(conn), nil)
					if err != nil {
						t.Fatal(err)
					}
					if res.StatusCode != 101 || res.Header.Get("Upgrade") != "vaibe-team/1" || res.Header.Get("Connection") != "Upgrade" {
						t.Fatalf("bad upgrade %v", res)
					}
					res.Body.Close()
				}
				for _, endpoints := range [][2]net.Conn{{device, server}, {server, device}} {
					if _, err := io.WriteString(endpoints[0], "hello"); err != nil {
						t.Fatal(err)
					}
					buf := make([]byte, 5)
					if _, err := io.ReadFull(endpoints[1], buf); err != nil || string(buf) != "hello" {
						t.Fatalf("read %q: %v", buf, err)
					}
				}
				before := time.Now()
				var want time.Duration
				switch finish {
				case "disconnect":
					device.Close()
				case "cancel server":
					cancelServer()
				case "cancel device":
					cancelDevice()
				case "deadline":
					want = 30 * time.Second
				}
				<-done
				<-done
				if elapsed := time.Since(before); elapsed != want {
					t.Fatalf("closed after %v, want %v", elapsed, want)
				}
				if _, err := server.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("connection left open: %v", err)
				}
				if finish != "disconnect" {
					if _, err := device.Read(make([]byte, 1)); err != io.EOF {
						t.Fatalf("device connection left open: %v", err)
					}
				}
			})
		})
	}
}

func TestTeamHubShutdownDuringUpgrade(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		RegisterTeamRelay(mux, hubMember)
		team := uuid.NewString()
		server, sconn := net.Pipe()
		device, dconn := net.Pipe()
		defer server.Close()
		defer device.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go mux.ServeHTTP(hubWriter{httptest.NewRecorder(), sconn}, hubRequest("listen", team).WithContext(ctx))
		go mux.ServeHTTP(hubWriter{httptest.NewRecorder(), dconn}, hubRequest("connect", team).WithContext(ctx))
		// Neither peer consumes the 101 response. Shutdown must interrupt
		// even a blocked flush on the first hijacked connection.
		synctest.Wait()
		cancel()
		synctest.Wait()
		for _, c := range []net.Conn{server, device} {
			if _, err := c.Read(make([]byte, 1)); err != io.EOF {
				t.Fatalf("expected shutdown to close both peers, got %v", err)
			}
		}
	})
}
