package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

// freePort returns a port that nothing listens on.
func freePort(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	return port
}

// start runs the service and returns its address and a function that stops it.
func start(t *testing.T, environ ...string) (base string, stop func()) {
	t.Helper()

	port := freePort(t)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)

	go func() { stopped <- run(ctx, append(environ, "ABL_PORT="+port)) }()

	return "http://127.0.0.1:" + port, func() {
		t.Helper()
		cancel()

		if err := <-stopped; err != nil {
			t.Errorf("run: %v", err)
		}
	}
}

// get repeats the request until the server listens.
func get(t *testing.T, url string) string {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		resp, err := http.Get(url)
		if err != nil {
			if time.Now().After(deadline) {
				t.Fatal(err)
			}

			continue
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d, error %v", url, resp.StatusCode, err)
		}

		return string(body)
	}
}

func TestListsSurviveARestartWithoutTheirSources(t *testing.T) {
	t.Parallel()

	redis := miniredis.RunT(t)
	sources := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "# comment\n"+r.URL.Path[1:]+".example.com\n")
	}))
	environ := []string{
		"ABL_REDIS_SERVER=" + redis.Host(),
		"ABL_REDIS_PORT=" + redis.Port(),
		"ABL_BLOCK_LISTS_1=" + sources.URL + "/ads",
		"ABL_BLOCK_LISTS_2=" + sources.URL + "/tracker",
		"ABL_BLOCK_ENTRIES_1=static.example.com",
		"ABL_ALLOW_LISTS_1=" + sources.URL + "/good",
	}

	for _, state := range []string{"sources are up", "sources are down"} {
		base, stop := start(t, environ...)

		if got, want := get(t, base+"/blocklist"), "ads.example.com\nstatic.example.com\ntracker.example.com"; got != want {
			t.Errorf("%s: blocklist: got %q, want %q", state, got, want)
		}

		if got, want := get(t, base+"/allowlist"), "good.example.com"; got != want {
			t.Errorf("%s: allowlist: got %q, want %q", state, got, want)
		}

		stop()
		sources.Close()
	}
}

func TestUntrustedCertificateIsRejected(t *testing.T) {
	t.Parallel()

	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "forged.example.com\n")
	}))
	defer source.Close()

	base, stop := start(t, "ABL_BLOCK_LISTS_1="+source.URL, "ABL_BLOCK_ENTRIES_1=static.example.com")
	defer stop()

	if got := get(t, base+"/blocklist"); got != "static.example.com" {
		t.Errorf("got %q", got)
	}
}

func TestStartFailures(t *testing.T) {
	t.Parallel()

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	// Not deferred: the parallel subtests start after this function has returned.
	t.Cleanup(func() { _ = listener.Close() })

	used := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)

	for name, environ := range map[string][]string{
		"invalid configuration": {"ABL_REFRESH=3600"},
		"port in use":           {"ABL_PORT=" + used},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()

			if err := run(ctx, environ); err == nil {
				t.Error("no error")
			}
		})
	}
}
