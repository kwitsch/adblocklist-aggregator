// Package cache keeps the merged lists in Redis, so that they are available right after a restart.
package cache

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kwitsch/adblocklist-aggregator/internal/config"
)

const timeout = 30 * time.Second

// Cache stores lists in Redis.
type Cache struct {
	client *redis.Client
}

// New returns a cache for the configured server. It connects on first use.
func New(cfg config.Redis) *Cache {
	return &Cache{client: redis.NewClient(&redis.Options{
		Addr:     net.JoinHostPort(cfg.Server, strconv.Itoa(cfg.Port)),
		Password: cfg.Password,
		DB:       cfg.Database,
	})}
}

// Load returns the stored text of a list. It is empty when nothing is stored.
func (c *Cache) Load(ctx context.Context, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	text, err := c.client.Get(ctx, key(name)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return "", fmt.Errorf("load %s list from redis: %w", name, err)
	}

	return text, nil
}

// Store replaces the stored text of a list.
func (c *Cache) Store(ctx context.Context, name string, text []byte) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := c.client.Set(ctx, key(name), text, 0).Err(); err != nil {
		return fmt.Errorf("store %s list in redis: %w", name, err)
	}

	return nil
}

// Close closes the connections to the server.
func (c *Cache) Close() error {
	return c.client.Close()
}

func key(name string) string {
	return "AdBlockLists-" + name + "_Value"
}
