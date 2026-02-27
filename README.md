# Withdrawal Service

REST API сервис для управления выводом средств с баланса пользователя. Go, PostgreSQL, Docker.

## Быстрый старт

```bash
docker compose up --build
```

Сервис запускается на `http://localhost:8080`.

API-токен по умолчанию: `test-token-secret` (задаётся через переменную окружения `API_TOKEN`).

## API

### `POST /v1/withdrawals`

Создание заявки на вывод.

```bash
curl -s -X POST http://localhost:8080/v1/withdrawals \
  -H "Authorization: Bearer test-token-secret" \
  -H "Content-Type: application/json" \
  -d '{
    "user_id": "00000000-0000-0000-0000-000000000001",
    "amount": "100.5",
    "currency": "USDT",
    "destination": "0xabc123def456",
    "idempotency_key": "unique-key-1"
  }'
```

**Ответы:**
- `201 Created` — заявка создана со статусом `pending`
- `400 Bad Request` — невалидные данные (amount <= 0, отсутствуют обязательные поля)
- `409 Conflict` — недостаточный баланс
- `422 Unprocessable Entity` — повторный `idempotency_key` с другим payload

### `GET /v1/withdrawals/{id}`

Получение заявки по ID.

```bash
curl -s http://localhost:8080/v1/withdrawals/{id} \
  -H "Authorization: Bearer test-token-secret"
```

### `POST /v1/withdrawals/{id}/confirm`

Подтверждение заявки — перевод из `pending` в `confirmed`.

```bash
curl -s -X POST http://localhost:8080/v1/withdrawals/{id}/confirm \
  -H "Authorization: Bearer test-token-secret"
```

### `GET /health`

Health check (без авторизации).

## Структура проекта

```
cmd/server/          → точка входа, graceful shutdown
internal/
  config/            → конфигурация из переменных окружения
  model/             → доменные типы
  repository/        → работа с PostgreSQL (balance, withdrawal, ledger)
  service/           → бизнес-логика, управление транзакциями
  api/
    handler/         → HTTP-хендлеры
    middleware/       → auth, structured logging, panic recovery
    router.go        → настройка chi-роутера
migrations/          → SQL-схема + seed-данные
```

## Ключевые решения

### Защита от двойного списания

Баланс защищён стратегией пессимистичной блокировки:

1. Каждый вывод начинается с PostgreSQL-транзакции
2. `SELECT ... FOR UPDATE` захватывает row-level lock на строке баланса пользователя
3. Только одна конкурентная транзакция может удерживать блокировку — остальные ждут
4. Списание баланса и создание withdrawal происходят атомарно внутри одной транзакции
5. `CHECK (amount >= 0)` на таблице `balances` — дополнительная страховка на уровне БД

Это гарантирует, что даже при высокой конкурентной нагрузке баланс не уйдёт в минус и двойное списание невозможно.

### Идемпотентность

Каждый запрос на вывод содержит `idempotency_key`. Механизм:

1. Вычисляется SHA-256 хеш от `user_id + amount + currency + destination`
2. Перед созданием нового withdrawal проверяется наличие записи с тем же ключом
3. Если найдена с совпадающим `request_hash` — возвращается исходный результат (без побочных эффектов)
4. Если найдена с другим хешем — `422 Unprocessable Entity`
5. `UNIQUE` constraint на `idempotency_key` обеспечивает гарантию на уровне БД

### Ledger (журнал операций)

Каждая мутация баланса записывается в таблицу `ledger_entries` внутри той же транзакции. Запись содержит тип операции (`debit`/`credit`), сумму и итоговый баланс. Это обеспечивает полный audit trail.

### Аутентификация

Bearer-токен из переменной окружения `API_TOKEN`, проверяется middleware на всех `/v1/*` маршрутах.

## Запуск тестов

Интеграционные тесты требуют запущенный PostgreSQL:

```bash
# Запустить только postgres
docker compose up -d postgres

# Запустить тесты
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/withdrawals?sslmode=disable" \
  go test ./... -v -count=1

# Остановить
docker compose down
```

Тесты сбрасывают состояние баланса перед каждым тест-кейсом, поэтому могут запускаться как по отдельности, так и вместе.

## Конфигурация

| Переменная     | Описание                     | По умолчанию |
|----------------|------------------------------|--------------|
| `PORT`         | Порт HTTP-сервера            | `8080`       |
| `DATABASE_URL` | Строка подключения к PostgreSQL | —         |
| `API_TOKEN`    | Bearer-токен для авторизации | —            |
