<!-- README.md -->

# Semantic Store

![](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/semantic-store)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/semantic-store)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/semantic-store/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/semantic-store?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/semantic-store)

Легковесное семантическое хранилище с REST API для добавления, удаления и поиска текстов, изображений и аудио по смыслу.

Работает на Go, SQLite, sqlite-vec, FFmpeg и Ollama.

## Быстрый запуск

```bash
docker compose up -d
```

Сервис автоматически инициализирует базу данных и загружает необходимую embedding-модель, если она отсутствует в Ollama.

## Конфигурация

Параметры задаются в `compose.yml`:

| Переменная | По умолчанию | Описание |
|---|---|---|
| `OLLAMA_URL` | — | URL API Ollama |
| `EMBEDDING_MODEL` | — | Embedding-модель, например `bge-m3` |
| `SQLITE_FILENAME` | `semantic-store.sqlite` | Имя файла базы данных |
| `DEBUG_LOGS` | `false` | Подробное логирование |

Сервис использует порт `8080` и хранит базу данных в директории `/data`. В локальном Compose API доступен по адресу `127.0.0.1:17031`.

## API

### Ingest

Добавление текстового фрагмента и его эмбеддинга. Ответ при создании (`201 Created`): `{"id":42,"created":true}`. Повторная загрузка идентичного текста в том же namespace возвращает `200 OK` и `{"id":42,"created":false}` без обращения к Ollama. Сравнение по SHA-256 с префиксом типа (`text` или `media`, затем нулевой байт) и точным исходным содержимым, без нормализации.

```bash
curl -X POST http://localhost:17031/v1/ingest \
  -H 'Content-Type: application/json' \
  -d '{"text":"Медитация помогает развивать осознанность."}'
```

### Search

Поиск семантически близких объектов. `limit` по умолчанию равен 5, допустимый диапазон 1–100. `score` — косинусная близость, а не вероятность.

```bash
curl -X POST http://localhost:17031/v1/search \
  -H 'Content-Type: application/json' \
  -d '{"query":"Как лучше понимать себя?","limit":5}'
```

Поиск по нескольким пространствам: `{"query":"...","namespaces":["book-1","book-2"]}`.
Поиск по всей базе: `{"query":"...","namespaces":["*"]}` (также `"namespace":"*"`).
Без фильтра используется `default`. Поля `namespace` и `namespaces` нельзя комбинировать; список должен содержать 1–100 непустых имён, `*` допускается только отдельно. Эмбеддинг запроса вычисляется один раз, сортировка и `limit` общие для всех выбранных пространств.

Фильтр `content_type` (JSON и multipart): `*` или отсутствие поля — все типы; `text/*`, `image/*`, `audio/*` — семейство MIME; `image/avif` — точный MIME. Регистр не важен. Фильтр применяется вместе с namespace до ранжирования и `limit`, независимо от типа запроса. Некорректная маска возвращает HTTP 400.

Пример ответа:

```json
{
  "results": [
    {
      "id": 42,
      "namespace": "default",
      "content_type": "text/plain",
      "text": "Медитация помогает развивать осознанность.",
      "score": 0.87
    }
  ]
}
```

### Media

Для изображений и аудио используйте модель с мультимодальным embedding API, например `embeddinggemma-2:740m`. Текстовые модели остаются пригодны для текстового поиска.

```bash
curl -F 'namespace=cats' -F 'file=@cat.jpg' http://localhost:17031/v1/ingest
curl -F 'namespaces=["*"]' -F 'file=@meow.opus' -F 'limit=5' http://localhost:17031/v1/search
```

Multipart ingest принимает `file` и необязательный `namespace`. Multipart search принимает `file`, `namespace` или `namespaces` (JSON-массив в строковом поле), `limit` и `content_type`. Поиск возвращает метаданные, `content_type` и score, а поле `text` присутствует только для текста.

Изображения сохраняются как AVIF (при перекодировании — первый кадр, без прозрачности), аудио как Opus в Ogg. Уже готовые статические AVIF и Ogg с единственным потоком Opus сохраняются побайтово без перекодирования; формат определяется FFprobe, а не именем файла. Для эмбеддинга сохранённое медиа декодируется в PNG или PCM WAV. При поиске файл преобразуется напрямую в PNG/WAV без записи в базу. Исходники не сохраняются. Дедупликация исходных байтов выполняется до FFmpeg и Ollama. Разные форматы одного содержимого не обязательно считаются дубликатами. Имя файла из multipart сохраняется в `filename` и возвращается в результатах поиска, если известно. Имя не участвует в хеше. При повторной загрузке старой записи без имени оно заполняется без FFmpeg и Ollama; уже заданное имя не заменяется.

