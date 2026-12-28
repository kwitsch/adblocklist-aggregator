package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestCheck(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthcheck" {
			t.Errorf("requested %s", r.URL.Path)
		}

		w.WriteHeader(status)
	}))

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	if err := check(u.Port()); err != nil {
		t.Errorf("healthy service: %v", err)
	}

	status = http.StatusServiceUnavailable
	if err := check(u.Port()); err == nil {
		t.Error("error status: no error")
	}

	srv.Close()

	if err := check(u.Port()); err == nil {
		t.Error("stopped service: no error")
	}

	if err := check("http"); err == nil {
		t.Error("invalid port: no error")
	}
}
