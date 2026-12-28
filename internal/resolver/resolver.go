// Package resolver provides name resolution through a configured DNS server.
//
// The service usually feeds the DNS server of the network it runs in. A separate
// resolver for the downloads keeps it from depending on that server.
package resolver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"
)

const (
	dnsPort     = "53"
	dialTimeout = 10 * time.Second
	retryDelay  = time.Second
)

// New returns a resolver that sends all queries to server, an IP address or a
// host name with an optional port. Without a server it is the system resolver.
func New(server string) *net.Resolver {
	if server == "" {
		return net.DefaultResolver
	}

	address := net.JoinHostPort(split(server))
	dialer := &net.Dialer{Timeout: dialTimeout}

	return &net.Resolver{
		PreferGo: true,
		// The dialer looks up a host name on every call, so the server may change its address.
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, address)
		},
	}
}

// Wait returns as soon as the system resolver knows the host name of server. It
// gives up after timeout: the container of the DNS server may start later than this one.
func Wait(ctx context.Context, server string, timeout time.Duration) error {
	if server == "" {
		return nil
	}

	host, _ := split(server)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		_, err := net.DefaultResolver.LookupHost(ctx, host)
		if err == nil {
			return nil
		}

		slog.DebugContext(ctx, "resolver is not available yet", "resolver", host, "error", err)

		select {
		case <-ctx.Done():
			return fmt.Errorf("look up resolver %s: %w", host, err)
		case <-time.After(retryDelay):
		}
	}
}

func split(server string) (host, port string) {
	if host, port, err := net.SplitHostPort(server); err == nil {
		return host, port
	}

	return strings.Trim(server, "[]"), dnsPort
}
