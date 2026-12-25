# HighLoad

HTTP-сервис принимает метрики CPU и RPS и обрабатывает их в goroutines через ограниченную очередь. Все экземпляры используют одно окно в Redis. Для прогноза следующего события сервис усредняет 50 последних значений. Для детекции он сравнивает текущее событие с 50 предшествующими. Событие считается аномальным при `|z| > 2` хотя бы по одной метрике.

## Локальный запуск

Понадобятся Go 1.24+, Redis 7 и Python 3. В разных терминалах выполните:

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

| Метод и путь | Ответ |
| --- | --- |
| `POST /metrics` | Принимает JSON с полями `timestamp` (RFC 3339), `cpu` (0–100), `rps` (0–10¹²). Возвращает HTTP 202 и аналитику для сохранённой версии окна. |
| `GET /analyze` | Возвращает последний доступный прогноз и результат проверки на аномалию. |
| `GET /metrics` | Отдаёт показатели Prometheus. |
| `GET /healthz`, `GET /readyz` | Проверяют готовность процесса и подключение к Redis соответственно. |

События упорядочены по факту записи в Redis. Первые 49 событий прогревают прогноз, первые 50 прогревают детектор. При постоянном окне совпадение получает z = 0, отклонение получает конечное значение ±MaxFloat64 для сериализации в JSON. `CACHE_ENABLED=false` отключает кэш результата. Redis продолжает хранить общее окно. Кэш привязан к версии окна, TTL составляет 60 секунд. Профилирование включается через отдельный адрес `PPROF_ADDR`.

## Kind

Нужны Docker, Kind, kubectl, Helm и Python 3. Развёртывание создаёт или использует кластер `highload` и переключает текущий контекст kubectl на `kind-highload`. Traefik доступен на `127.0.0.1:8080`. Если порт занят локальным сервисом, сначала остановите этот сервис.

```bash
mkdir -p runs
scripts/deploy-kind.sh 2>&1 | tee runs/deploy-kind.log
kubectl --context kind-highload -n highload get pods,hpa,ingress
kubectl --context kind-highload -n highload top pods
scripts/measure-kind.sh
```

`scripts/measure-kind.sh` сохраняет результаты пяти минут нагрузки, поток событий `kubectl get hpa -w`, вывод подов и сводку HPA в `runs/kind/`. Если `kubectl top` ещё не вернул цифры, дождитесь сбора CPU и повторите запуск. При отсутствии роста HPA проверьте `kubectl -n highload describe hpa highload` и повторите проверку при более высоком `RATE` или меньшем CPU request. Исходная цель HPA составляет 70% от запроса 50m. При недоступности метрик проверьте APIService, логи metrics-server и наличие CPU requests в Deployment.

## Мониторинг и диагностика

```bash
kubectl --context kind-highload -n monitoring port-forward svc/observability-grafana 3000:80
kubectl --context kind-highload -n monitoring get secret observability-grafana \
  -o jsonpath='{.data.admin-password}' | base64 -d
```

В Grafana на `http://localhost:3000` войдите пользователем `admin` с паролем из Secret. Дашборд «HTTP-сервис» показывает RPS, p95 и обращения к кэшу. Дашборд «Аномалии и масштабирование» показывает число аномалий за минуту и число реплик. Scrape выполняется каждые 5 секунд для каждой реплики через ServiceMonitor.

После появления метрик всех реплик подайте всплеск и проверьте доставку уведомления:

```bash
python3 scripts/seed.py http://127.0.0.1:8080 --burst
kubectl --context kind-highload -n highload logs -f deployment/alert-journal
```

Prometheus проверяет минутный прирост счётчика. Alertmanager посылает уведомление в HTTP-журнал. Из-за дискретного опроса `increase` даёт оценку минутного прироста.

```bash
scripts/cache-compare.sh
scripts/compare-local.sh
scripts/eviction.sh
```

Сравнение использует одинаковый темп, длительность и прогретое неизменное окно. В кластере HPA может изменить число подов между прогонами. Зафиксируйте его вместе с результатами. Локальный сценарий использует один процесс на вариант и тот же Redis. Генератор отдаёт p95 от запланированного момента запроса до полного чтения ответа и относит отброшенные запросы к неуспешным.

Для pprof в Kind откройте порт `kubectl -n highload port-forward deploy/highload 6060:6060`, затем соберите профиль в параллель с нагрузкой:

```bash
curl -fsS 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30' -o cpu.pprof
go tool pprof -top cpu.pprof
```

Политика `volatile-lru` вытесняет только ключи с TTL. Окно и номер версии хранятся без TTL. При перезапуске Redis данные лабораторного стенда теряются. Для отдельного устройства в рабочей среде понадобится ключ потока, а для повторной доставки событий понадобится идемпотентность.

## Материалы

- [Отчёт](output/pdf/otchet.pdf)
- [Презентация](output/pdf/prezentatsiya.pdf)
- [Фактические замеры и скриншоты](evidence/README.md)
- [Проверка Ingress и HPA в рабочем K3s](evidence/kubernetes-live/README.md)
- [Манифесты приложения](deploy/app.yaml) и [мониторинга](monitoring/resources.yaml)
