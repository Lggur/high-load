# HighLoad

HighLoad принимает метрики CPU и RPS по HTTP. Обработчики передают задачи через ограниченную очередь, а расчёты выполняют рабочие goroutines. Все экземпляры сервиса используют общее окно событий в Redis. Прогноз на следующий шаг равен среднему за 50 последних событий. Чтобы проверить текущее событие на аномалию, сервис рассчитывает его z-score относительно 50 предыдущих событий. Достаточно, чтобы `|z| > 2` хотя бы для одной метрики.

## Локальный запуск

Для локального запуска нужны Go 1.24+, Redis 7 и Python 3. Запустите Redis и Go-сервис в отдельных терминалах.

```bash
redis-server --save '' --appendonly no --maxmemory 32mb --maxmemory-policy volatile-lru
REDIS_ADDR=127.0.0.1:6379 PPROF_ADDR=127.0.0.1:6060 go run ./cmd/service
```

```bash
go test ./...
go run ./cmd/evaluate
python3 scripts/seed.py http://127.0.0.1:8080
curl -fsS http://127.0.0.1:8080/analyze
curl -fsS http://127.0.0.1:8080/metrics
```

| Метод и путь | Назначение и ответ |
| --- | --- |
| `POST /metrics` | Принимает JSON с полями `timestamp` (RFC 3339), `cpu` (0–100), `rps` (0–10¹²). Возвращает HTTP 202 и аналитику для сохранённой версии окна. |
| `GET /analyze` | Возвращает последний доступный прогноз и результат проверки на аномалию. |
| `GET /metrics` | Возвращает метрики в формате Prometheus. |
| `GET /healthz`, `GET /readyz` | Первый проверяет, что процесс отвечает. Второй проверяет подключение к Redis. |

Порядок событий определяется последовательностью записи в Redis. Прогноз появляется после 50-го события, а проверка на аномалию начинается с 51-го. Если все значения метрики в окне одинаковы, совпадение с ними даёт `z = 0`. При отклонении сервис использует конечное значение `±MaxFloat64`, которое можно записать в JSON.

Сервис хранит кэш результата по версии окна с TTL 60 секунд. При `CACHE_ENABLED=false` он рассчитывает результат заново, сохраняя общее окно в Redis. Чтобы включить профилирование, задайте отдельный адрес через `PPROF_ADDR`.

## Kind

Для развёртывания нужны Docker, Kind, kubectl, Helm и Python 3. Сценарий `scripts/deploy-kind.sh` создаёт кластер `highload`, если его ещё нет, и переключает текущий контекст kubectl на `kind-highload`. Traefik слушает на `127.0.0.1:8080`. Если адрес занят локальным экземпляром HighLoad, остановите его перед запуском сценария.

```bash
mkdir -p runs
scripts/deploy-kind.sh 2>&1 | tee runs/deploy-kind.log
kubectl --context kind-highload -n highload get pods,hpa,ingress
kubectl --context kind-highload -n highload top pods
scripts/measure-kind.sh
```

После пятиминутного прогона в `runs/kind/` останутся замеры нагрузки, вывод `kubectl get hpa -w`, списки подов и сводка HPA. Если `kubectl top` ещё не показывает CPU, дождитесь, пока metrics-server соберёт данные, и повторите запуск.

Цель HPA по умолчанию составляет 70% от запроса CPU в 50m. Если подов не стало больше, посмотрите состояние и события HPA командой `kubectl -n highload describe hpa highload`. При доступных метриках повторите проверку с более высоким `RATE` или меньшим запросом CPU. Если метрики недоступны, проверьте APIService, журналы metrics-server и наличие запросов CPU в Deployment.

## Мониторинг и диагностика

```bash
kubectl --context kind-highload -n monitoring port-forward svc/observability-grafana 3000:80
kubectl --context kind-highload -n monitoring get secret observability-grafana \
  -o jsonpath='{.data.admin-password}' | base64 -d
```

Откройте Grafana на `http://localhost:3000` и войдите как `admin` с паролем из Secret. На дашборде «HTTP-сервис» видны RPS, p95 и обращения к кэшу. На дашборде «Аномалии и масштабирование» можно посмотреть число аномалий за минуту и число реплик. Prometheus опрашивает каждую реплику каждые 5 секунд по настройкам ServiceMonitor.

Дождитесь метрик от всех реплик. Затем отправьте серию выбросов и проверьте, появилось ли уведомление в журнале.

```bash
python3 scripts/seed.py http://127.0.0.1:8080 --burst
kubectl --context kind-highload -n highload logs -f deployment/alert-journal
```

Правило Prometheus отслеживает прирост счётчика аномалий за минуту. Функция `increase` оценивает этот прирост по значениям, полученным при периодическом опросе. Оповещение от Alertmanager можно увидеть в HTTP-журнале.

```bash
scripts/cache-compare.sh
scripts/compare-local.sh
scripts/eviction.sh
```

В обоих режимах кэша сценарий задаёт одинаковый темп и длительность нагрузки. Берите одно прогретое окно и не записывайте в него новые события между прогонами. В кластере HPA может изменить число подов, поэтому укажите число реплик для каждого прогона. В локальном сценарии каждый режим запускается в отдельном процессе с тем же Redis. Генератор измеряет задержку от запланированного времени отправки до полного чтения ответа и выводит p95. Отброшенные запросы входят в число неуспешных.

Чтобы снять профиль pprof в Kind, запустите `kubectl -n highload port-forward deploy/highload 6060:6060` в отдельном терминале. Запросите профиль, пока идёт нагрузка.

```bash
curl -fsS 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30' -o cpu.pprof
go tool pprof -top cpu.pprof
```

При политике `volatile-lru` Redis вытесняет только ключи с TTL. У окна событий и номера его версии TTL нет. При перезапуске Redis данные лабораторного стенда теряются. В рабочей среде каждому устройству понадобится отдельный ключ потока, а повторы доставки нужно обрабатывать идемпотентно.

## Материалы

- [Фактические замеры](evidence/README.md)
- [Проверка Ingress и HPA в рабочем K3s](evidence/kubernetes-live/README.md)
- [Манифесты приложения](deploy/app.yaml) и [мониторинга](monitoring/resources.yaml)
