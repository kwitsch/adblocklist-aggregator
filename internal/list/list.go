// Package list downloads list sources and merges them with the static entries of the configuration.
package list

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

// maxLine is the length of the longest accepted line in bytes.
const maxLine = 1 << 20

var errNoEntries = errors.New("source has no entries")

// Aggregator merges the sources of one list. It is not safe for concurrent use.
type Aggregator struct {
	client *http.Client
	log    *slog.Logger
	urls   []string
	static []string

	// loaded is the last good content of every source.
	loaded map[string][]string
	// restored stands in for the sources that have not been loaded since the start.
	restored []string
}

// New returns an aggregator for the sources at urls and the static entries.
func New(client *http.Client, log *slog.Logger, urls, static []string) *Aggregator {
	return &Aggregator{
		client: client,
		log:    log,
		urls:   urls,
		static: static,
		loaded: make(map[string][]string, len(urls)),
	}
}

// Restore takes over the merged list of an earlier run. Its entries stay in the
// list until every source has been loaded once, so that a source that is down
// during a restart does not shrink the list.
func (a *Aggregator) Restore(entries []string) {
	a.restored = entries
}

// Refresh downloads all sources and returns the sorted entries without
// duplicates. A source that fails keeps its last good content. The result is
// false when sources are configured but none has been loaded yet.
func (a *Aggregator) Refresh(ctx context.Context) ([]string, bool) {
	for _, url := range a.urls {
		entries, err := a.download(ctx, url)
		if err != nil {
			a.log.WarnContext(ctx, "source failed, keeping its last good content",
				"url", url, "entries", len(a.loaded[url]), "error", err)

			continue
		}

		a.log.DebugContext(ctx, "source loaded", "url", url, "entries", len(entries))
		a.loaded[url] = entries
	}

	if !slices.ContainsFunc(a.urls, func(url string) bool { return a.loaded[url] == nil }) {
		a.restored = nil
	}

	merged := slices.Concat(a.static, a.restored)
	for _, entries := range a.loaded {
		merged = append(merged, entries...)
	}

	slices.Sort(merged)

	return slices.Compact(merged), len(a.urls) == 0 || len(a.loaded) > 0
}

func (a *Aggregator) download(ctx context.Context, url string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}

	entries, err := Parse(resp.Body)
	if err != nil {
		return nil, err
	}

	if len(entries) == 0 {
		return nil, errNoEntries
	}

	return entries, nil
}

// Parse returns the lines of r without surrounding white space, empty lines and # comments.
func Parse(r io.Reader) ([]string, error) {
	var entries []string

	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxLine)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		entries = append(entries, line)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read list: %w", err)
	}

	return entries, nil
}
