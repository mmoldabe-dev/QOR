# PROJECT_CONTEXT

Карта проекта. При конфликте с кодом верь коду и обнови этот файл. Источник: ТЗ команды (коллективные фонды на Zcash, MVP).

## Назначение

Веб-приложение для общих фондов на Zcash (тестнет). Расход разрешается порогом FROST-подписей (m из n). Доли ключа живут только в браузерах участников; сервер координирует и подписать в одиночку не может. Хакатон, но код пишем как для финтеха: контракты, учёт по проводкам, тесты, метрики.

## Команда

- Мадияр: backend (Go), схема БД, OpenAPI, схемы событий WebSocket.
- Азамат: zcash-svc (Rust), signer-wasm, proto.
- Абай: web (React/TS).
- Едиге: deploy, наблюдаемость, CI, качество.

## Структура монорепо

```
api/openapi/openapi.yaml      контракт фронт <-> api (Мадияр)
api/proto/zcash/v1/*.proto    контракт api <-> zcash-svc (Азамат)
api/events/*.schema.json      схемы событий WebSocket (Мадияр)
backend/                      Go, модульный монолит
  cmd/api/                    точка входа
  internal/platform/          конфиг, логи, метрики, outbox, фоновые задачи, WS-хаб
  internal/modules/<m>/{domain,app,adapters}
  migrations/                 goose, только SQL
zcash-svc/, signer-wasm/      Rust (Азамат), пока не созданы
web/                          React (Абай): Vite+TS strict, Tailwind 4, TanStack Router/Query,
                              клиент из OpenAPI, моки MSW, Vitest + Playwright
deploy/                       compose, caddy, prometheus, grafana, loki (Едиге)
docs/adr/                     архитектурные решения
```

Go-модуль: `github.com/mmoldabe-dev/QOR/backend`, Go 1.26.

## Архитектура

Модульный монолит на Go + отдельный Rust-сервис для всего, что связано с Zcash. Одна БД Postgres: денежные операции атомарны в одной транзакции.
Браузер говорит только с api. api единственный вызывает zcash-svc (gRPC). zcash-svc единственный говорит с сетью Zcash.

Модули backend: identity, funds, membership, ledger, proposals, signing, wallet, pots, splits, reimbursements, loans, deposits, limits, calendar, chat, assistant, analytics, audit, platform.
Слои: `domain` (сущности и правила), `app` (сценарии), `adapters` (Postgres, HTTP, внешние клиенты). Модули общаются через интерфейсы и события, не лезут в таблицы друг друга. Права проверяются в `app`, не только в middleware. Хендлеры тонкие.
Бизнес-логика не знает про Zcash: только порт `PaymentProvider` (`wallet`), для тестов `FakePaymentProvider`.

## Стек backend

net/http + chi, oapi-codegen (strict server), PostgreSQL + pgx v5, sqlc, goose, river (outbox и фоновые задачи), grpc-go + buf, coder/websocket, сессии в httpOnly-cookie + argon2id, slog (JSON), prometheus/client_golang, OpenTelemetry, testify + testcontainers-go, golangci-lint, govulncheck.

Локальные инструменты (go install в ~/go/bin): buf 1.76.0, goose 3.30.2, golangci-lint 2.16.0, sqlc, oapi-codegen.

## Деньги и учёт (критично)

- Суммы только целые zatoshi (int64, 1 ZEC = 1e8). Без float в Go, TS, БД. В OpenAPI сумма строкой: `"amount_zat": "150000000"`.
- Баланс не хранится полем, считается из проводок (двойная запись, сумма проводок транзакции = 0).
- Проводки только добавляются: UPDATE и DELETE запрещены триггером.
- `fund:available` не уходит в минус. Все денежные операции фонда под `SELECT ... FOR UPDATE` строки фонда.
- У каждой ledger-транзакции уникальный `idempotency_key`.
- Счета: `fund:available`, `pot:{id}`, `hold:outgoing`, `hold:guarantee:{id}`, `receivable:loan:{id}`, `external`, `fees`.
- Периодическая сверка ledger с блокчейном, расхождение даёт метрику и алерт.
- Блокчейн источник правды о сумме, ledger о раскладке.

## Контракты

- OpenAPI 3.0.3, префикс `/api/v1`, у каждого ответа `example` (из них Prism отдаёт моки).
- Ошибки RFC 9457 (`application/problem+json`) с машинным кодом (`insufficient_funds`, `limit_exceeded`, `proposal_changed`, `not_a_member`).
- POST, двигающие деньги или голоса: заголовок `Idempotency-Key`.
- Изменение заявки с `version` (optimistic locking), устаревшая версия даёт 409.
- Курсорная пагинация (`cursor`, `limit`).
- WebSocket-события: обёртка `{id, type, fund_id, occurred_at, data}`.
- Контракт меняется только отдельным PR, сгенерированный код руками не правим и коммитим вместе с контрактом.

## Статусы заявки

`voting` -> `approved` | `insufficient_funds` | `rejected` | `cancelled` | `expired`; `approved` -> `signing` -> `broadcast` -> `confirmed` | `failed`; `signing` -> `approved` при просроченной подписи. Изменение суммы или получателя сбрасывает голоса (новая версия).

## Правила кода

- Go: ошибки оборачиваем `fmt.Errorf("...: %w", err)`, `context` везде, без паник, без логирования ошибки на каждом уровне.
- Логи структурные с `request_id` и `fund_id`; ключи, пароли, токены не логируются.
- Комментарии на русском, редко, про причину. Коммиты на английском, Conventional Commits (`feat(ledger): reserve on approval`).
- Секреты только в `.env` (в git `.env.example`). Применённые миграции не меняем.
- Значимое решение оформляется ADR в `docs/adr/`.
- Задача сделана: PR с ревью, тесты (для денег интеграционные на настоящей БД), обновлённый контракт, метрики и логи, работает после `make up`.

