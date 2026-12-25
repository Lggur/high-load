#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

mkdir -p runs/kind
kube=(kubectl --context kind-highload -n highload)
base="${BASE_URL:-http://127.0.0.1:8080}"

"${kube[@]}" rollout status deployment/highload --timeout=3m
"${kube[@]}" get pods -o wide | tee runs/kind/pods-before.txt
"${kube[@]}" top pods | tee runs/kind/cpu-before.txt
python3 scripts/seed.py "$base" | tee runs/kind/ingress.txt
go build -o runs/kind/load ./cmd/load
"${kube[@]}" get hpa -w >runs/kind/hpa.txt &
watch_pid=$!
trap 'kill "$watch_pid" 2>/dev/null || true' EXIT
runs/kind/load -url "$base/analyze" -rate "${RATE:-1000}" -duration "${DURATION:-5m}" | tee runs/kind/load.json
"${kube[@]}" get pods -o wide | tee runs/kind/pods-after.txt
"${kube[@]}" describe hpa highload >runs/kind/hpa-details.txt
curl -fsS "$base/metrics" >runs/kind/metrics.txt
