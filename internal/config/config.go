// Package config reads the settings of the service from the environment.
package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/v2"
)

const (
	prefix = "ABL_"

	defaultPort      = 80
	defaultRefresh   = 24 * time.Hour
	defaultRedisPort = 6379
	minStartup       = 5 * time.Second
)

// Config holds all settings. The koanf tags name the environment variables:
// redis.server is ABL_REDIS_SERVER.
type Config struct {
	Port     int           `koanf:"port"`
	Refresh  time.Duration `koanf:"refresh"`
	Resolver Resolver      `koanf:"resolver"`
	Redis    Redis         `koanf:"redis"`
	Block    List          `koanf:"block"`
	Allow    List          `koanf:"allow"`
}

// Resolver configures the DNS server that resolves the hosts of the sources.
type Resolver struct {
	// Resolver is an IP address or a host name with an optional port. Empty means the system resolver.
	Resolver string `koanf:"resolver"`
	// Startup is the time the host name of the resolver has to become resolvable.
	Startup time.Duration `koanf:"startup"`
	// Verbose enables debug logging of the whole service.
	Verbose bool `koanf:"verbose"`
}

// Redis configures the optional cache. It is disabled without a server.
type Redis struct {
	Server   string `koanf:"server"`
	Port     int    `koanf:"port"`
	Password string `koanf:"password"`
	Database int    `koanf:"database"`
}

// List configures one served list. The map keys are the numeric suffixes of the environment variables.
type List struct {
	Lists   map[int]string `koanf:"lists"`
	Entries map[int]string `koanf:"entries"`
}

// Load reads the configuration from environ, which has the format of os.Environ, and applies the defaults.
func Load(environ []string) (*Config, error) {
	k := koanf.New(".")

	provider := env.Provider(".", env.Opt{
		Prefix:      prefix,
		EnvironFunc: func() []string { return environ },
		TransformFunc: func(key, value string) (string, any) {
			// An empty variable counts as unset, as in a compose file with ${VAR:-}.
			if strings.TrimSpace(value) == "" {
				return "", nil
			}

			return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(key, prefix)), "_", "."), value
		},
	})
	if err := k.Load(provider, nil); err != nil {
		return nil, fmt.Errorf("read environment: %w", err)
	}

	var c Config
	if err := k.Unmarshal("", &c); err != nil {
		return nil, fmt.Errorf("parse %s* environment variables: %w", prefix, err)
	}

	c.Port = cmp.Or(c.Port, defaultPort)
	if c.Port < 0 || c.Port > 65535 {
		return nil, fmt.Errorf("%sPORT: %d is not a valid port", prefix, c.Port)
	}

	if c.Refresh <= 0 {
		c.Refresh = defaultRefresh
	}

	if c.Redis.Port <= 0 {
		c.Redis.Port = defaultRedisPort
	}

	c.Redis.Database = max(c.Redis.Database, 0)
	c.Resolver.Startup = max(c.Resolver.Startup, minStartup)

	return &c, nil
}

// URLs returns the addresses of the online sources in the order of their numbers.
func (l List) URLs() []string {
	return ordered(l.Lists)
}

// Static returns the entries from the configuration in the order of their numbers.
func (l List) Static() []string {
	return ordered(l.Entries)
}

func ordered(m map[int]string) []string {
	values := make([]string, 0, len(m))
	for _, key := range slices.Sorted(maps.Keys(m)) {
		values = append(values, strings.TrimSpace(m[key]))
	}

	return values
}
