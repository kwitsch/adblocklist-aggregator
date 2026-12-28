// Package server serves the merged lists over HTTP.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	contentType            = "text/plain; charset=utf-8"
	defaultWait            = 2 * time.Minute
	defaultShutdownTimeout = 5 * time.Second
	readHeaderTimeout      = 10 * time.Second
)

// Document is a text that is replaced as a whole while it is served.
type Document struct {
	text  atomic.Pointer[[]byte]
	ready chan struct{}
	once  sync.Once
}

// NewDocument returns a document without a text. Requests for it wait for the first one.
func NewDocument() *Document {
	return &Document{ready: make(chan struct{})}
}

// Set replaces the text. The caller must not change it afterwards.
func (d *Document) Set(text []byte) {
	d.text.Store(&text)
	d.once.Do(func() { close(d.ready) })
}

// Text returns the current text. It is false before the first Set.
func (d *Document) Text() ([]byte, bool) {
	text := d.text.Load()
	if text == nil {
		return nil, false
	}

	return *text, true
}

// Server serves a block and an allow list.
type Server struct {
	block *Document
	allow *Document
	// wait is the time a request waits for the first text of a list.
	wait time.Duration
	// shutdownTimeout is the time running downloads have to finish.
	shutdownTimeout time.Duration
}

// New returns a server for the two lists.
func New(block, allow *Document) *Server {
	return &Server{block: block, allow: allow, wait: defaultWait, shutdownTimeout: defaultShutdownTimeout}
}

// Serve answers requests on listener until ctx is done.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	srv := &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: readHeaderTimeout,
		// Requests that wait for a list end with ctx and do not hold up the shutdown.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(stopped)

		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdownTimeout)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.WarnContext(shutdownCtx, "open requests are cut off", "error", err)
			_ = srv.Close()
		}
	})
	defer stop()

	if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	<-stopped

	return nil
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /blocklist", s.serve(s.block))
	mux.Handle("GET /allowlist", s.serve(s.allow))
	mux.HandleFunc("GET /healthcheck", healthcheck)
	// The path had a typo in earlier versions.
	mux.HandleFunc("GET /healtcheck", healthcheck)

	return mux
}

func (s *Server) serve(doc *Document) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slog.DebugContext(r.Context(), "request", "path", r.URL.Path, "client", r.RemoteAddr)

		select {
		case <-doc.ready:
			text, _ := doc.Text()
			write(w, text)
		case <-time.After(s.wait):
			w.Header().Set("Retry-After", "60")
			http.Error(w, "list is not available yet", http.StatusServiceUnavailable)
		case <-r.Context().Done():
			http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
		}
	}
}

func healthcheck(w http.ResponseWriter, _ *http.Request) {
	write(w, []byte("ok"))
}

func write(w http.ResponseWriter, text []byte) {
	w.Header().Set("Content-Type", contentType)

	if _, err := w.Write(text); err != nil {
		slog.Debug("response was not sent completely", "error", err)
	}
}
