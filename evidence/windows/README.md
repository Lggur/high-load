# Исходные результаты испытаний на Windows

Журналы и замеры получены на стенде Windows с WSL 2, Docker Desktop и Kind. В отчёте на них можно сослаться как на материалы в каталоге `evidence/windows/` репозитория.

- [Пятиминутный прогон](kind/load.json), [наблюдение HPA](kind/hpa.txt), [события масштабирования](kind/hpa-details.txt) и списки подов [до](kind/pods-before.txt) и [после нагрузки](kind/pods-after.txt).
- Ответы Ingress для [/analyze](ingress-analyze.txt) и [/metrics](ingress-metrics.txt).
- Сравнение [с кэшем](cache/true.json) и [без кэша](cache/false.json).
- [Проверка аналитики в локальном прогоне](../analytics.json), [подача выбросов](alert-trigger.txt) и [доставка оповещения](alert-delivery.log).
- [Журнал развёртывания](deploy-kind.log) и [размер образа в байтах](kind/image-size.txt).
