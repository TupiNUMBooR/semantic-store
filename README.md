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

## Запуск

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

В Compose по умолчанию используется `embeddinggemma-2:740m` и включены debug-логи. Модель и имя базы можно переопределить через `.env`:

```dotenv
EMBEDDING_MODEL=embeddinggemma-2:740m
SQLITE_FILENAME=gemma2-740m.sqlite
```

Указывайте имя уже существующей базы, если хотите сохранить данные. При смене модели используйте отдельный файл базы: модель и размерность векторов проверяются при запуске. Внутренний порт сервиса — `8080`.

## API

Все примеры используют локальный Compose. JSON-запросы ограничены 2 МиБ. Namespace разделяет данные логически, но не является механизмом авторизации. API предназначен для доверенной сети.

### POST /v1/ingest

```bash
curl http://localhost:17031/v1/ingest \
  -H 'Content-Type: application/json' \
  -d '{"namespace":"books","text":"Медитация помогает развивать осознанность."}'
```

Для медиа — `multipart/form-data`:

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
| `query` | Текст запроса |
| `namespace` | Одно пространство, по умолчанию `default` |
| `namespaces` | 1–100 непустых имён вместо `namespace` |
| `content_type` | `*` (по умолчанию), MIME-маска (`image/*`) или точный MIME (`image/avif`), без учёта регистра |
| `limit` | 1–100 результатов, по умолчанию 5 |

`namespace: "*"` или `namespaces: ["*"]` ищет во всей базе. Поля `namespace` и `namespaces` не комбинируются, `*` в списке допускается только отдельно. Фильтры действуют до ранжирования; лимит общий. Некорректная маска возвращает HTTP 400.

Поиск по файлу использует те же фильтры; `namespaces` передаётся JSON-массивом в строковом multipart-поле:

```bash
curl -F 'namespaces=["*"]' -F 'file=@meow.opus' \
  -F 'content_type=text/*' -F 'limit=5' http://localhost:17031/v1/search
```

Пример ответа:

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

Возвращает байты сохранённого объекта с его `Content-Type`. Namespace по умолчанию `default`. Отсутствующий объект или неправильный namespace — HTTP 404.

### POST /v1/remove

```bash
curl http://localhost:17031/v1/remove \
  -H 'Content-Type: application/json' \
  -d '{"namespace":"cats","id":42}'
```

Удаление по положительному целочисленному ID. Ответ: `{"removed":1}` или `{"removed":0}`. Namespace по умолчанию `default`. ID уникальны в пределах базы и не переиспользуются автоматически.

### GET /v1/health

```bash
curl http://localhost:17031/v1/health
```

Проверяет SQLite, Ollama и наличие модели. HTTP 200 (`{"status":"ready"}`) или 503.

## Медиа

Для изображений и аудио нужна мультимодальная модель, например `embeddinggemma-2:740m`.

| Тип | Хранение | Вход Ollama |
|---|---|---|
| Текст | UTF-8 | UTF-8 |
| Изображение | AVIF | PNG |
| Аудио | Opus в Ogg | PCM WAV |

FFprobe определяет формат по содержимому. Статические AVIF и Ogg с единственным потоком Opus сохраняются без перекодирования. Остальные медиа преобразуются FFmpeg; при перекодировании изображений берётся первый кадр без прозрачности. Для ingest эмбеддинг вычисляется из сохраняемого медиа, для search — непосредственно из входного файла после декодирования в PNG/WAV. Отдельная копия оригинала не хранится.

Имя исходного файла не участвует в хеше. При повторной загрузке отсутствующее имя заполняется, существующее не заменяется. Разные форматы одного содержимого могут иметь разные хеши.

Лимиты: входной файл 32 МиБ, каждый преобразованный файл менее 64 МиБ, обработка FFmpeg/FFprobe до 120 секунд. Это ограничения сервиса, а не модели. Видео и автоматическое разбиение не поддерживаются.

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
