package devicehttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct{}

func (Client) Call(ctx context.Context, server, path, secret, key string, body, output any) error {
	var reader io.Reader
	method := "GET"
	if body != nil {
		method = "POST"
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, server+"/v1/"+path, reader)
	if err != nil {
		return errors.New("invalid server address")
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	client := http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("no confirmation. Check the connection and retry the same request")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
		dec := json.NewDecoder(res.Body)
		if dec.Decode(output) != nil || dec.Decode(new(any)) != io.EOF {
			return errors.New("invalid response. Retry the same request")
		}
		return nil
	case 400:
		return errors.New("400: check the request fields")
	case 403:
		return errors.New("403: check invitation expiry, device access and route with the maintainer")
	case 409:
		return errors.New("409: inspect the inbox and reconcile the operation before retrying")
	default:
		return fmt.Errorf("HTTP %d: no confirmation. Verify the server and retry the same request", res.StatusCode)
	}
}
