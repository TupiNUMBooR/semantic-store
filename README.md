<!-- README.md -->

# Semantic Store

![](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/semantic-store)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/semantic-store)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/semantic-store/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/semantic-store?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/semantic-store)

Семантическое хранилище текстов, изображений и аудио с REST API. Поиск по смыслу между всеми поддерживаемыми типами данных.

Go · SQLite · sqlite-vec · FFmpeg · Ollama

## Подключение к своему Docker Compose

Добавьте оба сервиса в `services:` своего `compose.yml`. Имя модели и файла базы задаются прямо в `environment`.

```yaml
services:
  semantic-store:
    image: ghcr.io/tupinumboor/semantic-store:latest
    environment:
      OLLAMA_URL: http://ollama:11434
      EMBEDDING_MODEL: "embeddinggemma-2:740m"
      SQLITE_FILENAME: gemma2-740m.sqlite
    volumes:
      - ./data/semantic-store:/data
    depends_on:
      - ollama

  ollama:
    image: ollama/ollama:latest
    volumes:
      - ./data/ollama:/root/.ollama
```

Запустите `docker compose up -d`. Semantic Store создаст базу и при необходимости загрузит модель в Ollama. Для проверки готовности выполните команду внутри контейнера:

```bash
docker compose exec semantic-store wget -qO- http://127.0.0.1:8080/v1/health
```

Другие сервисы в той же сети Compose могут обращаться к API по адресу `http://semantic-store:8080`. Если Ollama уже запущена, укажите её адрес в `OLLAMA_URL` и уберите из примера сервис `ollama` и зависимость `depends_on`.

## Запуск из репозитория

```bash
docker compose up -d --build
```

Сервис создаёт базу и при необходимости загружает модель в Ollama.
API доступен на `http://127.0.0.1:17031`, Ollama — на `http://127.0.0.1:17032`.

### Конфигурация

| Переменная | По умолчанию в сервисе | Назначение |
|---|---|---|
| `OLLAMA_URL` | — | URL Ollama |
| `EMBEDDING_MODEL` | — | Embedding-модель |
| `SQLITE_FILENAME` | `semantic-store.sqlite` | Имя файла в `/data` |
| `DEBUG_LOGS` | `false` | Подробные логи |

В `compose.yml` этого репозитория используется `embeddinggemma-2:740m` и включены debug-логи. При запуске из репозитория модель и имя базы можно переопределить через `.env`:

```dotenv
EMBEDDING_MODEL=embeddinggemma-2:740m
SQLITE_FILENAME=gemma2-740m.sqlite
```

Указывайте имя уже существующей базы, если хотите сохранить данные. При смене модели используйте отдельный файл базы: модель и размерность векторов проверяются при запуске. Внутренний порт сервиса — `8080`.

## API

Все примеры используют локальный Compose. JSON-запросы ограничены 2 МиБ. API ожидает один JSON-объект с известными полями. Namespace разделяет данные логически, но не является механизмом авторизации. API предназначен для доверенной сети.

Оба маршрута `GET` также принимают `HEAD` и возвращают статус и заголовки без тела.

Ошибки обработчиков возвращаются в JSON-объекте `{"error":"сообщение"}`.

| HTTP | Причина |
|---|---|
| `400` | Некорректное тело запроса, параметры или ID |
| `404` | Запись для указанного ID и namespace отсутствует при чтении содержимого |
| `413` | Превышен лимит размера запроса или файла |
| `422` | Формат медиа не поддерживается или преобразование завершилось ошибкой при загрузке или поиске |
| `500` | Ошибка хранилища |
| `502` | Ollama не вернула корректный эмбеддинг при загрузке или поиске |
| `503` | Проверка готовности обнаружила недоступность SQLite, Ollama или модели |

Для неизвестного маршрута HTTP-сервер возвращает `404`, а для неподдерживаемого метода на существующем маршруте — `405` с заголовком `Allow`.

### POST /v1/ingest

```bash
curl http://localhost:17031/v1/ingest \
  -H 'Content-Type: application/json' \
  -d '{"namespace":"books","text":"Медитация помогает развивать осознанность."}'
```

