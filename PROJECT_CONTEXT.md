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

Backend (Мадияр). Этап 1 в main (platform, identity, funds, membership, ledger, audit, ws-хаб, outbox), заявки и голосование (PR #6). Этапы 2 и 3 бэкенда готовы в ветке, ждут ревью:
- Нумерация этапов по `web/docs/screens.md`: 2 = DKG и кошелёк, 3 = путь заявка -> подпись -> отправка -> confirmed.
- `keygen`: DKG-сессии (round1, round2, finalize, регистрация кошелька, `Maintain` по таймеру), `frost_identifier` участникам, фонд `active`. Блокировка состава подписантов в membership (`signer_roster_locked`).
- `wallet`: `fund_wallets`, адреса участников, `chain_transactions`, watcher потока `WatchTransactions` (курсор в той же транзакции, пополнение зачисляется в ledger ровно один раз, хук `OnDeposit` будит повтор резерва), баланс, адрес пополнения, история, сверка ledger с блокчейном (метрика `ledger_chain_mismatch_zat`, только алерт, без автокоррекции).
- `signing`: сессия подписи после одобрения (подписанты = проголосовавшие «за»), пакет через `BuildSigningPackage` вне блокировки фонда, доли, `AggregateAndBroadcast` с одним и тем же `request_id` при повторах, истечение с заменой сессии (до 3 попыток, затем `failed` и возврат резерва), исход из watcher (`OnTxConfirmed` -> `Settle`, `OnTxFailed` -> `Release`), опрос `TransactionStatus` для зависших. Фоновое задание `maintain_signing` раз в 2 с.
- Провайдер: `PaymentProvider` обновлён под proto v0 (курсоры, `CancelSigningPackage`, `MaxFee`, `VerificationPayload`). Реальный gRPC-клиент `wallet/adapters/grpc` (код `internal/gen/zcash/v1` генерирует `buf generate`). Выбор в `apiserver/provider.go`: `ZCASH_SVC_ADDR` задан -> gRPC (TLS по умолчанию вне local); иначе `FakePaymentProvider` только при `APP_ENV=local`; иначе API не стартует.
- Заглушек 501 больше нет, кроме `ConnectEvents` (WS собран отдельно). Миграции 00001-00015.
- Ограничения: `eligible` в сводке голосов считается по текущему числу подписантов; события `tx.*` и `proposal.approved` для замены сессии переиспользуют существующие схемы; настоящий zcash-svc и signer-wasm (Азамат) ещё не подключены, форматы байтов FROST не подтверждены спайком.
- Этап 4 в ветке (стеком поверх этапов 2-3): копилки, займы, возмещения, разделение расходов. Лимиты трат решением владельца не делаем. Миграции 00012-00015.
  - Копилки (`pots`): счёт `pot:{id}`. Любой перенос в копилку и из неё это заявка `kind=pot_transfer` с голосованием порога без подписи в сети: при пороге сразу `ledger.Transfer`, статус `confirmed`. Расход из копилки: `spend` с `source_pot_id`, резерв, возврат остатка комиссии и release идут на счёт копилки. Закрыть можно пустую копилку без открытых заявок.
  - Займы (`loans`): заявка `kind=loan` проходит как расход; после подтверждения сетью сумма идёт на `receivable:loan:{id}`, создаётся заём (без процентов). Возврат: owner/admin/заёмщик засчитывают подтверждённое пополнение на адрес заёмщика (`receivable -x, external +x`), пополнение засчитывается не больше своей суммы. Заёмщик должен сначала запросить свой `deposit-address`, иначе пополнение не привязывается к нему.
  - Возмещения: заявка `kind=reimbursement`, получатель только автор, дальше как расход.
  - Разделение расходов и долги (`splits`): учёт вне ledger, равное деление с остатком первым участникам, сальдо и минимальные переводы, расчёт записывает кредитор (owner/admin/member). Блокировка `debts:<fund>` (advisory).
  - Ledger обобщён: `Reserve/Release/Settle` принимают счёт-источник, есть `Transfer`, `SettleToAsset`, `ApplyRepayment`, `OpenAccount`.
  - Голос «за» по `pot_transfer` всё равно требует commitment (CHECK из 00008), хотя подписи нет; клиент должен слать его.
- Локальный стенд: `/dev/funds/{id}/deposit` (опц. `member_id`) и `/dev/tx/{txid}/confirm|fail` только при `APP_ENV=local` с fake-провайдером.
- Дальше: этап 5 (чат, ИИ-помощник, календарь, аналитика, временные фонды и закрытие, гарантии, семейный режим) и интеграция с настоящим zcash-svc.

Абай (web, ветка feat/web-key-storage): каркас Vite+React+Tailwind+TanStack, типы из OpenAPI v0, клиент openapi-fetch с CSRF и Idempotency-Key, WS-клиент с переподключением и картой инвалидации, моки MSW с живыми событиями и гостевым режимом (лендинг с описанием проекта и скриншотами на `/`, живое демо на `/demo`, дашборд после входа), дизайн 1:1 по «Zcash Fund дизайн экранов.html» (Manrope, токены и классы .card/.btn/.pill, суммы «1 245,90 ZEC», инлайн-голосование ✓/✗), экраны: дашборд, вход/регистрация, фонды, создание фонда, экран фонда, заявка с голосованием и подписью до confirmed, история, уведомления, профиль, приглашение. Этап 2 начат: хранилище доли ключа (IndexedDB+WebCrypto, AAD-привязка к фонду, разблокировка на сессию, бэкап, атомарные nonces) и адаптер signer.d.ts v0 с точкой подмены на @qor/signer-wasm. Тесты: 50 unit + 4 e2e. Ревью OpenAPI: web/docs/openapi-review.md. Дальше: карточка «Ключ фонда» в UI, экран DKG, три контекста браузера в Playwright.
