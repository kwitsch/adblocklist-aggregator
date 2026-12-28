// Command entrypoint downloads, merges and serves the configured block and allow lists.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/kwitsch/adblocklist-aggregator/internal/cache"
	"github.com/kwitsch/adblocklist-aggregator/internal/config"
	"github.com/kwitsch/adblocklist-aggregator/internal/list"
	"github.com/kwitsch/adblocklist-aggregator/internal/resolver"
	"github.com/kwitsch/adblocklist-aggregator/internal/server"
	"github.com/kwitsch/adblocklist-aggregator/internal/updater"
)

const (
	connectTimeout  = 10 * time.Second
	downloadTimeout = 5 * time.Minute
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Environ())

	stop()

	if err != nil {
		slog.Error("service failed", "error", err)
		os.Exit(1)
	}
}

// run serves the lists configured in environ until ctx is done.
func run(ctx context.Context, environ []string) error {
	cfg, err := config.Load(environ)
	if err != nil {
		return err
	}

	if cfg.Resolver.Verbose {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	// The updates also end when the server fails.
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		return fmt.Errorf("start server: %w", err)
	}

	slog.Info("server started", "address", listener.Addr().String())

	block, allow := server.NewDocument(), server.NewDocument()
	served := make(chan error, 1)

	go func() { served <- server.New(block, allow).Serve(ctx, listener) }()

	if err := resolver.Wait(ctx, cfg.Resolver.Resolver, cfg.Resolver.Startup); err != nil && ctx.Err() == nil {
		return err
	}

	// A nil *cache.Cache in the interface would not be nil.
	var store updater.Store

	if cfg.Redis.Server != "" {
		c := cache.New(cfg.Redis)
		defer c.Close()

		store = c
	}

	client := newClient(resolver.New(cfg.Resolver.Resolver))

	var updates sync.WaitGroup

	start := func(name string, sources config.List, doc *server.Document) {
		u := &updater.Updater{
			Name:     name,
			List:     list.New(client, slog.With("list", name), sources.URLs(), sources.Static()),
			Document: doc,
			Interval: cfg.Refresh,
			Store:    store,
		}

		updates.Go(func() { u.Run(ctx) })
	}
	start("Block", cfg.Block, block)
	start("Allow", cfg.Allow, allow)

	err = <-served

	stop()
	updates.Wait()

	return err
}

func newClient(r *net.Resolver) *http.Client {
	dialer := &net.Dialer{Timeout: connectTimeout, Resolver: r}

	return &http.Client{
		Timeout: downloadTimeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         dialer.DialContext,
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: connectTimeout,
			IdleConnTimeout:     time.Minute,
		},
	}
}