В JSON поле `text` обязательно и должно содержать хотя бы один непробельный символ. Поле `namespace` можно опустить, тогда используется `default`.

Для медиа используется `multipart/form-data` с одним непустым полем `file` и необязательным полем `namespace`.

```bash
curl -F 'namespace=cats' -F 'file=@cat.jpg' http://localhost:17031/v1/ingest
```

| Ответ | Значение |
|---|---|
| `201 {"id":42,"created":true}` | Создан объект |
| `200 {"id":42,"created":false}` | Объект уже существует |

Дедупликация внутри namespace: SHA-256 от префикса `text` или `media`, нулевого байта и исходных байтов без нормализации. Повторная загрузка не вызывает FFmpeg или Ollama. При одновременной первой загрузке возможен лишний расчёт, но не дубликат записи.

### POST /v1/search

```bash
curl http://localhost:17031/v1/search \
  -H 'Content-Type: application/json' \
  -d '{"query":"магия","namespaces":["*"],"content_type":"image/*","limit":5}'
```

| Поле | Описание |
|---|---|
| `query` | Обязательный непустой текст для поиска через JSON |
| `namespace` | Одно пространство, по умолчанию `default` |
| `namespaces` | 1–100 непустых имён вместо `namespace` |
| `content_type` | `*` (по умолчанию), MIME-маска (`image/*`) или точный MIME (`image/avif`), без учёта регистра |
| `limit` | Целое число от 1 до 100. Если поле пропущено или равно `0`, используется 5 |

`namespace: "*"` или `namespaces: ["*"]` ищет во всей базе. Поля `namespace` и `namespaces` не комбинируются, `*` в списке допускается только отдельно. Фильтры действуют до ранжирования, лимит применяется ко всем результатам. Некорректная маска возвращает HTTP 400.

Для поиска по файлу передайте один непустой `file` вместо `query`. Остальные параметры передаются строковыми полями `multipart/form-data`. Поле `namespaces` содержит JSON-массив.

```bash
curl -F 'namespaces=["*"]' -F 'file=@meow.opus' \
  -F 'content_type=image/*' -F 'limit=5' http://localhost:17031/v1/search
```

При HTTP 200 ответ содержит массив `results`, отсортированный по убыванию `score`. При равных оценках записи идут по возрастанию ID. Если совпадений нет, возвращается `{"results":[]}`.

```json
{
  "results": [
    {
      "id": 42,
      "namespace": "wallpaper",
      "content_type": "image/avif",
      "filename": "forest.jpg",
      "score": 0.87
    }
  ]
}
```

`score` — косинусная близость, не вероятность. Для текста возвращается `text` (например, `{"id":43,"namespace":"books","content_type":"text/plain","text":"Медитация помогает развивать осознанность.","score":0.82}`), для медиа — `filename`, если известно. Бинарное содержимое скачивается отдельно. Тип запроса не ограничивает тип результата.

### GET /v1/content/{id}

```bash
curl -o cat.avif 'http://localhost:17031/v1/content/42?namespace=cats'
```

При HTTP 200 возвращает сохранённое содержимое, включая текст, с заголовками `Content-Type` и `Content-Length`. ID должен быть положительным целым числом. Необязательный параметр `namespace` в URL по умолчанию равен `default`. Отсутствующий объект или неправильный namespace — HTTP 404.

### POST /v1/remove

```bash
curl http://localhost:17031/v1/remove \
  -H 'Content-Type: application/json' \
  -d '{"namespace":"cats","id":42}'
```

Удаление по положительному целочисленному ID. Поле `namespace` можно опустить, тогда используется `default`. При HTTP 200 ответ содержит `{"removed":1}`, если запись удалена, или `{"removed":0}`, если записи с этим ID в указанном namespace не было. ID уникальны в пределах базы и не переиспользуются автоматически.

### GET /v1/health

```bash
curl http://localhost:17031/v1/health
```

Проверяет SQLite, Ollama и наличие модели с общим таймаутом 3 секунды. При успехе возвращает HTTP 200 с `{"status":"ready"}`. При сбое возвращает HTTP 503 с причиной в поле `error`.

