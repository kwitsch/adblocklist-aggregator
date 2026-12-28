package list

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// source is a list server whose answer can be changed between refreshes.
type source struct {
	handler http.HandlerFunc
	url     string
}

func newSource(t *testing.T, handler http.HandlerFunc) *source {
	t.Helper()

	s := &source{handler: handler}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.handler(w, r) }))
	t.Cleanup(srv.Close)
	s.url = srv.URL

	return s
}

func content(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) }
}

// truncated announces more content than it sends, as a connection that breaks in the middle of a download.
func truncated(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte(text))
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func newAggregator(static []string, sources ...*source) *Aggregator {
	urls := make([]string, 0, len(sources))
	for _, s := range sources {
		urls = append(urls, s.url)
	}

	return New(http.DefaultClient, slog.New(slog.DiscardHandler), urls, static)
}

func expect(t *testing.T, a *Aggregator, wantOK bool, want ...string) {
	t.Helper()

	got, ok := a.Refresh(t.Context())
	if !slices.Equal(got, want) || ok != wantOK {
		t.Errorf("Refresh: got %q, %t, want %q, %t", got, ok, want, wantOK)
	}
}

func TestParseSkipsCommentsAndEmptyLines(t *testing.T) {
	t.Parallel()

	got, err := Parse(strings.NewReader("# title\r\n\r\n#\n  # indented\n0.0.0.0 b.example.com # why\r\n\ta.example.com \n! kept\nlast.example.com"))
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"0.0.0.0 b.example.com # why", "a.example.com", "! kept", "last.example.com"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseLongLines(t *testing.T) {
	t.Parallel()

	if got, err := Parse(strings.NewReader(strings.Repeat("a", 100_000))); err != nil || len(got) != 1 {
		t.Errorf("100 kB line: got %d entries, error %v", len(got), err)
	}

	if _, err := Parse(strings.NewReader(strings.Repeat("a", maxLine+1))); err == nil {
		t.Error("line over the limit: no error")
	}
}

func TestRefreshMergesSortsAndDeduplicates(t *testing.T) {
	t.Parallel()

	a := newAggregator([]string{"static.example.com", "b.example.com"},
		newSource(t, content("c.example.com\nb.example.com\n")),
		newSource(t, content("a.example.com\nc.example.com\n")))

	expect(t, a, true, "a.example.com", "b.example.com", "c.example.com", "static.example.com")
}

func TestRefreshDropsEntriesRemovedUpstream(t *testing.T) {
	t.Parallel()

	src := newSource(t, content("a.example.com\nb.example.com\n"))
	a := newAggregator(nil, src)
	expect(t, a, true, "a.example.com", "b.example.com")

	src.handler = content("b.example.com\n")
	expect(t, a, true, "b.example.com")
}

func TestRefreshKeepsLastGoodContent(t *testing.T) {
	t.Parallel()

	for name, failure := range map[string]http.HandlerFunc{
		"error status":  status(http.StatusInternalServerError),
		"truncated":     truncated("a.example.com\n"),
		"only comments": content("# moved\n"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			broken := newSource(t, content("a.example.com\nb.example.com\n"))
			healthy := newSource(t, content("c.example.com\n"))
			a := newAggregator(nil, broken, healthy)
			expect(t, a, true, "a.example.com", "b.example.com", "c.example.com")

			broken.handler = failure
			healthy.handler = content("d.example.com\n")
			expect(t, a, true, "a.example.com", "b.example.com", "d.example.com")
		})
	}
}

func TestRestoredEntriesStayUntilEverySourceIsLoaded(t *testing.T) {
	t.Parallel()

	first := newSource(t, content("new.example.com\n"))
	second := newSource(t, status(http.StatusBadGateway))
	a := newAggregator(nil, first, second)
	a.Restore([]string{"old.example.com"})
	expect(t, a, true, "new.example.com", "old.example.com")

	second.handler = content("second.example.com\n")
	expect(t, a, true, "new.example.com", "second.example.com")

	second.handler = status(http.StatusBadGateway)
	expect(t, a, true, "new.example.com", "second.example.com")
}

func TestRefreshReportsMissingSources(t *testing.T) {
	t.Parallel()

	down := newSource(t, status(http.StatusNotFound))
	expect(t, newAggregator([]string{"static.example.com"}, down), false, "static.example.com")
	expect(t, newAggregator(nil, down), false)
	expect(t, newAggregator(nil), true)
	expect(t, newAggregator([]string{"static.example.com"}), true, "static.example.com")
}
