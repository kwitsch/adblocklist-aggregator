#!/usr/bin/env bash
# Runs an image as it is shipped and checks what it serves: smoke-test.sh <image>
set -euo pipefail

image=$1
network=smoke-test
base=http://127.0.0.1:18080
source_url=https://raw.githubusercontent.com/kwitsch/adblocklist-aggregator/main/LICENSE
source_line='For more information, please refer to <https://unlicense.org>'

cleanup() {
  local rc=$?
  if [ "$rc" -ne 0 ]; then docker logs service || true; fi
  docker rm -f service redis > /dev/null 2>&1 || true
  docker network rm "$network" > /dev/null 2>&1 || true
  exit "$rc"
}
trap cleanup EXIT

fail() {
  echo "::error::$*"
  exit 1
}

# start [docker run options]: starts the service and waits until its health check passes
start() {
  docker rm -f service > /dev/null 2>&1 || true
  docker run -d --name service --network "$network" -p 127.0.0.1:18080:80 \
    -e ABL_RESOLVER_VERBOSE=true -e ABL_REDIS_SERVER=redis "$@" "$image" > /dev/null
  local health
  for _ in $(seq 30); do
    health=$(docker inspect --format '{{.State.Health.Status}}' service)
    if [ "$health" = healthy ]; then return; fi
    sleep 1
  done
  fail "container is $health"
}

docker network create "$network" > /dev/null
docker run -d --name redis --network "$network" redis:8-alpine > /dev/null

echo "Download over verified HTTPS through a separate resolver"
start -e ABL_RESOLVER_RESOLVER=1.1.1.1 -e "ABL_BLOCK_LISTS_1=$source_url" \
  -e ABL_BLOCK_ENTRIES_1=ads.example.com -e ABL_ALLOW_ENTRIES_1=good.example.com
block=$(curl -fsS --max-time 60 "$base/blocklist")
grep -qxF "$source_line" <<< "$block" || fail "blocklist has no downloaded entry"
grep -qxF ads.example.com <<< "$block" || fail "blocklist has no static entry"
[ "$(curl -fsS --max-time 60 "$base/allowlist")" = good.example.com ] || fail "wrong allowlist"
[ "$(curl -fsS "$base/healthcheck")" = ok ] || fail "wrong health check"

# The service publishes a list before it stores it.
for _ in $(seq 10); do
  stored=$(docker exec redis redis-cli exists AdBlockLists-Block_Value AdBlockLists-Allow_Value)
  if [ "$stored" = 2 ]; then break; fi
  sleep 1
done
[ "$stored" = 2 ] || fail "lists were not stored in redis"

echo "Restart with a source that is down: the lists come from redis"
start -e ABL_BLOCK_LISTS_1=http://127.0.0.1:1/ -e ABL_ALLOW_LISTS_1=http://127.0.0.1:1/
[ "$(curl -fsS --max-time 10 "$base/blocklist")" = "$block" ] || fail "blocklist was not restored"
[ "$(curl -fsS --max-time 10 "$base/allowlist")" = good.example.com ] || fail "allowlist was not restored"

echo "Stop on SIGTERM"
docker stop -t 10 service > /dev/null
code=$(docker inspect --format '{{.State.ExitCode}}' service)
[ "$code" = 0 ] || fail "exit code $code after SIGTERM"
