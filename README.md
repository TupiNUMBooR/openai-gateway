<!-- README.md -->

# OpenAI Gateway

![OpenAI Gateway](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/openai-gateway)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/openai-gateway)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/openai-gateway/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/openai-gateway?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/openai-gateway)

[GitHub](https://github.com/TupiNUMBooR/openai-gateway) | [GHCR](https://github.com/users/TupiNUMBooR/packages/container/package/openai-gateway)

HTTP-шлюз к OpenAI для генерации ответов и изображений, транскрипции аудио и загрузки файлов. Для генерации ответов и изображений, а также транскрипции шлюз рассчитывает стоимость вызова в долларах по модели, данным `usage` и своей таблице тарифов.

## Запуск

### Конфигурация

Создайте `.env` рядом с `compose.yml`.

```dotenv
OPENAI_API_KEY=
```

Укажите ключ OpenAI в `OPENAI_API_KEY`. Вызывающему приложению этот ключ не нужен.

[Ключи OpenAI API](https://platform.openai.com/api-keys)

### В своём Docker Compose

```yaml
services:
  openai-gateway:
    image: ghcr.io/tupinumboor/openai-gateway:latest
    restart: unless-stopped
    env_file: .env
    environment:
      OPENAI_TEXT_MODEL: ${OPENAI_TEXT_MODEL:-gpt-6-luna}
      OPENAI_TRANSCRIBE_MODEL: ${OPENAI_TRANSCRIBE_MODEL:-gpt-transcribe}
      OPENAI_IMAGE_MODEL: ${OPENAI_IMAGE_MODEL:-gpt-image-2.5-sunburst}
      OPENAI_IMAGE_QUALITY: ${OPENAI_IMAGE_QUALITY:-low}
      DEBUG_LOGS: true
```

Запустите `docker compose up -d openai-gateway`. Из той же сети Compose используйте `http://openai-gateway:8080`.

### Из репозитория

Соберите и запустите шлюз из корня репозитория.

```bash
docker compose up -d --build
curl -fsS http://127.0.0.1:17051/health | jq .
```

Для запуска через OpenVPN сохраните клиентский профиль в `./data/client.ovpn` и добавьте в `.env`:

```dotenv
COMPOSE_FILE=compose.vpn.yml
```

Для Tailscale укажите в `.env` ключ регистрации `TS_AUTHKEY` и Tailscale IP или имя exit node в `TS_EXIT_NODE`. Запустите:

```bash
docker compose -f compose.tailscale.yml up -d --build
```

Чтобы сделать этот вариант основным для репозитория, задайте `COMPOSE_FILE=compose.tailscale.yml` в `.env`. Шлюз доступен по прежнему адресу `http://127.0.0.1:17051`. Модели и качество можно переопределить в `.env` во всех вариантах Compose.

## API

Шлюз отправляет в OpenAI тот же метод, путь и тело запроса со своим ключом. В успешном ответе `response` содержит полный JSON OpenAI, а `cost_usd` — числовую стоимость одного вызова, где она рассчитывается. Примеры ниже показывают только часть полей внутри `response`. Суммы условные.

| Метод и путь | Запрос | Успешный ответ |
| --- | --- | --- |
| `GET /health` | Без тела | `200 {"status":"ok"}`, локальная проверка процесса |
| `POST /v1/responses` | `application/json`, модель и входные данные | `response` и `cost_usd` |
| `POST /v1/audio/transcriptions` | `multipart/form-data`, аудиофайл, модель и `response_format=json` | `response` и `cost_usd` |
| `POST /v1/files` | `multipart/form-data`, файл и назначение | `response` |
| `POST /v1/images/generations` | `application/json`, промпт и явный `size` | `response` и `cost_usd` |

### Генерация ответов

Передайте JSON для Responses API. При отсутствии поля `model` используется `OPENAI_TEXT_MODEL`. Для диалога приложение передаёт нужную историю в `input`.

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

Шлюз ждёт завершения запроса к OpenAI и возвращает ответ целиком. Стоимость рассчитывается по стандартным ставкам OpenAI с учётом входных, кэшированных и выходных токенов. Поле `tools` можно опустить или передать пустым массивом. Из инструментов поддерживаются `web_search` и `image_generation`. Остальные получают `400 unsupported_tool`, неверный формат — `400 invalid_tools`.

### Веб-поиск

Добавьте `"tools": [{"type":"web_search"}]` в запрос к `POST /v1/responses`. С `"tool_choice":"auto"` модель сама решает, нужен ли поиск.

```bash
bash tools/test-web-search.sh 'Найди свежие цены на бананы в Иваново и дай ссылки.'
```

Если шлюз рассчитал стоимость и `num_requests` больше нуля, ответ дополнительно содержит `cost_breakdown_usd`, например `{"web_search": 0.01}`. Поле содержит в долларах отдельные составляющие, уже включённые в `cost_usd`. Шлюз опускает поле, если разбивка недоступна или платные инструменты не использовались. Клиенты используют известные им ключи.

Ссылки на источники приходят в `response.output[].content[].annotations` с типом `url_citation`. Шлюз сохраняет их в ответе. Клиент выводит их пользователю. [Документация OpenAI по веб-поиску](https://developers.openai.com/api/docs/guides/tools-web-search).

### Дополнительная документация

- [Обычные текстовые ответы](https://developers.openai.com/api/docs/guides/text) — как передать промпт и получить текст
- [Структурированные ответы](https://developers.openai.com/api/docs/guides/structured-outputs) — как получить JSON по заданной схеме
- [Инструменты Responses API](https://developers.openai.com/api/docs/guides/tools)

### Изображения в ответе

Добавьте в `tools` объект `{"type":"image_generation","model":"gpt-image-2.5-sunburst","quality":"low"}`. Если модель или качество опущены, шлюз подставляет `OPENAI_IMAGE_MODEL` и `OPENAI_IMAGE_QUALITY`. OpenAI возвращает изображение в base64 в поле `result` элемента `image_generation_call`. [Инструмент генерации изображений](https://developers.openai.com/api/docs/guides/tools-image-generation)

К стоимости текстовой модели прибавляется стоимость по `response.tool_usage.image_gen`. Она отражена в `cost_breakdown_usd.image_generation`. Скидка за кеш учитывается по доступным счётчикам, поэтому оценка может отличаться от итогового счёта OpenAI. Если инструмент использован, но данных о токенах для расчёта нет, шлюз возвращает ответ с `cost_usd: null`.

Проверка авто-вызова инструмента с моделью и качеством шлюза:

```bash
bash tools/test-image-generation.sh user/test-image.png 'Нарисуй рыжего кота в скафандре на Луне.'
```

Скрипт сохраняет PNG и выводит ответ с оценкой стоимости без base64. Оба теста используют `tool_choice: auto` и завершаются с ошибкой, если модель ответила без ожидаемого результата инструмента.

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

Если `model` не указан, шлюз использует модель из `OPENAI_TRANSCRIBE_MODEL`. Для `response_format` поддерживается только `json`, поэтому это поле можно опустить. Стоимость рассчитывается по выбранной модели и данным `usage` из ответа OpenAI.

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

### Генерация изображений

Укажите `size` в формате `ШИРИНАxВЫСОТА`. Если `model` или `quality` пропущены, шлюз использует `OPENAI_IMAGE_MODEL` и `OPENAI_IMAGE_QUALITY`.

```bash
curl -sS --fail-with-body http://127.0.0.1:17051/v1/images/generations \
  -H 'Content-Type: application/json' \
  --data '{"prompt":"Фиолетовый туман над лесом","size":"1088x1920","output_format":"png"}' | jq 'del(.response.data[]?.b64_json)'
```

```json
{
  "response": {
    "data": [{"b64_json": "..."}],
    "usage": {
      "input_tokens": 10,
      "input_tokens_details": {"text_tokens": 10, "image_tokens": 0},
      "output_tokens": 200
    }
  },
  "cost_usd": 0.00605
}
```

Готовое изображение доступно в `response.data[].b64_json`. Клиенты `ask-ai-image` сохраняют его в файл и записывают полученный от шлюза `cost_usd`. Для форматов, размеров и настроек качества см. [руководство по генерации изображений](https://developers.openai.com/api/docs/guides/image-generation).

### Ошибки

| Ситуация | Что получает клиент |
| --- | --- |
| Явно передана пустая или некорректная модель | `400` до вызова OpenAI |
| В таблице нет тарифа для указанной модели | `400 unknown_model_price` до вызова OpenAI |
| OpenAI вернул HTTP-ошибку, например `429` | Исходный HTTP-статус и тело ошибки OpenAI без обёртки |
| Сбой соединения с OpenAI | `502` |
| Истёк таймаут ожидания OpenAI | `504` |
| OpenAI вернул успешный ответ, но стоимость рассчитать не удалось | Успешный HTTP-статус OpenAI, полный `response` и `cost_usd: null` |

При `cost_usd: null` клиент может сохранить результат и отложить списание. При таймауте OpenAI уже мог выполнить запрос. Политику повторов определяет вызывающее приложение.

## Расчёт стоимости

Шлюз читает [таблицу тарифов](src/model-prices.json) один раз при старте. В образе файл находится в `/model-prices.json`. Свою таблицу можно подмонтировать по тому же пути или указать путь к ней через `OPENAI_PRICES_FILE`, затем перезапустить шлюз.

| Операция | Формула |
| --- | --- |
| Генерация ответа | Обычные входные, кэшированные входные, запись кэша и выходные токены × соответствующие ставки. Сумму делим на миллион. |
| Веб-поиск в генерации ответа | К стоимости токенов прибавляется `response.tool_usage.web_search.num_requests × web_search_usd_per_request`. |
| Транскрипция | `usage.seconds × usd_per_minute / 60` при `usage.type == "duration"`. |
| Генерация изображения | Текстовые и графические токены на входе и выходе × соответствующие ставки. Сумму делим на миллион. |
| Загрузка файла | Поле `cost_usd` отсутствует. |

Таблица содержит стандартные ставки, для текста — ставки короткого контекста. При обновлении сверяйте их с [тарифами OpenAI API](https://developers.openai.com/api/docs/pricing) и [ценами на токены изображений](https://developers.openai.com/api/docs/pricing#image-tokens). Для генерации ответа шлюз использует модель из ответа, если OpenAI её вернул. Если API возвращает отдельный идентификатор версии модели, укажите для него тариф в таблице. Оплаченный результат с неизвестной стоимостью возвращается с `cost_usd: null`.

Ставка веб-поиска в стандартной таблице составляет $0.01 за платный вызов. Явный ноль в `num_requests` означает, что надбавки нет. Если счётчик отсутствует и ответ завершён без вызовов поиска и ссылок на источники, шлюз считает только токены. Если по ответу нельзя подтвердить отсутствие поиска, шлюз возвращает полный ответ и `cost_usd: null`. Запрос с поиском и без ставки получает `400 missing_web_search_price` до обращения к OpenAI. [Тарифы инструментов OpenAI](https://developers.openai.com/api/docs/pricing#tools).

## Логи

```log
[2026-12-07T04:42:10.531Z] [INFO] Started openai-gateway (version=dev)
[2026-12-07T04:42:24.251Z] [DEBUG] POST https://api.openai.com/v1/images/generations -> HTTP 200 (12.4s) size="1088x1920" quality="low" model="gpt-image-2.5-sunburst" cost=$0.00605 text_in=10 image_in=0 text_out=0 image_out=200 request_id="req_123"
[2026-12-07T04:42:25.531Z] [ERROR] APP -> GATEWAY | POST /v1/responses -> HTTP 400 (0s) reason=unsupported_tool
[2026-12-07T04:42:27.531Z] [ERROR] POST https://api.openai.com/v1/audio/transcriptions -> HTTP 429 (240ms) request_id="req_124" error.code="rate_limit_exceeded"
[2026-12-07T04:42:28.531Z] [ERROR] POST https://api.openai.com/v1/images/generations -> HTTP 400 (1.12s) request_id="req_126" error.code="invalid_value" error.param="size"
[2026-12-07T04:42:29.531Z] [ERROR] POST https://api.openai.com/v1/audio/transcriptions -> HTTP 200 (820ms) model="gpt-transcribe" cost=unavailable reason=missing_usage request_id="req_125"
[2026-12-07T04:47:30.531Z] [ERROR] POST https://api.openai.com/v1/responses -> timeout (5m0s)
[2026-12-07T04:47:31.531Z] [INFO] Stopped openai-gateway (version=dev)
```

## Проверка

```bash
bash tools/test-openai-gateway.sh 'Сколько будет 2 + 2?'
(cd src && go test ./...)
```

### Ручные прогоны

```bash
tools/respond.sh 'Сколько будет 2 + 2?'
tools/respond.sh --web-search 'Сколько стоят бананы в Иваново?'
tools/generate-image.sh fox.png 1024x1024 'Рыжая лиса в неоновом лесу'
tools/transcribe.sh voice.ogg
tools/see.sh screenshot.png "Что тут написано?"
```
