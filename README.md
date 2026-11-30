<!-- README.md -->

# Semantic Store

![](docs/banner.avif)

![Latest Release](https://img.shields.io/github/v/release/TupiNUMBooR/semantic-store)
![Release Date](https://img.shields.io/github/release-date/TupiNUMBooR/semantic-store)
![Build](https://img.shields.io/github/actions/workflow/status/TupiNUMBooR/semantic-store/release.yml?label=build&logo=githubactions)

![Top Lang](https://img.shields.io/github/languages/top/TupiNUMBooR/semantic-store?logo=go)
![License](https://img.shields.io/github/license/TupiNUMBooR/semantic-store)

Легковесное семантическое хранилище с REST API для добавления, удаления и поиска текстов по смыслу.

Работает на Go, SQLite, sqlite-vec и Ollama.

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

Добавление текстового фрагмента и его эмбеддинга. Ответ при создании (`201 Created`): `{"id":42,"created":true}`. Повторная загрузка идентичного текста в том же namespace возвращает `200 OK` и `{"id":42,"created":false}` без обращения к Ollama. Сравнение по SHA-256 точных UTF-8 байтов текста, без нормализации.

```bash
curl -X POST http://localhost:17031/v1/ingest \
  -H 'Content-Type: application/json' \
  -d '{"text":"Медитация помогает развивать осознанность."}'
```

### Search

Поиск семантически близких текстовых фрагментов. `limit` по умолчанию равен 5, допустимый диапазон 1–100. `score` — косинусная близость, а не вероятность.

```bash
curl -X POST http://localhost:17031/v1/search \
  -H 'Content-Type: application/json' \
  -d '{"query":"Как лучше понимать себя?","limit":5}'
```

Поиск по нескольким пространствам: `{"query":"...","namespaces":["book-1","book-2"]}`.
Поиск по всей базе: `{"query":"...","namespaces":["*"]}` (также `"namespace":"*"`).
Без фильтра используется `default`. Поля `namespace` и `namespaces` нельзя комбинировать; список должен содержать 1–100 непустых имён, `*` допускается только отдельно. Эмбеддинг запроса вычисляется один раз, сортировка и `limit` общие для всех выбранных пространств.

Пример ответа:

```json
{
  "results": [
    {
      "id": 42,
      "namespace": "default",
      "text": "Медитация помогает развивать осознанность.",
      "score": 0.87
    }
  ]
}
```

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
```

```bash
tools/extract-text.sh book.pdf
tools/ingest-lines.sh book-ingest.txt
```

Подготовьте TXT с одним смысловым фрагментом на строку. `ingest-lines.sh` отправляет каждую непустую строку отдельным запросом и обновляет счётчик в терминале. Каждый запрос `ingest` сохраняет один текстовый фрагмент и соответствующий ему эмбеддинг. Повторная отправка идентичного текста в том же namespace возвращает существующий ID. ID уникальны в пределах файла базы и не переиспользуются автоматически после удаления. Миграций нет: для старой схемы потребуется новый файл базы или повторная загрузка данных.

Для скриптов нужны `pdftotext` (Poppler), `jq` и `curl`. `ingest-lines.sh` использует `SEMANTIC_STORE_URL` (по умолчанию `http://127.0.0.1:17031`), `NAMESPACE` (`default`). При ошибке скрипт останавливается и сообщает номер строки исходного файла. Уже добавленные записи сохраняются.

При смене embedding-модели используйте новый файл базы и заново загрузите тексты. Namespace не является механизмом авторизации; API предназначен для доверенной сети.

## Архитектура

- **Go** — HTTP API и управление операциями.
- **Ollama** — вычисление эмбеддингов.
- **SQLite** — постоянное хранение текстов и векторов.
- **sqlite-vec** — векторный поиск.
- **Docker Compose** — развёртывание и конфигурация.
