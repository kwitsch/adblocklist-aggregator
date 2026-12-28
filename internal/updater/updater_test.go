package updater

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kwitsch/adblocklist-aggregator/internal/list"
	"github.com/kwitsch/adblocklist-aggregator/internal/server"
)

const url = "https://lists.example.com/list.txt"

// upstream answers the downloads without a network, which synctest needs.
type upstream struct {
	mu       sync.Mutex
	text     string
	requests int
}

func (u *upstream) set(text string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.text = text
}

func (u *upstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()

	return u.requests
}

func (u *upstream) RoundTrip(*http.Request) (*http.Response, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.requests++

	if u.text == "" {
		return nil, errors.New("upstream is down")
	}

	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(u.text))}, nil
}

type memory struct {
	mu    sync.Mutex
	texts map[string]string
	// loadErr and storeErr make the operations fail.
	loadErr, storeErr error
}

func (m *memory) Load(_ context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.texts[name], m.loadErr
}

func (m *memory) Store(_ context.Context, name string, text []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.storeErr == nil {
		m.texts[name] = string(text)
	}

	return m.storeErr
}

func (m *memory) get(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.texts[name]
}

// start runs an updater inside a synctest bubble and returns its document.
func start(t *testing.T, name string, up *upstream, urls, static []string, store Store) *server.Document {
	t.Helper()

	doc := server.NewDocument()
	u := &Updater{
		Name:     name,
		List:     list.New(&http.Client{Transport: up}, slog.New(slog.DiscardHandler), urls, static),
		Document: doc,
		Interval: time.Hour,
		Store:    store,
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	synctest.Wait()

	return doc
}

func expect(t *testing.T, doc *server.Document, want string) {
	t.Helper()

	if text, ok := doc.Text(); !ok || string(text) != want {
		t.Errorf("document: got %q, %t, want %q", text, ok, want)
	}
}

func TestRefreshAtEveryInterval(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		up := &upstream{text: "b.example.com\na.example.com"}
		doc := start(t, "Block", up, []string{url}, nil, nil)
		expect(t, doc, "a.example.com\nb.example.com")

		up.set("c.example.com")
		time.Sleep(time.Hour - time.Second)
		expect(t, doc, "a.example.com\nb.example.com")
		time.Sleep(2 * time.Second)
		expect(t, doc, "c.example.com")
	})
}

func TestRetrySoonerWithoutAnySource(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		up := &upstream{}
		doc := start(t, "Block", up, []string{url}, nil, nil)
		if _, ok := doc.Text(); ok {
			t.Error("failed downloads were published as an empty list")
		}

		up.set("a.example.com")
		time.Sleep(retryInterval + time.Second)
		expect(t, doc, "a.example.com")

		time.Sleep(10 * retryInterval)
		if got := up.count(); got != 2 {
			t.Errorf("%d downloads, want 2", got)
		}
	})
}

func TestEachListIsRestoredFromItsOwnStoredText(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := &memory{texts: map[string]string{"Block": "# old\nads.example.com", "Allow": "good.example.com"}}
		expect(t, start(t, "Block", &upstream{}, []string{url}, nil, store), "ads.example.com")
		expect(t, start(t, "Allow", &upstream{}, []string{url}, nil, store), "good.example.com")
	})
}

func TestResultIsStored(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := &memory{texts: map[string]string{"Block": "old.example.com", "Allow": "old.example.com"}}
		start(t, "Block", &upstream{text: "new.example.com"}, []string{url}, nil, store)
		// Nothing is configured for this list any more.
		expect(t, start(t, "Allow", &upstream{}, nil, nil, store), "")

		if got := store.get("Block"); got != "new.example.com" {
			t.Errorf("Block: stored %q", got)
		}

		if got := store.get("Allow"); got != "" {
			t.Errorf("Allow: stored %q", got)
		}
	})
}

func TestStoredListIsKeptWithoutAnySource(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// The store cannot be read at the start, for example because it is still starting.
		store := &memory{texts: map[string]string{"Block": "ads.example.com"}, loadErr: errors.New("redis is loading")}
		expect(t, start(t, "Block", &upstream{}, []string{url}, []string{"static.example.com"}, store), "static.example.com")

		if got := store.get("Block"); got != "ads.example.com" {
			t.Errorf("stored %q", got)
		}
	})
}

func TestStoreFailureDoesNotStopTheList(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		down := errors.New("redis is down")
		store := &memory{loadErr: down, storeErr: down}
		expect(t, start(t, "Block", &upstream{text: "a.example.com"}, []string{url}, nil, store), "a.example.com")
	})
}
