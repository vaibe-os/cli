package network

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

func CreateLocalTLS(directory, id string) error {
	certPath, keyPath, caPath := filepath.Join(directory, "tls.crt"), filepath.Join(directory, "tls.key"), filepath.Join(directory, "ca.crt")
	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	_, caErr := os.Stat(caPath)
	if certErr == nil && keyErr == nil && caErr == nil {
		return nil
	}
	if !errors.Is(certErr, os.ErrNotExist) || !errors.Is(keyErr, os.ErrNotExist) || !errors.Is(caErr, os.ErrNotExist) {
		return errors.New("instance TLS files are incomplete; restore the certificate, key and CA together")
	}
	pair, err := localCertificate(id)
	if err != nil {
		return err
	}
	key, der := pair.PrivateKey, pair.Certificate[0]
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	files := []struct {
		path string
		data []byte
	}{
		{certPath, cert}, {keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})}, {caPath, cert},
	}
	for i, file := range files {
		err := writeNewTLSFile(file.path, file.data)
		if err != nil {
			for _, written := range files[:i] {
				_ = os.Remove(written.path)
			}
			return err
		}
	}
	return nil
}

func localCertificate(id string) (tls.Certificate, error) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	uri := &url.URL{Scheme: "urn", Opaque: "vaibe:instance:" + id}
	now := time.Now()
	certificate := &x509.Certificate{
		SerialNumber: serial, URIs: []*url.URL{uri}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, public, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func writeNewTLSFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}

func Fingerprint(certificate *x509.Certificate) string {
	digest := sha256.Sum256(certificate.Raw)
	return hex.EncodeToString(digest[:])
}

func ValidFingerprint(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == value
}

func validatePin(certificate *x509.Certificate, fingerprint string, usage x509.ExtKeyUsage) error {
	now := time.Now()
	if now.Before(certificate.NotBefore) || now.After(certificate.NotAfter) || Fingerprint(certificate) != fingerprint {
		return errors.New("peer certificate expired or does not match the paired fingerprint")
	}
	for _, purpose := range certificate.ExtKeyUsage {
		if purpose == usage || purpose == x509.ExtKeyUsageAny {
			return nil
		}
	}
	return errors.New("peer certificate has the wrong key usage")
}

func PairClient(ctx context.Context, config *tls.Config, remote, id, fingerprint string, payload any) error {
	return EnrollmentClient(ctx, config, remote, id, fingerprint, "/v1/pair", payload)
}

func EnrollmentClient(ctx context.Context, config *tls.Config, remote, id, fingerprint, path string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := newClient(config, id, fingerprint)
	defer client.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, remote+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return nil
	}
	reason, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	return &PairError{Status: response.Status, Reason: string(bytes.TrimSpace(reason))}
}

type PairError struct{ Status, Reason string }

func (err *PairError) Error() string { return "pairing failed (" + err.Status + "): " + err.Reason }

func RequestCertificate(r *http.Request) (string, *x509.Certificate) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return "", nil
	}
	certificate := r.TLS.PeerCertificates[0]
	return certificateID(certificate), certificate
}

func TrustedCertificate(r *http.Request, ca *x509.CertPool, fingerprint string) bool {
	id, cert := RequestCertificate(r)
	if id == "" {
		return false
	}
	if fingerprint != "" {
		return validatePin(cert, fingerprint, x509.ExtKeyUsageClientAuth) == nil
	}
	intermediates := x509.NewCertPool()
	for _, intermediate := range r.TLS.PeerCertificates[1:] {
		intermediates.AddCert(intermediate)
	}
	_, err := cert.Verify(x509.VerifyOptions{Roots: ca, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	return err == nil
}
