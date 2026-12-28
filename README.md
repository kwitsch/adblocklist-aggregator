# adblocklist-aggregator

[![Publish](https://github.com/kwitsch/adblocklist-aggregator/actions/workflows/publish.yml/badge.svg)](https://github.com/kwitsch/adblocklist-aggregator/actions/workflows/publish.yml)

Downloads any number of ad block and allow lists, merges each kind into one sorted list without duplicates, and serves the result over HTTP. A DNS server or another ad blocker then needs one block list and one allow list instead of many.

- Refreshes the sources at a fixed interval. A source that fails keeps its last good content.
- Can use its own DNS server for the downloads, so that it does not depend on the DNS server it feeds.
- Can keep the merged lists in Redis, so that they are available right after a restart.
- Ships as a small static container image for `amd64`, `arm64`, `arm/v7` and `arm/v6`.

## Quick start

```yaml
services:
  adblocklists:
    image: kwitsch/adblocklists:dev
    restart: unless-stopped
    ports:
      - "8080:80"
    environment:
      ABL_REFRESH: 12h
      ABL_RESOLVER_RESOLVER: 9.9.9.9
      ABL_REDIS_SERVER: redis
      ABL_BLOCK_LISTS_1: https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts
      ABL_BLOCK_ENTRIES_1: ads.example.com
      ABL_ALLOW_ENTRIES_1: good.example.com

  redis:
    image: redis:8-alpine
    restart: unless-stopped
```

```bash
docker compose up -d
curl http://localhost:8080/blocklist
```

## Image tags

| Tag         | Content                                   |
| ----------- | ----------------------------------------- |
| `dev`       | latest state of `main`                    |
| `<version>` | release with the git tag of the same name |
| `latest`    | most recent release                       |

## Configuration

The service is configured with environment variables. An empty variable counts as unset. A value that cannot be read, such as a duration without a unit, stops the service at startup with an error message. Numbers and durations below the allowed range fall back to the default.

| Variable                | Default         | Description                                                                                                 |
| ----------------------- | --------------- | ----------------------------------------------------------------------------------------------------------- |
| `ABL_BLOCK_LISTS_<n>`   |                 | URL of a block list                                                                                         |
| `ABL_BLOCK_ENTRIES_<n>` |                 | single entry for the block list                                                                             |
| `ABL_ALLOW_LISTS_<n>`   |                 | URL of an allow list                                                                                        |
| `ABL_ALLOW_ENTRIES_<n>` |                 | single entry for the allow list                                                                             |
| `ABL_REFRESH`           | `24h`           | time between two refreshes                                                                                  |
| `ABL_PORT`              | `80`            | port of the HTTP server                                                                                     |
| `ABL_RESOLVER_RESOLVER` | system resolver | DNS server for the downloads: IP address or host name, optionally with a port                               |
| `ABL_RESOLVER_STARTUP`  | `5s`            | time the host name of that DNS server has to become resolvable, at least `5s`; the service stops afterwards |
| `ABL_RESOLVER_VERBOSE`  | `false`         | debug log of the whole service                                                                              |
| `ABL_REDIS_SERVER`      |                 | host name or IP address of the Redis server; without it nothing is cached                                   |
| `ABL_REDIS_PORT`        | `6379`          | port of the Redis server                                                                                    |
| `ABL_REDIS_PASSWORD`    |                 | password of the Redis server                                                                                |
| `ABL_REDIS_DATABASE`    | `0`             | number of the Redis database                                                                                |

`<n>` is any number that is unique within its group. Durations need a unit, for example `90m` or `12h`.

## HTTP endpoints

| Path           | Response                                                 |
| -------------- | -------------------------------------------------------- |
| `/blocklist`   | merged block list as plain text, one entry per line      |
| `/allowlist`   | merged allow list as plain text, one entry per line      |
| `/healthcheck` | `ok` as soon as the server runs, whatever the list state |

A request that arrives before a list is ready waits for up to two minutes and then gets status 503. A list without any configured source or entry is empty.

`/healtcheck`, the misspelled path of earlier versions, still works.

## How lists are merged

- Entries are kept as they are in the source: the service does not convert between formats such as hosts files and domain lists. Use sources of one format per list.
- Empty lines and lines that start with `#` are dropped.
- A download counts as failed when the status is not 200, the connection breaks, or the source has no entries. The last good content of that source stays in the list.
- After a restart, the entries from Redis stay in the list until every source has been loaded once.
- While no source of a list could be loaded at all, the service tries again every minute. Until then it serves the entries from Redis and the configuration, if there are any, and leaves the content of Redis as it is.

## Notes on operation

- TLS certificates of the sources are verified. For a source with a private certificate authority, mount a directory with its certificate and set `SSL_CERT_DIR` to that directory. The bundled certificates stay valid.
- The container runs as an unprivileged user (`65534`). Port 80 works with the default network settings of Docker. With `network_mode: host`, set `ABL_PORT` to a port above 1023.

## Development

Requires the Go version from `go.mod`.

```bash
go test ./...
golangci-lint run
ABL_PORT=8080 ABL_BLOCK_ENTRIES_1=ads.example.com go run ./cmd/entrypoint
docker build -t adblocklists .
.github/scripts/smoke-test.sh adblocklists
```

[AGENTS.md](AGENTS.md) describes the structure and the rules of the repository.

## License

[The Unlicense](LICENSE)
