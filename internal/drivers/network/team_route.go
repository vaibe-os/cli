package network

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TeamRelay describes an invitation route. Route is a private rendezvous
// capability, separate from the enrollment token and the device credential.
type TeamRelay struct {
	ID          string `json:"id" yaml:"id"`
	Endpoint    string `json:"endpoint" yaml:"endpoint"`
	Fingerprint string `json:"fingerprint" yaml:"fingerprint"`
	Route       string `json:"route" yaml:"route"`
}

func (r TeamRelay) Validate() error {
	origin, err := Endpoint(r.Endpoint)
	raw, decodeErr := base64.RawURLEncoding.Strict().DecodeString(r.Route)
	if err != nil || origin != r.Endpoint || !ValidID(r.ID) || !ValidFingerprint(r.Fingerprint) ||
		decodeErr != nil || len(raw) != 32 || len(r.Route) != base64.RawURLEncoding.EncodedLen(32) {
		return errors.New("invalid team relay route")
	}
	return nil
}

var errNoDevice = errors.New("no waiting team device")
var errRelayBusy = errors.New("team relay unavailable or busy")

// Preserve TLS bytes the HTTP parser may have read past the upgrade.
type teamStream struct {
	net.Conn
	reader *bufio.Reader
}

func (s *teamStream) Read(b []byte) (int, error) { return s.reader.Read(b) }

func (r TeamRelay) dial(ctx context.Context, outer *tls.Config, teamID, role string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	origin, err := url.Parse(r.Endpoint)
	if err != nil {
		return nil, err
	}
	port := origin.Port()
	if port == "" {
		port = "443"
	}
	config := peerTLS(outer, r.ID, r.Fingerprint)
	config.ServerName = origin.Hostname()
	config.NextProtos = []string{"http/1.1"}
	d := tls.Dialer{Config: config}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(origin.Hostname(), port))
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	upgraded := false
	defer func() {
		stop()
		if !upgraded {
			_ = conn.Close()
		}
	}()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Endpoint+"/v1/team/"+role, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "vaibe-team/1")
	req.Header.Set("X-Vaibe-Team", teamID)
	req.Header.Set("X-Vaibe-Route", r.Route)
	if err := req.Write(conn); err != nil {
		return nil, err
	}
	limit := &io.LimitedReader{R: conn, N: 16 << 10}
	reader := bufio.NewReader(limit)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusSwitchingProtocols:
		if !strings.EqualFold(resp.Header.Get("Connection"), "Upgrade") || resp.Header.Get("Upgrade") != "vaibe-team/1" {
			return nil, errors.New("invalid team relay upgrade")
		}
	case http.StatusNoContent:
		if role == "listen" {
			return nil, errNoDevice
		}
		return nil, errors.New("team relay did not upgrade the connection")
	case http.StatusServiceUnavailable, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusGatewayTimeout:
		return nil, errRelayBusy
	default:
		return nil, fmt.Errorf("team relay %s failed (HTTP %d)", role, resp.StatusCode)
	}
	if !stop() {
		return nil, ctx.Err()
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	limit.N = math.MaxInt64
	upgraded = true
	return &teamStream{Conn: conn, reader: reader}, nil
}

// TeamRelayClient exposes only the inner, team-pinned HTTPS session. The
// disposable outer certificate never registers the device as a relay member.
func TeamRelayClient(route TeamRelay, teamID, fingerprint string) (*http.Client, error) {
	if err := route.Validate(); err != nil {
		return nil, err
	}
	if !ValidID(teamID) || teamID == route.ID || !ValidFingerprint(fingerprint) || fingerprint == route.Fingerprint {
		return nil, errors.New("invalid team identity")
	}
	c := TeamClient(teamID, fingerprint)
	tr := c.Transport.(*http.Transport)
	tr.DisableKeepAlives = true
	tr.TLSHandshakeTimeout = 5 * time.Second
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != "team.invalid:443" {
			return nil, errors.New("unexpected team destination")
		}
		cert, err := localCertificate(uuid.NewString())
		if err != nil {
			return nil, err
		}
		outer := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}
		return route.dial(ctx, outer, teamID, "connect")
	}
	return c, nil
}

// Accept opens outbound connections only. Each successful upgrade carries
// exactly one inner HTTPS request. Idle polls do not indicate a disconnect.
type teamListener struct {
	ctx    context.Context
	cancel context.CancelFunc
	route  TeamRelay
	teamID string
	outer  *tls.Config
}

func (l *teamListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (l *teamListener) Close() error   { l.cancel(); return nil }
func (l *teamListener) Accept() (net.Conn, error) {
	delay := 100 * time.Millisecond
	for l.ctx.Err() == nil {
		conn, err := l.route.dial(l.ctx, l.outer, l.teamID, "listen")
		if err == nil {
			return conn, nil
		}
		if errors.Is(err, errNoDevice) {
			delay = 100 * time.Millisecond
			continue
		}
		var networkErr net.Error
		if !errors.As(err, &networkErr) && !errors.Is(err, errRelayBusy) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		select {
		case <-l.ctx.Done():
			return nil, net.ErrClosed
		case <-time.After(delay):
			delay = min(2*delay, 3*time.Second)
		}
	}
	return nil, net.ErrClosed
}

func ServeTeamRelay(ctx context.Context, route TeamRelay, teamID string, outer, inner *tls.Config, handler http.Handler, ready func() error) error {
	if err := route.Validate(); err != nil {
		return err
	}
	if !ValidID(teamID) || teamID == route.ID || outer == nil || inner == nil {
		return errors.New("invalid team relay server identity")
	}
	if err := ValidateIdentity(outer, teamID); err != nil {
		return err
	}
	if err := ValidateIdentity(inner, teamID); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l := &teamListener{ctx: ctx, cancel: cancel, route: route, teamID: teamID, outer: outer}
	if ready != nil {
		if err := ready(); err != nil {
			return err
		}
	}
	config := inner.Clone()
	config.ClientAuth = tls.NoClientCert
	config.NextProtos = []string{"http/1.1"}
	server := &http.Server{
		Handler: handler, MaxHeaderBytes: 16 << 10,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	server.SetKeepAlivesEnabled(false)
	err := server.Serve(tls.NewListener(l, config))
	// Accept observes cancellation even during an idle poll. Close also
	// terminates previously accepted sessions before returning to the caller.
	_ = server.Close()
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
