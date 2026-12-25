#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p runs/local
go build -o runs/local/service ./cmd/service
go build -o runs/local/load ./cmd/load
export HTTP_ADDR="${HTTP_ADDR:-127.0.0.1:18081}"
export REDIS_ADDR="${REDIS_ADDR:-127.0.0.1:6379}"
export GOMAXPROCS="${GOMAXPROCS:-2}"
base="http://$HTTP_ADDR"
pid=
stop() {
  if [[ -n "$pid" ]]; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
}
trap stop EXIT
for cache in true false; do
  CACHE_ENABLED="$cache" runs/local/service >"runs/local/service-$cache.log" 2>&1 &
  pid=$!
  for i in {1..40}; do
    if curl -fs "$base/readyz" >/dev/null; then break; fi
    sleep .2
  done
  if [[ "$cache" == "true" ]]; then python3 scripts/seed.py "$base"; fi
  curl -fsS "$base/analyze" >/dev/null
  runs/local/load -url "$base/analyze" -rate "${RATE:-1000}" -duration "${DURATION:-30s}" | tee "runs/local/cache-$cache.json"
  curl -fsS "$base/metrics" >"runs/local/metrics-$cache.txt"
  stop
  pid=
done
