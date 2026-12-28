// Command healthcheck is the health check of the container image. It exits with 0 when the service answers.
package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"
)

const timeout = 10 * time.Second

func main() {
	if err := check(cmp.Or(os.Getenv("ABL_PORT"), "80")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func check(port string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return fmt.Errorf("invalid port: %w", err)
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/healthcheck", number)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody) //nolint:gosec // G704: the host is always the loopback address
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req) //nolint:gosec // G704: the host is always the loopback address
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %s", resp.Status)
	}

	return nil
}
