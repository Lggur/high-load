#!/usr/bin/env python3
import argparse
import datetime
import json
import urllib.request

parser = argparse.ArgumentParser(description="Передача метрик и проверка HTTP-ответов")
parser.add_argument("url", help="Базовый адрес сервиса")
parser.add_argument("--burst", action="store_true", help="Отправить 7 выбросов после прогрева окна")
args = parser.parse_args()
base = args.url.rstrip("/")
anchor = datetime.datetime.now(datetime.timezone.utc)
anomalies = 0
for index in range(57 if args.burst else 52):
    is_outlier = args.burst and index >= 50
    timestamp = (anchor + datetime.timedelta(milliseconds=index)).isoformat()
    payload = json.dumps({"timestamp": timestamp, "cpu": 90 if is_outlier else 50,
                          "rps": 900 if is_outlier else 500}).encode()
    request = urllib.request.Request(base + "/metrics", data=payload,
                                     headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=5) as response:
        assert response.status == 202
        result = json.load(response)
        if index >= 50:
            assert result["anomaly"] == is_outlier, result
            anomalies += result["anomaly"]
print(f"Принято событий: {index + 1}. Аномалий после прогрева: {anomalies}.")
with urllib.request.urlopen(base + "/analyze", timeout=5) as response:
    print(json.dumps(json.load(response), ensure_ascii=False))
