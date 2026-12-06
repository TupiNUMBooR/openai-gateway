<!-- README.md -->

# OpenAI Gateway

![OpenAI Gateway](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/openai-gateway)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/openai-gateway)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/openai-gateway/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/openai-gateway?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/openai-gateway)

[GitHub](https://github.com/TupiNUMBooR/openai-gateway) | [GHCR](https://github.com/users/TupiNUMBooR/packages/container/package/openai-gateway)

HTTP-шлюз к OpenAI для генерации ответов, транскрипции аудио и загрузки файлов. Для генерации и транскрипции шлюз рассчитывает стоимость вызова в долларах по модели, данным `usage` и своей таблице тарифов.

## Запуск

### Конфигурация

Создайте `.env` рядом с `compose.yml`.

```dotenv
OPENAI_API_KEY=
DEBUG_LOGS=false
```

Укажите ключ OpenAI в `OPENAI_API_KEY`. Вызывающему приложению этот ключ не нужен. Для подробных HTTP-логов задайте `DEBUG_LOGS=true`.

[Ключи OpenAI API](https://platform.openai.com/api-keys)

### В своём Docker Compose

```yaml
services:
  openai-gateway:
    image: ghcr.io/tupinumboor/openai-gateway:latest
    restart: unless-stopped
    stop_grace_period: 50s
    env_file: .env
```

Запустите `docker compose up -d openai-gateway`. Из той же сети Compose используйте `http://openai-gateway:8080`.

### Из репозитория

Соберите и запустите шлюз из корня репозитория.

```bash
docker compose up -d --build
curl -fsS http://127.0.0.1:17051/health | jq .
```

При запуске через OpenVPN положите клиентский профиль в `./data/client.ovpn`. В конфигурации с Gluetun шлюз использует `network_mode: "service:vpn"`, а порт `127.0.0.1:17051:8080` публикуется на сервисе `vpn`. Из той же сети Compose приложение обращается к `http://vpn:8080`. Для подключения с логином и паролем передайте `OPENVPN_USER` и `OPENVPN_PASSWORD` сервису `vpn`.

## API

Шлюз отправляет в OpenAI тот же метод, путь и тело запроса со своим ключом. В успешном ответе `response` содержит полный JSON OpenAI, а `cost_usd` — числовую стоимость одного вызова, где она рассчитывается. Примеры ниже показывают только часть полей внутри `response`. Суммы условные.

| Метод и путь | Запрос | Успешный ответ |
| --- | --- | --- |
| `GET /health` | Без тела | `200 {"status":"ok"}`, локальная проверка процесса |
| `POST /v1/responses` | `application/json`, модель и входные данные | `response` и `cost_usd` |
| `POST /v1/audio/transcriptions` | `multipart/form-data`, аудиофайл, модель и `response_format=json` | `response` и `cost_usd` |
| `POST /v1/files` | `multipart/form-data`, файл и назначение | `response` |

### Генерация ответов

Передайте JSON для Responses API. Модель выбирает вызывающее приложение. Для диалога приложение передаёт нужную историю в `input`.

```bash
curl -sS --fail-with-body http://127.0.0.1:17051/v1/responses \
  -H 'Content-Type: application/json' \
  --data '{"model":"gpt-6-luna","input":"Сколько будет 2 + 2?","store":false}' |
  jq .
```

```json
{
  "response": {
    "id": "resp_123",
    "status": "completed",
    "output": [
      {
        "type": "message",
        "role": "assistant",
        "content": [{"type": "output_text", "text": "4"}]
      }
    ],
    "usage": {
      "input_tokens": 20,
      "input_tokens_details": {"cached_tokens": 0},
      "output_tokens": 8
    }
  },
  "cost_usd": 0.00018
}
```

Шлюз рассчитывает цену по входным и выходным токенам с учётом кэшированного ввода. Клиент проверяет `response.status` и берёт результат из `response.output`. Версия 1.0.0 рассчитана на синхронный JSON-ответ.

### Транскрипция аудио

```bash
curl -sS --fail-with-body http://127.0.0.1:17051/v1/audio/transcriptions \
  -F 'file=@voice.ogg' \
  -F 'model=gpt-transcribe' \
  -F 'response_format=json' |
  jq .
```

```json
{
  "response": {
    "text": "Привет, Шура"
  },
  "cost_usd": 0.00125
}
```

Текст доступен в `response.text`. Для расчёта цены шлюз использует модель из запроса и данные `usage` из ответа OpenAI.

### Загрузка файлов

Пример загрузки картинки для генерации со сроком хранения 30 дней.

```bash
curl -sS --fail-with-body http://127.0.0.1:17051/v1/files \
  -F 'file=@photo.jpg' \
  -F 'purpose=vision' \
  -F 'expires_after[anchor]=created_at' \
  -F 'expires_after[seconds]=2592000' |
  jq .
```

```json
{
  "response": {
    "id": "file-abc123",
    "object": "file",
    "filename": "photo.jpg",
    "purpose": "vision"
  }
}
```

Подставьте `response.id` в элемент `{"type":"input_image","file_id":"file-abc123"}` при вызове `/v1/responses`. Ответ загрузки содержит только `response`. Стоимость обработки изображения входит в стоимость вызова генерации.

### Ошибки

| Ситуация | Что получает клиент |
| --- | --- |
| Модель отсутствует при генерации или транскрипции | `400` до вызова OpenAI |
| В таблице нет тарифа для указанной модели | Ошибка шлюза до вызова OpenAI |
| OpenAI вернул HTTP-ошибку, например `429` | Исходный HTTP-статус и тело ошибки OpenAI без обёртки |
| Сбой соединения с OpenAI | `502` |
| Истёк таймаут ожидания OpenAI | `504` |
| OpenAI вернул успешный ответ, но стоимость рассчитать не удалось | Успешный HTTP-статус OpenAI, полный `response` и `cost_usd: null` |

При `cost_usd: null` клиент может сохранить результат и отложить списание. При таймауте OpenAI уже мог выполнить запрос. Политику повторов определяет вызывающее приложение.

## Логи

```text
[2026-12-06T03:30:14.608Z] [INFO] Started openai-gateway (version=dev)
[2026-12-06T03:30:15.614Z] [DEBUG] APP -> GATEWAY | GET /health -> HTTP 200 (0s)
[2026-12-06T03:30:16.920Z] [DEBUG] GATEWAY -> OPENAI | POST /v1/responses -> HTTP 200 (820ms) request_id=req_123
[2026-12-06T03:30:16.921Z] [DEBUG] APP -> GATEWAY | POST /v1/responses -> HTTP 200 (821ms)
[2026-12-06T03:30:18.103Z] [ERROR] APP -> GATEWAY | POST /v1/responses -> HTTP 400 (0s) reason=model_required
[2026-12-06T03:30:19.404Z] [ERROR] GATEWAY -> OPENAI | POST /v1/audio/transcriptions -> HTTP 429 (240ms) request_id=req_124
[2026-12-06T03:30:22.127Z] [ERROR] COST | POST /v1/responses | model=gpt-6-luna reason=missing_usage request_id=req_125
[2026-12-06T03:31:01.507Z] [ERROR] GATEWAY -> OPENAI | POST /v1/responses -> timeout (30s)
[2026-12-06T03:31:02.001Z] [INFO] Stopped openai-gateway (version=dev)
```
