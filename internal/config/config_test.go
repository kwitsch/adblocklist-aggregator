package config

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestLoadReadsEveryVariable(t *testing.T) {
	t.Parallel()

	got, err := Load([]string{
		"ABL_PORT=8080",
		"ABL_REFRESH=1h30m",
		"ABL_RESOLVER_RESOLVER=unbound",
		"ABL_RESOLVER_STARTUP=30s",
		"ABL_RESOLVER_VERBOSE=true",
		"ABL_REDIS_SERVER=redis",
		"ABL_REDIS_PORT=6380",
		"ABL_REDIS_PASSWORD=Secret_1",
		"ABL_REDIS_DATABASE=2",
		"ABL_BLOCK_LISTS_1=https://example.com/a_b.txt",
		"ABL_BLOCK_ENTRIES_1=ads.example.com",
		"ABL_ALLOW_LISTS_1=https://example.com/allow.txt",
		"ABL_ALLOW_ENTRIES_1=good.example.com",
		"PATH=/bin",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := &Config{
		Port:     8080,
		Refresh:  90 * time.Minute,
		Resolver: Resolver{Resolver: "unbound", Startup: 30 * time.Second, Verbose: true},
		Redis:    Redis{Server: "redis", Port: 6380, Password: "Secret_1", Database: 2},
		Block: List{
			Lists:   map[int]string{1: "https://example.com/a_b.txt"},
			Entries: map[int]string{1: "ads.example.com"},
		},
		Allow: List{
			Lists:   map[int]string{1: "https://example.com/allow.txt"},
			Entries: map[int]string{1: "good.example.com"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	want := &Config{
		Port:     80,
		Refresh:  24 * time.Hour,
		Resolver: Resolver{Startup: 5 * time.Second},
		Redis:    Redis{Port: 6379},
	}

	for name, environ := range map[string][]string{
		"unset":        nil,
		"empty":        {"ABL_PORT=", "ABL_REFRESH=", "ABL_RESOLVER_STARTUP= ", "ABL_REDIS_PORT="},
		"out of range": {"ABL_REFRESH=-1h", "ABL_RESOLVER_STARTUP=1s", "ABL_REDIS_PORT=-1", "ABL_REDIS_DATABASE=-1"},
		"unknown":      {"ABL_SOMETHING_ELSE=1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := Load(environ)
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	for _, variable := range []string{
		"ABL_PORT=http",
		"ABL_PORT=70000",
		"ABL_REFRESH=3600",
		"ABL_RESOLVER_VERBOSE=maybe",
		"ABL_BLOCK_LISTS_FIRST=https://example.com/list.txt",
	} {
		t.Run(variable, func(t *testing.T) {
			t.Parallel()

			if c, err := Load([]string{variable}); err == nil {
				t.Errorf("no error, got %+v", c)
			}
		})
	}
}

func TestListValuesAreOrderedByNumber(t *testing.T) {
	t.Parallel()

	c, err := Load([]string{
		"ABL_BLOCK_LISTS_10=https://example.com/10",
		"ABL_BLOCK_LISTS_2=https://example.com/2",
		"ABL_BLOCK_ENTRIES_3= c.example.com ",
		"ABL_BLOCK_ENTRIES_1=a.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := c.Block.URLs(), []string{"https://example.com/2", "https://example.com/10"}; !slices.Equal(got, want) {
		t.Errorf("URLs: got %q, want %q", got, want)
	}

	if got, want := c.Block.Static(), []string{"a.example.com", "c.example.com"}; !slices.Equal(got, want) {
		t.Errorf("Static: got %q, want %q", got, want)
	}
}