## Медиа

Для изображений и аудио нужна мультимодальная модель, например `embeddinggemma-2:740m`.

| Тип | Хранение | Вход Ollama |
|---|---|---|
| Текст | UTF-8 | UTF-8 |
| Изображение | AVIF | PNG |
| Аудио | Opus в Ogg | PCM WAV |

FFprobe определяет формат по содержимому. Статические AVIF и Ogg с единственным потоком Opus сохраняются без перекодирования. Остальные медиа преобразуются FFmpeg; при перекодировании изображений берётся первый кадр без прозрачности. Для ingest эмбеддинг вычисляется из сохраняемого медиа, для search — непосредственно из входного файла после декодирования в PNG/WAV. Отдельная копия оригинала не хранится.

Имя исходного файла не участвует в хеше. При повторной загрузке отсутствующее имя заполняется, существующее не заменяется. Разные форматы одного содержимого могут иметь разные хеши.

Входной файл ограничен 32 МиБ, всё тело multipart-запроса — 32 МиБ + 64 КиБ, каждое текстовое поле — 64 КиБ. Размер каждого преобразованного файла должен быть меньше 64 МиБ. Обработка FFmpeg и FFprobe ограничена 120 секундами. Видео и автоматическое разбиение не поддерживаются.

Существующая мультимодальная база без `filename` мигрируется автоматически, без пересчёта векторов. Более ранние текстовые схемы не мигрируются.

## Инструменты

```bash
tools/ingest.sh "Один текстовый фрагмент"
NAMESPACE=wallpaper tools/ingest.sh --file user/Wallpaper/*
tools/search.sh "магия"
NAMESPACE=book-1,book-2 tools/search.sh "запрос" 10
CONTENT_TYPE='image/*' tools/search.sh "магия"
CONTENT_TYPE='text/*' tools/search.sh --file cat.jpg
NAMESPACE=cats tools/get-content.sh 42 cat.avif
NAMESPACE=cats tools/remove.sh 42
```

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `SEMANTIC_STORE_URL` | `http://127.0.0.1:17031` | Адрес API |
| `NAMESPACE` | `default`, для `search.sh` — `*` | Пространство; поиск принимает список через запятую |
| `CONTENT_TYPE` | `*` | MIME-фильтр поиска |
| `DOWNLOAD` | `true` | Очистить `data/search/*` и скачать найденные медиа |
| `OPEN` | `true` | Открыть первое скачанное изображение в VS Code |

`search.sh` выводит JSON в stdout. Имена скачанных файлов имеют вид `rank-namespace-id-name.ext`, где `rank` — позиция в результатах (`01`, `02`, …), а `name` берётся из исходного имени без расширения. Если исходное имя отсутствует, используется `rank-namespace-id.ext`. Для изображений используется расширение `.avif`, для аудио — `.opus`. `DOWNLOAD=false` отключает очистку и скачивание, `OPEN=false` — открытие. `get-content.sh ID` без выходного файла отдаёт байты в stdout.

### Книги

```bash
tools/extract-text.sh book.pdf book-ingest.txt
NAMESPACE=book-1 tools/ingest-lines.sh book-ingest.txt
```

Подготовьте текст с одним смысловым фрагментом на строку. `ingest-lines.sh` отправляет непустые строки по отдельности, показывает прогресс в терминале и останавливается на первой ошибке с номером строки. Уже добавленные записи сохраняются.

Для CLI нужны Bash, curl и jq; для извлечения PDF — pdftotext (Poppler); для открытия изображений — `code`.

## Тестирование

```bash
tools/test-semantic-store.sh
tools/test-media.sh
tools/benchmark.sh
tools/go-coverage.sh
```

Первые два скрипта требуют запущенного сервиса; медиа-тест также требует мультимодальной модели и локального FFmpeg/FFprobe. Бенчмарк пересоздаёт контейнер с разными моделями и отдельными базами, оставляя последнюю модель запущенной. Покрытие Go-тестов сохраняется в `user/`.

- [Embedding Benchmark](docs/BENCHMARK.md)
- [Нативная поддержка форматов Ollama](docs/media-formats.md)
