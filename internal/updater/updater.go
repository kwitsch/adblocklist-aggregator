// Package updater keeps a served list up to date.
package updater

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/kwitsch/adblocklist-aggregator/internal/list"
	"github.com/kwitsch/adblocklist-aggregator/internal/server"
)

// retryInterval replaces a longer refresh interval as long as no source has been loaded.
const retryInterval = time.Minute

// Store keeps the text of a list beyond the end of the process.
type Store interface {
	Load(ctx context.Context, name string) (string, error)
	Store(ctx context.Context, name string, text []byte) error
}

// Updater refreshes one list and publishes the result.
type Updater struct {
	// Name identifies the list in the store and in the log.
	Name     string
	List     *list.Aggregator
	Document *server.Document
	Interval time.Duration
	// Store is optional.
	Store Store
}

// Run publishes the stored list and then refreshes it at every interval until ctx is done.
func (u *Updater) Run(ctx context.Context) {
	u.restore(ctx)

	for {
		interval := u.Interval
		if !u.refresh(ctx) {
			interval = min(interval, retryInterval)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (u *Updater) restore(ctx context.Context) {
	if u.Store == nil {
		return
	}

	text, err := u.Store.Load(ctx, u.Name)
	if err != nil {
		slog.WarnContext(ctx, "stored list is not available", "list", u.Name, "error", err)

		return
	}

	entries, err := list.Parse(strings.NewReader(text))
	if err != nil {
		slog.WarnContext(ctx, "stored list is not usable", "list", u.Name, "error", err)

		return
	}

	if len(entries) == 0 {
		return
	}

	u.List.Restore(entries)
	u.Document.Set(join(entries))
	slog.InfoContext(ctx, "list restored", "list", u.Name, "entries", len(entries))
}

// refresh reports whether the list has content from its sources.
func (u *Updater) refresh(ctx context.Context) bool {
	entries, ok := u.List.Refresh(ctx)
	if ctx.Err() != nil {
		return ok
	}

	// An empty list is only correct when nothing is configured. Clients must not
	// take it for the result of failed downloads.
	if len(entries) == 0 && !ok {
		slog.ErrorContext(ctx, "no source could be loaded", "list", u.Name)

		return false
	}

	text := join(entries)
	u.Document.Set(text)
	slog.InfoContext(ctx, "list updated", "list", u.Name, "entries", len(entries))

	// Without any source the result can be less than what is stored.
	if u.Store != nil && ok {
		if err := u.Store.Store(ctx, u.Name, text); err != nil {
			slog.WarnContext(ctx, "list was not stored", "list", u.Name, "error", err)
		}
	}

	return ok
}

func join(entries []string) []byte {
	return []byte(strings.Join(entries, "\n"))
}
