# Анализ потока метрик на Go

Сервис принимает события, прогнозирует RPS и отмечает выбросы. Окно из 50 событий общее для всех реплик.

[Презентация](docs/Презентация.pdf) · [Отчёт](docs/Отчёт.pdf) · [Замеры](evidence/) · [Скриншоты](evidence/screens/)

## Запуск в Kind

Нужны Linux с Docker, Go 1.22+, Bash, curl, jq, Kind, kubectl и Helm 3. Проверено с Kind 0.27.0, kubectl 1.32.3, Helm 3.17.3. Для первого запуска нужен интернет. Освободите 8080 и используйте новое имя кластера `highload-s`. Скрипты запускайте из корня проекта.

```bash
go test -count=1 -race ./...
bash scripts/bootstrap.sh
bash scripts/deploy.sh
kubectl --context kind-highload-s -n highload get pods,hpa,ingress
curl -fsS http://127.0.0.1:8080/analyze -H 'Content-Type: application/json' \
  -d '{"timestamp":1797790000000,"cpu":36,"rps":470}'
curl -fsS http://127.0.0.1:8080/metrics | grep '^stream_'
```

Bootstrap создаёт кластер и выбирает его контекст. Deploy собирает бинарный файл для Linux и образ, загружает его в Kind, устанавливает Helm-чарты и применяет YAML. Повторно запускайте только deploy. Папку `CHART_DIR` можно задать для локальных архивов чартов с теми же версиями. Для сборки вручную используйте `bash scripts/build.sh`.

POST /analyze принимает время Unix, CPU от 0 до 100 и RPS от 0 до 10¹². Порядок задаёт запись в Redis. Статистика относится к полю rps. Пока history меньше 50, forecast показывает среднее доступных точек, флаг anomaly выключен. GET /analyze возвращает среднее и p95 последних 1 000 значений. Заголовок X-Cache показывает HIT, MISS или BYPASS. Новая запись удаляет сводку. GET /analyze?cache=off принудительно пересчитывает её.

## Нагрузка и мониторинг

Дождитесь числового значения CPU в HPA. Скрипт scale запускает последовательно 500 RPS на 300 секунд и 1 100 RPS на 90 секунд, затем ждёт возврата к двум репликам. Даже при ошибке первого прогона он собирает второй и возвращает ненулевой код. Время в scale.csv указано в UTC. Запускайте cache после заполнения истории и без одновременных записей.

```bash
bash scripts/scale.sh run
bash scripts/cache.sh run | tee run/cache.log
kubectl --context kind-highload-s -n highload port-forward svc/grafana 3000:80
```

Откройте [нагрузку](http://127.0.0.1:3000/d/traffic/view) и [аномалии](http://127.0.0.1:3000/d/signals/view). В отдельных терминалах можно так же пробросить `svc/prometheus-server 9090:80`, `svc/prometheus-alertmanager 9093:9093` и `deploy/stream 6060:6060`. Для профиля во время нагрузки выполните `go tool pprof -top 'http://127.0.0.1:6060/debug/pprof/profile?seconds=40'`. Локальный Alertmanager показывает активные сигналы без внешней рассылки.

Для отдельного теста Locust установите `locust==2.48.0` в окружение Python 3.12 и запустите `locust -f load/locustfile.py --headless -u 50 -r 50 -t 45s --only-summary`. Он обращается к 127.0.0.1:8080. В работе этот короткий тест проходил до Kind на прямом порту Docker. Основные замеры прошли через Ingress.

Проект рассчитан на запуск в изолированной локальной среде. Redis работает без пароля и постоянного диска, Grafana разрешает просмотр, сервисы доступны через loopback. Основные замеры находятся в `evidence/`, первый запуск с тайм-аутом — в `evidence/baseline/`. Журналы повторной проверки и два снимка Grafana лежат в `evidence/retest/`. Новые замеры пишутся в `run/`. Завершив работу, можно удалить именно этот кластер командой `kind delete cluster --name highload-s`.
