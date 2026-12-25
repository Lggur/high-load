# Результаты испытаний

Пятиминутная нагрузка на один локальный экземпляр Go-сервиса и Redis 7.4.6 дала 300 000 успешных ответов, 1000 запросов/с и p95 2,78 мс. Использовался прогретый GET /analyze без параллельной записи. Приём метрик проверен отдельной последовательностью событий и выбросов.

| Проверка | Материалы |
| --- | --- |
| Детерминированная аналитика | [Метрики качества](analytics.json), [генератор](../cmd/evaluate/main.go) |
| Приём и чтение | [Прогрев](http-smoke.log), [всплеск](http-burst.log), [параллельная запись через два процесса](http-two-processes.txt) |
| Нагрузка, 5 минут | [Вывод генератора](load-local.json), [счётчики Go](prometheus-local.txt) |
| Сравнение при 1000 RPS, по 30 секунд | [С кэшем](cache-true.json), [без кэша](cache-false.json), [попадания и промахи](cache-hits.txt) |
| pprof и Redis | [Профиль CPU](pprof-top.txt), [вытеснение](redis-eviction.txt) |
| Контейнерный образ | [Манифест, конфигурация и размер архива](container-image.txt) |
| Kubernetes API | [Результат применения](kubernetes-api.txt), [ресурсы мониторинга](kubernetes-monitoring-api.txt), [ограничения хоста](kubernetes-host.txt) |
| Оповещение | [Снимок Prometheus API](prometheus-alerts.json), [уведомление в HTTP-журнале](alert-delivery.json) |

| Режим | Средняя, мс | p95, мс |
| --- | ---: | ---: |
| Кэш включён | 1,276 | 1,994 |
| Кэш отключён | 1,192 | 1,894 |

Кэш увеличил среднюю задержку на 7,1%, а p95 на 5,3%. При попадании сервис последовательно узнаёт версию окна и читает ответ из Redis. При отключённом кэше сервис одним обращением получает снимок из 51 события. Профиль основного теста показывает 46,51% собственных выборок в системных вызовах. Разница кэша измерена одним прогоном на вариант.

## Первый прогон Kubernetes

Результаты повторной проверки в K3s с рабочим узлом собраны [отдельно](kubernetes-live/README.md).

K3s 1.32.5 запущен в режиме без агента для проверки Kubernetes API. API принял манифесты приложения и мониторинга. У Go-подов статус Pending, у HPA показание CPU неизвестно. Запуск рабочего узла без root остановился на net.ipv4.ip_forward=0. Docker-демон в среде недоступен. Трафик через Ingress, рабочий metrics-server и увеличение числа реплик не подтверждены.

Собран Docker-совместимый архив образа highload:local размером 4 247 040 байт через crane, со статическим бинарником на базе scratch. [Архив](../runs/image/highload.tar) доступен локально. Его можно загрузить в Kind командой:

```bash
kind load image-archive runs/image/highload.tar --name highload
```

Сценарий стандартного развёртывания собирает образ из Dockerfile. Сбор Prometheus и доставка Alertmanager проверены напрямую через порт локального Go-сервиса. Оба дашборда открыты в Grafana 13.4.1. Графики HTTP сняты во время отдельной демонстрации мониторинга с целевыми 500 RPS. Панель реплик требует kube-state-metrics на рабочем кластере.

## Скриншоты

Скриншоты 01–07 и 09 показывают фактические ответы и выводы команд в оформлении для чтения. Скриншоты 08 и 10 сняты в Prometheus, 11 и 12 в Grafana.

| № | Снимок |
| --- | --- |
| 01 | [Локальный ответ /analyze](screenshots/01-http-analyze.png) |
| 02 | [Расчёт точности](screenshots/02-analytics.png) |
| 03 | [Пять минут нагрузки](screenshots/03-load.png) |
| 04 | [Сравнение кэша](screenshots/04-cache.png) |
| 05 | [Политики Redis](screenshots/05-redis-eviction.png) |
| 06 | [Профиль CPU](screenshots/06-pprof.png) |
| 07 | [Поды, Ingress и HPA в API](screenshots/07-kubernetes-api.png) |
| 08 | [Активная цель Prometheus](screenshots/08-prometheus-targets.png) |
| 09 | [Доставка оповещения](screenshots/09-alert-delivery.png) |
| 10 | [Правило Prometheus](screenshots/10-prometheus-rule.png) |
| 11 | [Дашборд HTTP и кэша](screenshots/11-grafana-http.png) |
| 12 | [Дашборд аномалий](screenshots/12-grafana-anomalies.png) |
