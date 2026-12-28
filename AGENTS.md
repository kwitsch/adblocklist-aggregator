# Repository instructions

## Language

Keep this repository entirely in English: all text, code, identifiers, comments, log messages, documentation, commit messages, branch names, pull request titles and descriptions, issues, and review comments. This applies even when the conversation with the user is in another language.

## Project

A small Go service that downloads block and allow lists, merges them and serves them over HTTP. It is shipped only as the container image `kwitsch/adblocklists`. `README.md` describes the behavior and every setting.

| Path                 | Content                                                                           |
| -------------------- | --------------------------------------------------------------------------------- |
| `cmd/entrypoint/`    | the service: wiring, signal handling, HTTP client for the downloads               |
| `cmd/healthcheck/`   | the health check binary of the image                                              |
| `internal/config/`   | reads the `ABL_*` environment variables, applies defaults                         |
| `internal/list/`     | downloads, parses and merges the sources of one list; keeps the last good content |
| `internal/updater/`  | refresh loop of one list: restore from the cache, refresh, publish, store         |
| `internal/server/`   | HTTP server and `Document`, the text that is replaced while it is served          |
| `internal/resolver/` | DNS resolution through the configured server                                      |
| `internal/cache/`    | Redis storage                                                                     |
| `.github/scripts/`   | smoke test of the container image, used by CI                                     |

Data flow: `updater` calls `list.Refresh`, sets the result on a `server.Document` and stores it in `cache`. Block and allow list are two independent updaters.

## Commands

```bash
go test ./...                                # unit tests
go test -race ./...                          # as in CI
golangci-lint run                            # linters and format check
golangci-lint fmt                            # format
go mod tidy -diff                            # go.mod and go.sum are tidy
shellcheck .github/scripts/*.sh
actionlint                                   # workflows
hadolint Dockerfile
docker build -t adblocklists . && .github/scripts/smoke-test.sh adblocklists
```

The race detector needs a 48-bit address space on arm64. On a Raspberry Pi it fails with `unsupported VMA range`; run the tests without `-race` there and leave the race check to CI.

## Go

- The binaries are static (`CGO_ENABLED=0`) and run in a `scratch` image: no shell, no files except the CA certificates.
- Prefer the standard library; a new dependency needs a reason.
- Fix a linter finding instead of silencing it. A `//nolint` names its linter and gives the reason.
- Log with `log/slog`. Never log the Redis password.

## Behavior to preserve

- Clients replace their list with whatever they get. Never serve an empty or shortened list because of a failure: a failed download keeps the last good content, and a list that is not available is a 503. The one exception: static entries of the configuration are served even when no source could be loaded; such a result is never stored in Redis.
- Never disable TLS verification: a forged list can block or allow any domain.
- The health check reports that the process answers. It must not depend on the lists or on Redis.
- Redis is optional. A failure of it is logged and never stops the service.
- Names of environment variables, HTTP paths, the Redis keys and the paths in the image are the public interface. Do not change them without need, and name a change in the pull request.
- A new or changed setting is documented in the table in `README.md` in the same change.

## Tests

- Write the test before the logic wherever possible. A bug fix starts with a regression test that fails without the fix.
- Unit tests do not depend on an external network and do not wait for real intervals: `httptest` for sources, `miniredis` for Redis, `testing/synctest` for intervals and timeouts.
- What only shows in the container (certificates, user, health check, signals) belongs in the smoke test.

## CI and releases

- `ci.yml` runs on every pull request: linters, tests with the race detector, smoke test of the image, build for all platforms. It needs no secrets. The smoke test downloads a file from `raw.githubusercontent.com` through the resolver `1.1.1.1`, so an outage of either fails it.
- `publish.yml` runs the same checks and then pushes to Docker Hub: `main` becomes `dev`, a tag such as `1.2.3` becomes `1.2.3` and `latest`.
- Actions are pinned to a commit with the version as a comment; Dependabot updates them. The versions of `golangci-lint`, `actionlint` and `hadolint` in `ci.yml` are raised by hand.

## Commits and pull requests

- Do not commit to `main`. Work on a branch and open a pull request.
- Before the pull request, run the service the way a user does and state in the description what was tried and what it showed.
- Do not add a `Co-authored-by:` trailer or a `Generated with` footer.
