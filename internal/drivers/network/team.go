package network

import (
	"context"
	"crypto/tls"
	"net/http"
)

func TeamClient(id, fingerprint string) *http.Client {
	return newClient(&tls.Config{MinVersion: tls.VersionTLS13}, id, fingerprint)
}

func ServeTeam(ctx context.Context, address string, config *tls.Config, handler http.Handler, ready func() error) error {
	return serve(ctx, address, config, handler, tls.NoClientCert, ready)
}
