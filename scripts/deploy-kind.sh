#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

cluster=highload
if ! kind get clusters | grep -Fxq "$cluster"; then
  kind create cluster --name "$cluster" --config deploy/kind.yaml
fi
kubectl config use-context "kind-$cluster"
docker build -t highload:local .
mkdir -p runs/kind
docker image inspect highload:local --format '{{.Size}}' | tee runs/kind/image-size.txt
test "$(cat runs/kind/image-size.txt)" -lt 300000000
kind load docker-image highload:local --name "$cluster"

helm upgrade --install traefik traefik --repo https://traefik.github.io/charts \
  --namespace ingress --create-namespace --version 37.4.0 \
  --set service.type=NodePort --set ports.web.nodePort=30080 \
  --set ingressClass.isDefaultClass=false --wait --timeout 5m
helm upgrade --install metrics-server metrics-server --repo https://kubernetes-sigs.github.io/metrics-server/ \
  --namespace kube-system --version 3.13.0 \
  --set 'args[0]=--kubelet-insecure-tls' --wait --timeout 5m

kubectl apply -f deploy/app.yaml
kubectl -n highload rollout restart deployment/highload
kubectl -n highload rollout status deployment/redis --timeout=3m
kubectl -n highload rollout status deployment/highload --timeout=3m

helm upgrade --install observability kube-prometheus-stack \
  --repo https://prometheus-community.github.io/helm-charts \
  --namespace monitoring --create-namespace --version 75.15.1 \
  -f monitoring/values.yaml --wait --timeout 10m
kubectl -n monitoring create configmap highload-dashboards \
  --from-file=monitoring/dashboards --dry-run=client -o yaml | kubectl apply -f -
kubectl -n monitoring label configmap highload-dashboards grafana_dashboard=1 --overwrite
kubectl apply -f monitoring/alert-journal.yaml -f monitoring/resources.yaml
kubectl -n highload rollout status deployment/alert-journal --timeout=3m
kubectl get pods -A
kubectl get apiservice v1beta1.metrics.k8s.io
python3 scripts/seed.py http://127.0.0.1:8080
curl -fsS http://127.0.0.1:8080/metrics
