package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func get(t *testing.T, s *Server, path string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))

	return rec
}

func TestListsAndHealthcheck(t *testing.T) {
	t.Parallel()

	block, allow := NewDocument(), NewDocument()
	s := New(block, allow)
	block.Set([]byte("ads.example.com"))
	allow.Set(nil)

	for path, want := range map[string]string{
		"/blocklist":   "ads.example.com",
		"/allowlist":   "",
		"/healthcheck": "ok",
		"/healtcheck":  "ok",
	} {
		rec := get(t, s, path)
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("%s: got %d %q, want 200 %q", path, rec.Code, rec.Body, want)
		}

		if got := rec.Header().Get("Content-Type"); got != contentType {
			t.Errorf("%s: content type %q", path, got)
		}
	}

	if rec := get(t, s, "/"); rec.Code != http.StatusNotFound {
		t.Errorf("/: got %d, want 404", rec.Code)
	}
}

func TestRequestWaitsForTheFirstText(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		block := NewDocument()
		go func() {
			time.Sleep(defaultWait - time.Second)
			block.Set([]byte("ads.example.com"))
		}()

		if rec := get(t, New(block, NewDocument()), "/blocklist"); rec.Code != http.StatusOK || rec.Body.String() != "ads.example.com" {
			t.Errorf("got %d %q", rec.Code, rec.Body)
		}
	})
}

func TestMissingListIsNotServedAsEmpty(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		rec := get(t, New(NewDocument(), NewDocument()), "/blocklist")
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
			t.Errorf("got %d, headers %v", rec.Code, rec.Header())
		}
	})
}

func TestDocumentIsReplacedWhileItIsServed(t *testing.T) {
	t.Parallel()

	block := NewDocument()
	s := New(block, NewDocument())
	block.Set([]byte("0"))

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			block.Set([]byte("1"))
		}
	})
	wg.Go(func() {
		for range 100 {
			if rec := get(t, s, "/blocklist"); rec.Code != http.StatusOK {
				t.Errorf("got %d", rec.Code)
			}
		}
	})
	wg.Wait()
}

func TestSlowClientDoesNotMakeTheShutdownFail(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	block := NewDocument()
	block.Set(make([]byte, 64<<20)) // more than the socket buffers hold
	s := New(block, NewDocument())
	s.shutdownTimeout = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, listener) }()

	resp, err := http.Get("http://" + listener.Addr().String() + "/blocklist")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	cancel()

	select {
	case err := <-served:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}

	if _, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Error("the download was not cut off")
	}
}

func TestServeStopsWithWaitingRequests(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	served := make(chan error, 1)
	go func() { served <- New(NewDocument(), NewDocument()).Serve(ctx, listener) }()

	base := "http://" + listener.Addr().String()
	resp, err := http.Get(base + "/healthcheck")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	code := make(chan int, 1)
	go func() {
		resp, err := http.Get(base + "/blocklist")
		if err != nil {
			code <- 0
			return
		}
		resp.Body.Close()
		code <- resp.StatusCode
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-served:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(defaultShutdownTimeout):
		t.Fatal("server did not stop")
	}

	if got := <-code; got != http.StatusServiceUnavailable {
		t.Errorf("waiting request: got %d, want 503", got)
	}
}
