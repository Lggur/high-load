# Проверка Ingress и HPA в рабочем Kubernetes

Кластер K3s 1.32.5 работает на одном узле Alpine Linux в локальной виртуальной машине QEMU. Гостевая система включает IP forwarding. QEMU использует программную виртуализацию TCG и пробрасывает порт Traefik только на loopback хоста.

Два начальных pod’а приложения и Redis запущены в namespace highload. Traefik отдаёт `GET /analyze` и `GET /metrics` с HTTP 200. Через тот же Ingress принято 52 события по `POST /metrics`. У HPA сохранены исходные параметры Deployment и манифеста. Запрос CPU составляет 50m, целевая загрузка 70%, границы 2 и 5 реплик.

## Результат

HPA дважды увеличил Deployment по загрузке CPU. Сначала с двух до трёх реплик, затем до пяти. Все пять pod’ов перешли в Ready. В снимке на конец основной нагрузки у них было 0 рестартов. В период восстановления часть подов перезапустилась. При пике нагрузки Metrics API временно возвращал ошибки, после чего снова отдавал CPU. В журнале HPA при пяти репликах зафиксировано 220% от запроса при цели 70%.

Пятиминутная попытка подать 1000 запросов/с через Traefik дала 53,41 выполненной попытки/с и 48,68 успешного ответа/с. Из 300 000 запланированных запросов 14 666 получили успешный ответ, что составляет 4,89%. p95 времени от запланированной отправки до завершения попытки составил 4,74 с. Генератор отбросил 283 907 запросов из-за заполненной очереди на перегруженном стенде. Эти числа относятся к одному узлу с программной виртуализацией и пробросом трафика через Traefik. При последующей проверке с темпом 30 запросов/с все 900 запросов завершились успешно, p95 составил 813,20 мс.

После замеров в работающем VM-стенде настроены тайм-ауты metrics-server. Сбор выполняется раз в 30 секунд, на ответ kubelet отведено 25 секунд, на HTTP-пробы самого metrics-server — 5 секунд. Порог HPA и Deployment приложения остались прежними.

## Материалы проверки

| Файл | Что показывает |
| --- | --- |
| [cluster-before.txt](cluster-before.txt) | Узел Ready, поды Running, API metrics-server доступен |
| [ingress.txt](ingress.txt) | Прогрев окна и HTTP 200 от обоих маршрутов |
| [hpa-baseline.txt](hpa-baseline.txt) | Две готовые реплики перед подачей нагрузки |
| [hpa-watch.txt](hpa-watch.txt) | CPU и число реплик в потоке событий HPA |
| [deployment-watch.txt](deployment-watch.txt) | Число готовых и целевых реплик Deployment |
| [hpa-scaled.txt](hpa-scaled.txt) | Состояние после первого увеличения числа готовых pod’ов |
| [hpa-peak.txt](hpa-peak.txt) | Пять готовых pod’ов и события SuccessfulRescale |
| [hpa-watch.png](hpa-watch.png) | Скриншот фрагментов фактического вывода kubectl |
| [load.json](load.json) | Результаты пяти минут GET /analyze через Traefik |
| [cluster-after.txt](cluster-after.txt) | Поды и HPA в конце нагрузки |
| [recovery.txt](recovery.txt) | Повторные проверки API метрик и Ingress после нагрузочного прогона |
| [load-30rps.json](load-30rps.json) | 30-секундная проверка после снятия основной нагрузки |
| [metrics-server-tcg.json](metrics-server-tcg.json) | Патч тайм-аутов metrics-server для работающей VM |

## Проверка на этом хосте

```bash
systemctl --user status highload-kubernetes-vm
export KUBECONFIG="$HOME/.cache/highload-vm/kubeconfig"
k3s="$HOME/.cache/highload-run/k3s"
"$k3s" kubectl get nodes
"$k3s" kubectl -n highload get pods,ingress,hpa
curl -fsS http://127.0.0.1:18088/analyze
curl -fsS http://127.0.0.1:18088/metrics
```

Для повторного наблюдения запустите `"$k3s" kubectl -n highload get hpa highload -w` в первом терминале. Когда HPA вернётся к двум репликам, подайте нагрузку во втором терминале:

```bash
"$HOME/.cache/highload-vm/load" -url http://127.0.0.1:18088/analyze -rate 1000 -duration 5m
```
