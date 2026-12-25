#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p runs/cache
base="${1:-http://127.0.0.1:8080}"
rate="${RATE:-1000}"
duration="${DURATION:-30s}"
context=kind-highload
kube=(kubectl --context "$context" -n highload)
original="$("${kube[@]}" get deployment highload -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="CACHE_ENABLED")].value}')"
restore() {
  "${kube[@]}" set env deployment/highload "CACHE_ENABLED=$original"
  "${kube[@]}" rollout status deployment/highload --timeout=3m
}
trap restore EXIT
go build -o runs/cache/load ./cmd/load
for cache in true false; do
  "${kube[@]}" set env deployment/highload "CACHE_ENABLED=$cache"
  "${kube[@]}" rollout status deployment/highload --timeout=3m
  curl -fsS "$base/analyze" >/dev/null
  runs/cache/load -url "$base/analyze" -rate "$rate" -duration "$duration" | tee "runs/cache/$cache.json"
done
