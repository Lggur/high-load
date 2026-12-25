# Испытания HighLoad на Windows с WSL 2

Подготовьте Docker Desktop с движком WSL 2 и включите интеграцию для Ubuntu в **Settings → Resources → WSL Integration**. Кластер создаст Kind. На Windows потребуется PowerShell для установки WSL. Сценарии проекта выполняются в Bash внутри Ubuntu. [Docker Desktop с WSL 2](https://docs.docker.com/desktop/features/wsl/) · [Установка WSL](https://learn.microsoft.com/en-us/windows/wsl/install)

## 1. Подготовка

В PowerShell от имени администратора выполните:

```powershell
wsl --install -d Ubuntu-24.04
wsl --update
wsl -l -v
```

Если WSL уже установлен, проверьте, что в столбце VERSION для Ubuntu указано 2. После необходимой перезагрузки запустите Docker Desktop. Затем откройте Ubuntu через `wsl -d Ubuntu-24.04`.

В Ubuntu установите инструменты. Команды скачивания рассчитаны на ПК с Intel или AMD (`uname -m` выводит `x86_64`).

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl golang-go python3 unzip
mkdir -p "$HOME/.local/bin"
export PATH="$HOME/.local/bin:$PATH"
go version
go install sigs.k8s.io/kind@v0.29.0
install -m 0755 "$HOME/go/bin/kind" "$HOME/.local/bin/kind"

temp_dir="$(mktemp -d)"
(
  cd "$temp_dir"
  curl -fsSLO https://dl.k8s.io/release/v1.33.1/bin/linux/amd64/kubectl
  curl -fsSLO https://dl.k8s.io/release/v1.33.1/bin/linux/amd64/kubectl.sha256
  printf '%s  kubectl\n' "$(cat kubectl.sha256)" | sha256sum -c -
  curl -fsSLO https://get.helm.sh/helm-v3.18.5-linux-amd64.tar.gz
  curl -fsSLO https://get.helm.sh/helm-v3.18.5-linux-amd64.tar.gz.sha256sum
  sha256sum -c helm-v3.18.5-linux-amd64.tar.gz.sha256sum
  tar -xzf helm-v3.18.5-linux-amd64.tar.gz
  install -m 0755 kubectl linux-amd64/helm "$HOME/.local/bin/"
)
docker info --format 'Docker server: {{.ServerVersion}}'
kind version
kubectl version --client
helm version --short
```

Команду `export PATH="$HOME/.local/bin:$PATH"` выполните в каждом новом окне Ubuntu. Если Docker daemon недоступен, проверьте, что Docker Desktop запущен и интеграция включена для этой Ubuntu. [Kind v0.29.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.29.0) · [kubectl для Linux](https://kubernetes.io/docs/tasks/tools/install-kubectl-linux/) · [Helm 3](https://helm.sh/docs/v3/intro/install/)

Скопируйте ZIP на Windows. В Ubuntu распакуйте его в домашний каталог Linux, указав точный путь к скачанному файлу:

```bash
unzip "/mnt/c/Users/ИМЯ/Downloads/ИМЯ_АРХИВА.zip" -d "$HOME"
cd "$HOME/HighLoad"
chmod +x scripts/*.sh
go version
go test ./...
mkdir -p runs
go run ./cmd/evaluate | tee runs/analytics.json
```

## 2. Развёртывание и проверка Ingress

```bash
set -o pipefail
scripts/deploy-kind.sh 2>&1 | tee runs/deploy-kind.log
kubectl --context kind-highload get nodes -o wide
kubectl --context kind-highload -n highload get pods,ingress,hpa
kubectl --context kind-highload get apiservice v1beta1.metrics.k8s.io
kubectl --context kind-highload -n highload top pods
```

По умолчанию Ingress доступен на `http://127.0.0.1:8080`. Если установка подов и Traefik прошла, но порт Docker Desktop недоступен из Ubuntu, оставьте в отдельном окне Ubuntu проброс к **сервису Traefik**. Запрос по-прежнему пройдёт правила Ingress.

```bash
kubectl --context kind-highload -n ingress port-forward svc/traefik 18080:80
```

В основном окне установите адрес. При использовании проброса замените порт на 18080.

```bash
export BASE_URL=http://127.0.0.1:8080
python3 scripts/seed.py "$BASE_URL"
curl -fsS -w '\nHTTP %{http_code}\n' "$BASE_URL/analyze" | tee runs/ingress-analyze.txt
curl -fsS -w '\nHTTP %{http_code}\n' "$BASE_URL/metrics" | tee runs/ingress-metrics.txt
```

## 3. Пять минут нагрузки и HPA

Дождитесь двух готовых реплик и числового CPU в выводе HPA. В отдельном окне Ubuntu из каталога проекта запустите наблюдение:

```bash
kubectl --context kind-highload -n highload get deployment highload -w | tee runs/deployment-watch.txt
```

В основном окне запустите тест. Сценарий сам пишет поток `kubectl get hpa -w` в `runs/kind/hpa.txt`.

```bash
RATE=1000 DURATION=5m scripts/measure-kind.sh
```

Во время теста снимите `kubectl -n highload get pods,hpa`, когда реплик стало больше двух. Если HPA не масштабировался, сохраните исходный прогон до эксперимента с темпом или CPU request:

```bash
cp -a runs/kind runs/kind-baseline
kubectl --context kind-highload -n highload describe hpa highload
```

Сначала проверьте, что metrics-server отдаёт CPU и что метрика превышает цель 70% от текущего CPU request. Если нужно отдельно продемонстрировать HPA при том же темпе, можно временно снизить CPU request с 50m до 25m, дождаться нового rollout и повторить прогон. Укажите изменение при отправке результатов. Пятиминутный базовый замер сохранится в `runs/kind-baseline`.

```bash
kubectl --context kind-highload -n highload set resources deployment/highload -c service --requests=cpu=25m,memory=32Mi
kubectl --context kind-highload -n highload rollout status deployment/highload
RATE=1000 DURATION=5m scripts/measure-kind.sh
kubectl --context kind-highload -n highload set resources deployment/highload -c service --requests=cpu=50m,memory=32Mi
kubectl --context kind-highload -n highload rollout status deployment/highload
```

## 4. Кэш, профиль и мониторинг

Когда нагрузочный прогон закончен, дождитесь двух готовых реплик и запустите сравнение кэша. Во время него не отправляйте новые метрики. Зафиксируйте, если HPA поменял число реплик по ходу сравнения.

```bash
RATE=1000 DURATION=30s scripts/cache-compare.sh "$BASE_URL"
```

Для pprof запустите в отдельном окне `kubectl --context kind-highload -n highload port-forward deployment/highload 6060:6060`. Во время отдельного короткого нагрузочного прогона выполните:

```bash
curl -fsS 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30' -o runs/cpu.pprof
go tool pprof -top runs/cpu.pprof | tee runs/pprof-top.txt
```

В отдельном окне откройте Grafana через `kubectl --context kind-highload -n monitoring port-forward svc/observability-grafana 3000:80`. В Windows откройте `http://localhost:3000`. Имя пользователя `admin`. Пароль выведите по команде из [README](../README.md), отдельно от записи экрана.

После появления целей Prometheus подайте всплеск и сохраните доставку уведомления:

```bash
python3 scripts/seed.py "$BASE_URL" --burst | tee runs/alert-trigger.txt
kubectl --context kind-highload -n highload logs -f deployment/alert-journal | tee runs/alert-delivery.log
```

Остановите просмотр логов после появления `HighloadAnomalyBurst` со статусом `firing`.

## 5. Что передать для редактуры отчёта

- Папку `runs` с исходными выводами, включая `load.json`, `hpa.txt`, `hpa-details.txt`, список подов до и после, `cache/true.json` и `cache/false.json`.
- Скриншоты HTTP 200 на обоих маршрутах, двух начальных подов, HPA и Deployment во время роста, результатов нагрузки, двух дашбордов Grafana и доставленного оповещения.
- Модель процессора, объём ОЗУ, число доступных ядер и объём памяти внутри WSL, версии инструментов и сведения о любых изменениях темпа нагрузки или CPU request.

Соберите результаты из каталога проекта:

```bash
tar -czf "$HOME/HighLoad-windows-results.tar.gz" runs
explorer.exe "$HOME"
```

Перешлите получившийся архив и оригиналы скриншотов. Пароль Grafana, kubeconfig и значения Kubernetes Secrets в архив добавлять не нужно.
