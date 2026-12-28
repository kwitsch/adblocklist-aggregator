package cache

import (
	"strconv"
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/kwitsch/adblocklist-aggregator/internal/config"
)

func newCache(t *testing.T) (*Cache, *miniredis.Miniredis) {
	t.Helper()

	srv := miniredis.RunT(t)
	srv.RequireAuth("secret")

	port, err := strconv.Atoi(srv.Port())
	if err != nil {
		t.Fatal(err)
	}

	c := New(config.Redis{Server: srv.Host(), Port: port, Password: "secret", Database: 3})
	t.Cleanup(func() { _ = c.Close() })

	return c, srv
}

func TestStoreAndLoad(t *testing.T) {
	t.Parallel()

	c, srv := newCache(t)

	if text, err := c.Load(t.Context(), "Block"); err != nil || text != "" {
		t.Errorf("nothing stored: got %q, %v", text, err)
	}

	for name, text := range map[string]string{"Block": "ads.example.com", "Allow": "good.example.com"} {
		if err := c.Store(t.Context(), name, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}

	for name, want := range map[string]string{"Block": "ads.example.com", "Allow": "good.example.com"} {
		if text, err := c.Load(t.Context(), name); err != nil || text != want {
			t.Errorf("%s: got %q, %v, want %q", name, text, err, want)
		}
	}

	// The key of earlier versions, so that their content is found after an update.
	if text, err := srv.DB(3).Get("AdBlockLists-Block_Value"); err != nil || text != "ads.example.com" {
		t.Errorf("key in redis: got %q, %v", text, err)
	}
}

func TestErrorsAreReported(t *testing.T) {
	t.Parallel()

	c, srv := newCache(t)
	srv.SetError("LOADING server is starting")

	if _, err := c.Load(t.Context(), "Block"); err == nil {
		t.Error("Load: no error")
	}

	if err := c.Store(t.Context(), "Block", nil); err == nil {
		t.Error("Store: no error")
	}
}