Лимиты первой версии: файл 32 MiB, каждый промежуточный/выходной файл до 64 MiB, обработка FFmpeg до 120 секунд на запрос. Это защитные ограничения сервиса, не измеренные пределы модели. Видео и разбиение аудио не поддерживаются.

### Content

```bash
curl -o cat.avif 'http://localhost:17031/v1/content/42?namespace=cats'
```

`GET /v1/content/{id}` отдаёт исходящий бинарный контент из SQLite (`image/avif`, `audio/ogg`, `text/plain`). Namespace по умолчанию `default`; неправильный namespace или отсутствующий ID возвращает 404.

### Remove

Удаление одной записи по положительному целочисленному ID в указанном пространстве имён. Ответ: `{"removed":1}` при удалении или `{"removed":0}`, если запись отсутствует в этом namespace. Старый запрос с полем `text` больше не поддерживается.

```bash
curl -X POST http://localhost:17031/v1/remove \
  -H 'Content-Type: application/json' \
  -d '{"id":42}'
```

### Health

Проверка доступности SQLite, Ollama и необходимой embedding-модели.

```bash
curl http://localhost:17031/v1/health
```

- `200 OK` — сервис готов к работе.
- `503 Service Unavailable` — сервис не готов к работе.

## Пространства имён

Запросы `ingest`, `search` и `remove` поддерживают необязательное поле `namespace` для логического разделения данных.

По умолчанию используется пространство `default`.

```json
{
  "namespace": "user:123",
  "text": "Пользователь предпочитает краткие ответы."
}
```

Несколько экземпляров сервиса могут использовать общую директорию данных с разными значениями `SQLITE_FILENAME`.

## Инструменты

`search.sh` по умолчанию ищет во всех пространствах. Через `NAMESPACE` можно указать одно имя или список имён через запятую:

```bash
tools/search.sh "запрос"
NAMESPACE=book-1 tools/search.sh "запрос"
NAMESPACE=book-1,book-2 tools/search.sh "запрос" 10
CONTENT_TYPE='text/*' tools/search.sh "магия"
CONTENT_TYPE='image/*' tools/search.sh "магия"
CONTENT_TYPE='audio/*' tools/search.sh "магия"
CONTENT_TYPE='text/*' tools/search.sh --file cat.jpg
```

```bash
tools/ingest.sh --file cat.jpg
NAMESPACE=cats tools/ingest.sh --file meow.opus
tools/search.sh --file cat.jpg 5
DOWNLOAD=false tools/search.sh "кошка"
OPEN=false tools/search.sh "кошка"
NAMESPACE=cats tools/get-content.sh 42 cat.avif
```

`search.sh` выводит JSON в stdout. После успешного запроса он очищает `data/search/*` и скачивает найденные медиафайлы прямо в `data/search/` с именами `rank-namespace-id-filename.ext`. Аргумент `LIMIT` задаёт лимит результатов в ответе API, по умолчанию 5. Из исходного имени убирается расширение, а если имя неизвестно, используется `rank-namespace-id.ext`. Для первого изображения скрипт по умолчанию вызывает `code ./data/search/…` из корня проекта. Путь и вывод `code` идут в stderr. `DOWNLOAD=false` отключает очистку и скачивание, `OPEN=false` отключает открытие. `get-content.sh ID [OUTPUT]` без OUTPUT отдаёт байты в stdout.

```bash
tools/extract-text.sh book.pdf
tools/ingest-lines.sh book-ingest.txt
```

Подготовьте TXT с одним смысловым фрагментом на строку. `ingest-lines.sh` отправляет каждую непустую строку отдельным запросом и обновляет счётчик в терминале. Каждый запрос `ingest` сохраняет один текстовый фрагмент и соответствующий ему эмбеддинг. Повторная отправка идентичного текста в том же namespace возвращает существующий ID. ID уникальны в пределах файла базы и не переиспользуются автоматически после удаления. При запуске существующей мультимодальной базы автоматически добавляется nullable-столбец `filename`, если его нет. ID, хеши, содержимое и эмбеддинги сохраняются. Более ранние текстовые схемы не мигрируются.

Для скриптов нужны `pdftotext` (Poppler), `jq` и `curl`. `ingest-lines.sh` использует `SEMANTIC_STORE_URL` (по умолчанию `http://127.0.0.1:17031`), `NAMESPACE` (`default`). При ошибке скрипт останавливается и сообщает номер строки исходного файла. Уже добавленные записи сохраняются.

При смене embedding-модели используйте новый файл базы и заново загрузите тексты. Namespace не является механизмом авторизации; API предназначен для доверенной сети.

## Архитектура

- **Go** — HTTP API и управление операциями.
- **Ollama** — вычисление эмбеддингов.
- **SQLite** — постоянное хранение содержимого и векторов.
- **sqlite-vec** — векторный поиск.
- **FFmpeg** — преобразование изображений и аудио.
- **Docker Compose** — развёртывание и конфигурация.
