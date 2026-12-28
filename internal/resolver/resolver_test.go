package resolver

import (
	"net"
	"testing"
	"time"
)

func TestSplit(t *testing.T) {
	t.Parallel()

	for server, want := range map[string][2]string{
		"9.9.9.9":        {"9.9.9.9", "53"},
		"9.9.9.9:5353":   {"9.9.9.9", "5353"},
		"unbound":        {"unbound", "53"},
		"unbound:5353":   {"unbound", "5353"},
		"2620:fe::fe":    {"2620:fe::fe", "53"},
		"[2620:fe::fe]":  {"2620:fe::fe", "53"},
		"[2620:fe::1]:5": {"2620:fe::1", "5"},
	} {
		if host, port := split(server); host != want[0] || port != want[1] {
			t.Errorf("split(%q): got %q, %q, want %q", server, host, port, want)
		}
	}
}

func TestNewWithoutServerIsTheSystemResolver(t *testing.T) {
	t.Parallel()

	if New("") != net.DefaultResolver {
		t.Error("not the system resolver")
	}
}

func TestNewAsksTheConfiguredServer(t *testing.T) {
	t.Parallel()

	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	asked := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 512)
		n, client, err := server.ReadFrom(buf)
		if err != nil {
			return
		}
		asked <- struct{}{}
		buf[2], buf[3] = 0x81, 0x83 // response, recursion available, NXDOMAIN
		_, _ = server.WriteTo(buf[:n], client)
	}()

	if _, err := New(server.LocalAddr().String()).LookupTXT(t.Context(), "example.com."); err == nil {
		t.Error("NXDOMAIN gave no error")
	}

	select {
	case <-asked:
	default:
		t.Error("the configured server got no query")
	}
}

func TestWait(t *testing.T) {
	t.Parallel()

	for _, server := range []string{"", "192.0.2.1", "192.0.2.1:5353", "localhost"} {
		if err := Wait(t.Context(), server, time.Second); err != nil {
			t.Errorf("Wait(%q): %v", server, err)
		}
	}

	start := time.Now()
	if err := Wait(t.Context(), "resolver.invalid", 100*time.Millisecond); err == nil {
		t.Error("unknown host name gave no error")
	}

	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("gave up after %s", elapsed)
	}
}
