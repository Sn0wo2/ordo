// Package httpio reads and writes configuration over HTTP.
package httpio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
)

type HTTP struct {
	URL      string
	Client   *http.Client
	Header   http.Header
	MaxBytes int64
}

func (h HTTP) Name() string {
	u, err := url.Parse(h.URL)
	if err != nil {
		return "http"
	}

	return u.Scheme + "://" + u.Host
}

type requestError struct{ cause error }

func (e requestError) Error() string { return "ordo: HTTP request failed" }
func (e requestError) Unwrap() error { return e.cause }

func (h HTTP) Read(ctx context.Context) ([]byte, error) { return h.Do(ctx, http.MethodGet, nil) }

func (h HTTP) Write(ctx context.Context, data []byte) error {
	_, err := h.Do(ctx, http.MethodPut, bytes.NewReader(data))

	return err
}

func (h HTTP) Do(ctx context.Context, method string, body io.Reader) (data []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, method, h.URL, body)
	if err != nil {
		return nil, requestError{err}
	}

	if h.Header != nil {
		req.Header = h.Header.Clone()
	}

	client := h.Client
	if client == nil {
		client = http.DefaultClient
	}

	res, err := client.Do(req)
	if err != nil {
		return nil, requestError{err}
	}

	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	if res.StatusCode == http.StatusNotFound {
		return nil, fs.ErrNotExist
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("ordo: HTTP status %d", res.StatusCode)
	}

	if method != http.MethodGet {
		return nil, nil
	}

	limit := h.MaxBytes
	if limit <= 0 {
		limit = 8 << 20
	}

	if res.ContentLength > limit {
		return nil, errors.New("ordo: HTTP response too large")
	}

	data, err = io.ReadAll(io.LimitReader(res.Body, limit))
	if err == nil && int64(len(data)) == limit {
		var extra [1]byte

		n, e := io.ReadFull(res.Body, extra[:])
		if n > 0 {
			return nil, errors.New("ordo: HTTP response too large")
		}

		if e != io.EOF {
			return nil, e
		}
	}

	return data, err
}
