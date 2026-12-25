#!/usr/bin/env bash
set -euo pipefail

port="${REDIS_TEST_PORT:-16380}"
tmp="$(mktemp -d)"
redis-server --bind 127.0.0.1 --port "$port" --save "" --appendonly no \
  --maxmemory 2mb --maxmemory-policy volatile-lru >"$tmp/redis.log" 2>&1 &
pid=$!
cleanup() {
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT
cli=(redis-cli -h 127.0.0.1 -p "$port")
for i in {1..30}; do
  if ! kill -0 "$pid" 2>/dev/null; then cat "$tmp/redis.log"; exit 1; fi
  if "${cli[@]}" ping >/dev/null 2>&1; then break; fi
  sleep .1
done
for policy in volatile-lru noeviction; do
  "${cli[@]}" flushall >/dev/null
  "${cli[@]}" config resetstat >/dev/null
  "${cli[@]}" config set maxmemory-policy "$policy" >/dev/null
  "${cli[@]}" rpush highload:window '{"cpu":50,"rps":500}' >/dev/null
  python3 - <<'PY' >"$tmp/requests"
import sys

for index in range(220):
    command = ("SET", f"highload:analysis:{index}", "x" * 16384, "EX", "300")
    sys.stdout.write(f"*{len(command)}\r\n")
    for item in command:
        sys.stdout.write(f"${len(item)}\r\n{item}\r\n")
PY
  printf 'Политика %s\n' "$policy"
  "${cli[@]}" --pipe <"$tmp/requests" >"$tmp/result" 2>&1 || true
  tail -1 "$tmp/result"
  "${cli[@]}" info stats | tr -d '\r' | rg '^evicted_keys:'
  printf 'Событий в защищённом окне: %s\n' "$("${cli[@]}" llen highload:window)"
done
