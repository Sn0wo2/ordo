package httpio_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sn0wo2/ordo/httpio"
)

func TestHTTP(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		if r.Method == http.MethodPut {
			b, err := io.ReadAll(r.Body)
			if err != nil || string(b) != "new" {
				t.Error(string(b), err)
			}

			w.WriteHeader(http.StatusNoContent)

			return
		}

		_, _ = w.Write([]byte("data"))
	}))
	defer srv.Close()

	h := httpio.HTTP{URL: srv.URL + "/secret?token=private", MaxBytes: 4}
	if strings.Contains(h.Name(), "secret") || strings.Contains(h.Name(), "private") {
		t.Fatal(h.Name())
	}

	if data, err := h.Read(ctx); err != nil || string(data) != "data" {
		t.Fatal(data, err)
	}

	if err := h.Write(ctx, []byte("new")); err != nil {
		t.Fatal(err)
	}

	h.MaxBytes = 3
	if _, err := h.Read(ctx); err == nil {
		t.Fatal("size limit")
	}

	h.URL = srv.URL + "/missing"
	if _, err := h.Read(ctx); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := h.Read(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