## Git и окружение

- main, короткие ветки `feat/`, `fix/`, `contract/`; прямой push в main запрещён.
- Без разрешения пользователя: ветки, push, worktree, создание БД и compose, смена версий и CI.
- Локально: Docker с плагином compose, Postgres на `/var/run/postgresql:5432`. В Docker есть чужие контейнеры, не трогать. Тесты через testcontainers.

## Команды

Локальный API: в `backend/` скопировать `.env.example` в `.env`, указать `DATABASE_URL` и выполнить `go run ./cmd/api`. API читает `.env` из рабочего каталога, переменные окружения имеют приоритет. Служебные ручки: `/healthz`, `/readyz` (проверка PostgreSQL), `/metrics`.

Фронтенд: в `web/` — `npm install`, `npm run dev` (порт 5173, по умолчанию на моках MSW; `VITE_ENABLE_MSW=0` — через прокси на `127.0.0.1:8080`). Команды: `npm run gen:api` (типы из OpenAPI), `npm test`, `npm run test:e2e` (нужен `npx playwright install chromium`), `npm run lint`, `npm run build`. TypeScript зафиксирован на 5.9 (typescript-eslint и openapi-typescript ещё не поддерживают 7).

Планируются в корневом Makefile (Едиге): `make up`, `down`, `gen`, `check`, `deploy`. Пока не созданы.

## Текущее состояние

Этап 0 и Этап 1 (Мадияр) реализованы в `backend`, не закоммичены.

Что есть:
- Модули `internal/modules/{identity,funds,membership,ledger,audit,wallet}`; сборка в `internal/services`, HTTP в `internal/apiserver/httpapi` (chi + strict-server из OpenAPI).
- Миграции 1-7 (`backend/migrations`, встроены в бинарь). Таблицы river создаёт только `MIGRATE_ON_START=true go run cmd/api/main.go` при `APP_ENV=local` (goose + river). Одного `goose up` недостаточно: без таблиц river сервер не стартует.
- Генерация: `sqlc generate` и `oapi-codegen -config oapi-codegen.yaml ../api/openapi/openapi.yaml` из `backend`. Сгенерированный код в `internal/gen` и `*/sqlcgen` в git.
- Безопасность API: cookie `__Host-qor_session`, заголовок `X-CSRF-Protection: 1` и точный `Origin` (`APP_ORIGIN`) на небезопасных методах, `Idempotency-Key` для createFund и createInvite, ошибки problem+json, чужой и несуществующий фонд дают 404.
- Реализованы: auth (register/login/logout/me), funds (create/list/get/update), members (list, смена роли), invites (create/accept), `GET /funds/{id}/audit/verify` (новый, нужно сообщить Абаю), `/ws`. Остальные операции контракта отвечают 501 (keygen, proposals, signing, balance, deposit address).
- Фон: river гоняет outbox в WebSocket-хаб раз в секунду и чистит сессии раз в час.
- Метрики: `http_requests_total`, `http_request_duration_seconds`, `ws_connections`, `ledger_transactions_total{kind}`. Метрики proposals, votes, signing, deposits, drift и zcash_* появятся вместе с их модулями.
- Тесты идут на настоящем Postgres в Docker (`internal/platform/pgtest`, образ `postgres:17-alpine`, `QOR_SKIP_DB_TESTS=1` отключает). Нужен запущенный Docker. Вместо testcontainers-go используется docker CLI.

Переменные окружения: см. `backend/.env.example` (`APP_ORIGIN`, `SECRET_KEY` обязательны вне local).

Известные риски и долги:
- Блокировка строки фонда (`SELECT ... FOR UPDATE`) обязательна в каждой денежной операции: триггер ledger защищает баланс при параллельных коммитах, но без блокировки фонда возможны взаимные блокировки (`40P01`).
- IP клиента берётся из `RemoteAddr`: за прокси нужен доверенный заголовок, иначе лимиты логина считаются по адресу прокси.
- Реальный протокол zcash-svc (proto) ещё не согласован, порт `PaymentProvider` это черновик.
- Версия Go зафиксирована `toolchain go1.26.12`.
- Идемпотентные ответы хранятся в БД как есть (ответы с секретами через этот механизм не пропускать), приглашения идемпотентны через токен, выведенный HMAC из ключа.
- Ключи идемпотентности и лимиты не чистятся по сроку (нужна задача очистки).

Дальше: этап 2 (keygen, proposals, signing) вместе с Азаматом и Абаем.

Абай (web, ветка feat/web-frontend): каркас Vite+React+Tailwind+TanStack, типы из OpenAPI v0, клиент openapi-fetch с CSRF и Idempotency-Key, WS-клиент с переподключением и картой инвалидации, моки MSW с живыми событиями и гостевым режимом (лендинг с описанием проекта и скриншотами на `/`, живое демо на `/demo`, дашборд после входа), дизайн по макетам (зелёная тема, суммы «1 245,90 ZEC», инлайн-голосование ✓/✗), экраны: дашборд, вход/регистрация, фонды, создание фонда, экран фонда, заявка с голосованием и подписью до confirmed, история, уведомления, профиль, приглашение. Тесты: 30 unit (деньги, статусы, WS) + 4 e2e (лендинг, вход, gating действий, путь голос→подпись→confirmed). Ревью OpenAPI со стороны фронта: web/docs/openapi-review.md (замечание про `GET /funds/{id}/audit/verify` учтено — эндпоинт реализован, фронт подхватит типы через `npm run gen:api`). Дальше: доля ключа в IndexedDB+WebCrypto, signer-wasm вместо web/src/lib/signer-stub.ts, три контекста браузера в Playwright.
