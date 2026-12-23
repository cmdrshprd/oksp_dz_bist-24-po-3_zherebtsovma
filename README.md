# Система учёта обращений в поддержку и контроля SLA (`matvey_zherebtsov`)

## 1. Назначение

Веб-приложение и REST API для учёта обращений в службу поддержки, ведения переписки по заявкам и контроля соблюдения SLA первого ответа (вариант 2, префикс `matvey_zherebtsov`).

Основные возможности:
- регистрация обращений с привязкой к категории и сроку реакции `sla_minutes`;
- ролевая модель доступа (`client` и `agent`) поверх HTTP Basic Auth;
- жизненный цикл заявки `new -> in_progress -> closed` с проверкой допустимых переходов;
- добавление комментариев только в статусе `in_progress`;
- расчёт времени первой реакции и признака нарушения SLA (`reaction_minutes`, `sla_breached`) в карточке заявки и сводке по категориям;
- встроенный одностраничный веб-интерфейс (`/` и `/app.js`), CLI-генератор воспроизводимых наборов данных (`cmd/seed`) и стенд измерения производительности (`cmd/bench`).

Вся схема БД и данные изолированы в базе и схеме `matvey_zherebtsov`. В схеме используются только первичные ключи таблиц (`categories_pkey`, `comments_pkey`, `tickets_pkey`, `users_pkey`) без дополнительных индексов и оптимизаций.

## 2. Требования

- Go `1.27.5` (для локальной сборки, запуска тестов, `cmd/seed` и `cmd/bench`)
- PostgreSQL `16` (запускается через Docker Compose или локально)
- Docker и Docker Compose

## 3. Установка и запуск

Все команды выполняются из корня проекта `matvey_zherebtsov/`.

1. Создайте файл `.env` на основе `.env.example` (файл `.env` исключён из Git):

   PowerShell:
   ```powershell
   Copy-Item .env.example .env
   ```

   Bash:
   ```bash
   cp .env.example .env
   ```

2. Соберите и запустите стек (`matvey_zherebtsov_postgres` и `matvey_zherebtsov_app`):

   ```bash
   docker compose up -d --build
   ```

3. Примените DDL-схему (`sql/schema.sql`) в базе данных:

   ```bash
   docker compose exec app /app/server -migrate-only
   ```

4. Заполните базу начальными данными (режим `small` — 50 пользователей, 5 категорий, 300 заявок, 900 комментариев):

   ```bash
   go run ./cmd/seed -mode=small
   ```

   Для рабочего объёма данных (режим `work` — 3000 пользователей, 10 категорий, 60000 заявок, 180000 комментариев):

   ```bash
   go run ./cmd/seed -mode=work
   ```

   При необходимости утилиты `seed` и `bench` также доступны внутри контейнера `app` (`/app/seed` и `/app/bench`).

5. Запустите бенчмарк производительности (5 прогревочных и 30 измеряемых итераций):

   ```bash
   go run ./cmd/bench -warmup=5 -runs=30
   ```

## 4. Переменные окружения

| Переменная | Назначение | Значение по умолчанию / пример |
|---|---|---|
| `DATABASE_URL` | Строка подключения PostgreSQL для `server` и `seed` | `postgresql://app:changeme@localhost:5432/matvey_zherebtsov` |
| `APP_HOST` | Адрес прослушивания HTTP-сервера (`0.0.0.0` в контейнере) | `127.0.0.1` |
| `APP_PORT` | Порт HTTP-сервера на хосте (`127.0.0.1:${APP_PORT}:8080`) | `8080` |
| `POSTGRES_USER` | Имя пользователя PostgreSQL в Docker Compose | `app` |
| `POSTGRES_PASSWORD` | Пароль пользователя PostgreSQL в Docker Compose | `changeme` |
| `POSTGRES_PORT` | Порт PostgreSQL на хосте (`127.0.0.1:${POSTGRES_PORT}:5432`) | `5432` |

## 5. Проверка работоспособности

- Веб-интерфейс и API доступны локально по адресу: `http://127.0.0.1:8080`
- Демонстрационные учётные записи (создаются сидером):
  - Агент поддержки: `demo_agent@matvey.local` / `demo123` (роль `agent`)
  - Клиент: `demo_client@matvey.local` / `demo123` (роль `client`)

Проверка модульных и HTTP-тестов, статического анализа и сборки:

```bash
go test -v ./...
go vet ./...
go build ./...
```

Проверка состава индексов в схеме `matvey_zherebtsov` (должно быть ровно 4 первичных ключа: `categories_pkey`, `comments_pkey`, `tickets_pkey`, `users_pkey`):

```bash
docker compose exec postgres psql -U app -d matvey_zherebtsov -c "SELECT tablename, indexname FROM pg_indexes WHERE schemaname = 'matvey_zherebtsov' ORDER BY tablename, indexname;"
```

Запуск замера производительности на текущей БД:

```bash
go run ./cmd/bench -warmup=5 -runs=30
```

## 6. Программный интерфейс

Все эндпоинты `/api/*` требуют HTTP Basic Auth (`Authorization: Basic ...`). Ответы возвращаются в формате `application/json; charset=utf-8` с заголовком `Cache-Control: no-store`. При передаче заголовка запроса `X-Bench-Metrics: 1` в ответе возвращаются заголовки `X-DB-Time-Ms` и `X-DB-Queries`. Ошибки возвращаются в формате `{"error":"<message>"}`.

| Метод и путь | Роли | Параметры / тело запроса | Успешный ответ | Коды ошибок |
|---|---|---|---|---|
| `GET /api/me` | `client`, `agent` | — | `200 OK`: объект пользователя (`id`, `email`, `full_name`, `role`, `created_at`) | `401`, `500` |
| `GET /api/categories` | `client`, `agent` | — | `200 OK`: `{"items": [{"id", "name", "sla_minutes"}]}` | `401`, `500` |
| `GET /api/tickets` | `client`, `agent` | Query: `page` (>= 1, по ум. `1`), `size` (1..100, по ум. `20`), `status` (`new` \| `in_progress` \| `closed`), `category_id` (> 0) | `200 OK`: `{"items": [...], "total": int, "page": int, "size": int}` | `401`, `422`, `500` |
| `POST /api/tickets` | `client`, `agent` | JSON: `{"title": string, "description": string, "category_id": int64}` | `201 Created`: объект заявки `Ticket` (статус `new`) | `401`, `404`, `422`, `500` |
| `GET /api/tickets/{id}` | `client`, `agent` | Path: `id` (int64 > 0) | `200 OK`: карточка заявки `TicketCard` (`category`, `author`, `comments`, `reaction_minutes`, `sla_breached`) | `401`, `404`, `422`, `500` |
| `PATCH /api/tickets/{id}/status` | `agent` | Path: `id` (int64 > 0); JSON: `{"status": "in_progress" \| "closed"}` (допустимы `new->in_progress`, `in_progress->closed`) | `200 OK`: обновлённый объект заявки `Ticket` | `401`, `403`, `404`, `409`, `422`, `500` |
| `POST /api/tickets/{id}/comments` | `client`, `agent` | Path: `id` (int64 > 0); JSON: `{"body": string}` (только в статусе `in_progress`) | `201 Created`: созданный комментарий `Comment` | `401`, `404`, `409`, `422`, `500` |
| `GET /api/summary` | `agent` | — | `200 OK`: сводка SLA `Summary` (`categories`, `total_open_count`, `total_tickets`, `total_breached_count`, `total_breach_rate`) | `401`, `403`, `500` |
