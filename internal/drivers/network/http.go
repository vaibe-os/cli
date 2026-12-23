package network

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"vaibe-os/cli/internal/entity"
	usecase "vaibe-os/cli/internal/usecase/network"
)

const identityPrefix = "urn:vaibe:instance:"

type TLSFiles struct {
	Certificate string
	Key         string
	CA          string
}

func (files TLSFiles) Config() (*tls.Config, error) {
	if files.Certificate == "" || files.Key == "" || files.CA == "" {
		return nil, errors.New("set --tls-cert, --tls-key and --tls-ca")
	}
	certificate, err := tls.LoadX509KeyPair(files.Certificate, files.Key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(files.CA)
	if err != nil {
		return nil, err
	}
	ca := x509.NewCertPool()
	if !ca.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid TLS CA bundle")
	}
	return &tls.Config{Certificates: []tls.Certificate{certificate}, RootCAs: ca, ClientCAs: ca, MinVersion: tls.VersionTLS13}, nil
}

func certificateID(certificate *x509.Certificate) string {
	if certificate == nil {
		return ""
	}
	var id string
	for _, uri := range certificate.URIs {
		value, ok := strings.CutPrefix(uri.String(), identityPrefix)
		if !ok {
			continue
		}
		if id != "" || !ValidID(value) {
			return ""
		}
		id = value
	}
	return id
}

func ValidateIdentity(config *tls.Config, expected string) error {
	if len(config.Certificates) == 0 || certificateID(config.Certificates[0].Leaf) != expected {
		return fmt.Errorf("TLS certificate requires URI SAN %s%s", identityPrefix, expected)
	}
	return nil
}

func clientIdentity(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	return certificateID(r.TLS.PeerCertificates[0])
}

func Endpoint(value string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.Opaque != "" || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery {
		return "", errors.New("endpoint must be an HTTPS origin without a path, credentials, query, or fragment")
	}
	return "https://" + parsed.Host, nil
}

type Destination struct {
	Endpoint    string
	ViaRelay    bool
	Fingerprint string
}

type destination struct {
	endpoint string
	client   *http.Client
}

type HTTPTransport struct {
	peers map[string]destination
	relay destination
}

func NewTransport(config *tls.Config, routes map[string]Destination, relay string) *HTTPTransport {
	return NewRelayTransport(config, routes, relay, "", "")
}

func NewRelayTransport(config *tls.Config, routes map[string]Destination, relay, relayID, relayFingerprint string) *HTTPTransport {
	transport := &HTTPTransport{peers: make(map[string]destination)}
	if relay != "" {
		transport.relay = destination{endpoint: relay, client: newClient(config, relayID, relayFingerprint)}
	}
	for id, route := range routes {
		if route.ViaRelay {
			if transport.relay.client != nil {
				transport.peers[id] = transport.relay
			}
		} else {
			transport.peers[id] = destination{endpoint: route.Endpoint, client: newClient(config, id, route.Fingerprint)}
		}
	}
	return transport
}

func newClient(base *tls.Config, peer, fingerprint string) *http.Client {
	config := peerTLS(base, peer, fingerprint)
	return &http.Client{
		Transport:     &http.Transport{TLSClientConfig: config, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second},
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func peerTLS(base *tls.Config, peer, fingerprint string) *tls.Config {
	config := base.Clone()
	if fingerprint != "" {
		// The invitation pins the exact certificate and the callback verifies it.
		config.InsecureSkipVerify = true
	}
	if peer != "" || fingerprint != "" {
		config.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || (peer != "" && certificateID(state.PeerCertificates[0]) != peer) {
				return errors.New("remote certificate does not match the peer instance")
			}
			if fingerprint != "" {
				return validatePin(state.PeerCertificates[0], fingerprint, x509.ExtKeyUsageServerAuth)
			}
			return nil
		}
	}
	return config
}

func (transport *HTTPTransport) Close() {
	for _, peer := range transport.peers {
		peer.client.CloseIdleConnections()
	}
	if transport.relay.client != nil {
		transport.relay.client.CloseIdleConnections()
	}
}

func (transport *HTTPTransport) Push(ctx context.Context, recipient, wire string) (bool, error) {
	next, ok := transport.peers[recipient]
	if !ok {
		return false, errors.New("recipient has no configured route")
	}
	relayed := next.client == transport.relay.client
	return relayed, next.request(ctx, http.MethodPut, "/v1/messages", wire, nil)
}

func (transport *HTTPTransport) Pull(ctx context.Context) ([]usecase.MailboxItem, error) {
	if transport.relay.endpoint == "" {
		return nil, nil
	}
	var items []usecase.MailboxItem
	err := transport.relay.request(ctx, http.MethodGet, "/v1/mailbox", "", &items)
	return items, err
}

func (transport *HTTPTransport) RelayPeers(ctx context.Context, profile entity.RelayPeer) ([]entity.RelayPeer, error) {
	data, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	var peers []entity.RelayPeer
	err = transport.relay.request(ctx, http.MethodPost, "/v1/peers", string(data), &peers)
	return peers, err
}

func (transport *HTTPTransport) Acknowledge(ctx context.Context, ref entity.MessageRef) error {
	if !ValidID(ref.Sender) || !ValidID(ref.ID) {
		return errors.New("invalid mailbox reference")
	}
	return transport.relay.request(ctx, http.MethodDelete, "/v1/mailbox/"+ref.Sender+"/"+ref.ID, "", nil)
}

func (next destination) request(ctx context.Context, method, path, body string, output any) error {
	req, err := http.NewRequestWithContext(ctx, method, next.endpoint+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/jose")
	} else if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := next.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
		if output == nil {
			return nil
		}
	case http.StatusOK:
		if output != nil {
			data, err := io.ReadAll(io.LimitReader(res.Body, entity.MessageLimit+(1<<20)))
			if err != nil {
				return err
			}
			return json.Unmarshal(data, output)
		}
	case http.StatusConflict:
		return entity.ErrMessageConflict
	case http.StatusBadRequest, http.StatusForbidden:
		return fmt.Errorf("%w: HTTP %d", entity.ErrInvalidMessage, res.StatusCode)
	case http.StatusTooManyRequests:
		return entity.ErrMailboxFull
	}
	return fmt.Errorf("HTTP %d from network peer", res.StatusCode)
}

func DirectHandler(service usecase.Service) http.Handler {
	return DirectRequests(service.Receive, func(r *http.Request) string {
		id := clientIdentity(r)
		if _, ok := service.Peers[id]; !ok {
			return ""
		}
		return id
	})
}

func DirectRequests(receive func(context.Context, string, entity.MessageRef) error, identity func(*http.Request) string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		sender := identity(r)
		if sender == "" {
			http.Error(w, "unknown TLS identity", http.StatusForbidden)
			return
		}
		wire, err := readEnvelope(w, r)
		if err == nil {
			err = receive(r.Context(), wire, entity.MessageRef{Sender: sender})
		}
		writeResult(w, err)
	})
	return mux
}

type RelayMailbox interface {
	Put(context.Context, entity.Envelope, string, string) error
	Mailbox(context.Context, string) ([]usecase.MailboxItem, error)
	Acknowledge(context.Context, string, entity.MessageRef) error
}

func RelayHandler(store RelayMailbox, members map[string]string) http.Handler {
	signingKey := func(_ context.Context, id string) (string, bool) {
		value, found := members[id]
		return value, found
	}
	return RelayRequests(store, signingKey, func(r *http.Request) string {
		id := clientIdentity(r)
		if _, ok := members[id]; !ok {
			return ""
		}
		return id
	})
}

func RelayRequests(store RelayMailbox, signingKey func(context.Context, string) (string, bool), identity func(*http.Request) string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		wire, err := readEnvelope(w, r)
		if err != nil {
			writeResult(w, err)
			return
		}
		packet, err := Verify(wire, func(id string) (string, bool) {
			return signingKey(r.Context(), id)
		})
		_, recipientKnown := signingKey(r.Context(), packet.Recipient)
		now := time.Now()
		if err != nil || packet.Sender != identity(r) || !recipientKnown ||
			!packet.ExpiresAt.After(now) || packet.ExpiresAt.After(now.Add(entity.MessageTTL+time.Minute)) {
			writeResult(w, entity.ErrInvalidMessage)
			return
		}
		writeResult(w, store.Put(r.Context(), packet, wire, usecase.Digest(wire)))
	})
	mux.HandleFunc("GET /v1/mailbox", func(w http.ResponseWriter, r *http.Request) {
		batch, err := store.Mailbox(r.Context(), identity(r))
		if err != nil {
			writeResult(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(batch)
	})
	mux.HandleFunc("DELETE /v1/mailbox/{sender}/{id}", func(w http.ResponseWriter, r *http.Request) {
		ref := entity.MessageRef{Sender: r.PathValue("sender"), ID: r.PathValue("id")}
		if !ValidID(ref.Sender) || !ValidID(ref.ID) {
			writeResult(w, entity.ErrInvalidMessage)
			return
		}
		writeResult(w, store.Acknowledge(r.Context(), identity(r), ref))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := identity(r); id == "" {
			http.Error(w, "unknown TLS identity", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func readEnvelope(w http.ResponseWriter, r *http.Request) (string, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, entity.MessageLimit))
	if err != nil || len(data) == 0 {
		return "", entity.ErrInvalidMessage
	}
	return string(data), nil
}

func writeResult(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, entity.ErrInvalidMessage):
		http.Error(w, "invalid message", http.StatusBadRequest)
	case errors.Is(err, entity.ErrMessageConflict):
		http.Error(w, "message ID conflict", http.StatusConflict)
	case errors.Is(err, entity.ErrMailboxFull):
		http.Error(w, "mailbox full", http.StatusTooManyRequests)
	default:
		http.Error(w, "storage or configuration unavailable", http.StatusServiceUnavailable)
	}
}

func Serve(ctx context.Context, address string, config *tls.Config, handler http.Handler) error {
	return ServeWithReady(ctx, address, config, handler, nil)
}

func ServeWithReady(ctx context.Context, address string, config *tls.Config, handler http.Handler, ready func() error) error {
	return serve(ctx, address, config, handler, tls.RequireAndVerifyClientCert, ready)
}

func ServePeers(ctx context.Context, address string, config *tls.Config, handler http.Handler, ready func() error) error {
	return serve(ctx, address, config, handler, tls.RequireAnyClientCert, ready)
}

func serve(ctx context.Context, address string, config *tls.Config, handler http.Handler, auth tls.ClientAuthType, ready func() error) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	config = config.Clone()
	defer listener.Close()
	config.ClientAuth = auth
	if auth == tls.RequireAnyClientCert {
		config.ClientCAs = nil
	}
	if ready != nil {
		if err := ready(); err != nil {
			return err
		}
	}
	server := &http.Server{
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler:     handler, TLSConfig: config, MaxHeaderBytes: 16 << 10,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.ServeTLS(listener, "", "") }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		err := <-result
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
