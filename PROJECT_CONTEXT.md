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
zcash-svc/                    Rust (Азамат): кошельки фондов, gRPC по api/proto
crates/qor-frost/             Rust (Азамат): ключ фонда ZIP 2005, форматы байтов FROST
signer-wasm/                  Rust -> wasm (Азамат): @qor/signer-wasm, интерфейс signer.d.ts
Cargo.toml                    Rust-workspace (qor-frost, signer-wasm, zcash-svc); спайк zcash-svc/spike-frost отдельно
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

Фронтенд (продукт назван QOR; ZEC основная валюта, рядом справочно «≈ N ₸» по курсу бэкенда, вся арифметика на bigint в `web/src/lib/fiat.ts`; чат вынесен в основное меню `/chat` с выбором фонда и выезжающей панелью на экранах фонда; адрес получателя вводит `RecipientField` с выбором из недавних; при создании ключа пароль подтверждается дважды и требуется бэкап; подробности в `web/docs/screens.md`): в `web/` — `npm install`, `npm run dev` (порт 5173, по умолчанию настоящий бэкенд через прокси на `VITE_BACKEND_URL`, по умолчанию `127.0.0.1:8080`, с подстановкой Origin `VITE_APP_ORIGIN`; `VITE_ENABLE_MSW=1` — моки MSW без бэкенда). Команды: `npm run gen:api` (типы из OpenAPI), `npm test`, `npm run test:e2e` (нужен `npx playwright install chromium`), `npm run lint`, `npm run build`. TypeScript зафиксирован на 5.9 (typescript-eslint и openapi-typescript ещё не поддерживают 7).

Планируются в корневом Makefile (Едиге): `make up`, `down`, `gen`, `check`, `deploy`. Пока не созданы.

## Текущее состояние

zcash-svc (Азамат), ветка `feat/zcash-svc`: все методы proto v0, синк через lightwalletd, события пополнений и исходящих, блокировка нот под пакет, повторная отправка до конца срока, метрики `zcash_sync_height`/`zcash_chain_tip_height`. Проверен в testnet сквозным примером (`zcash-svc/README.md`). Форматы байтов v1 в `api/proto/README.md`, код в `crates/qor-frost`. Команды: `cargo test`, `cargo clippy --all-targets`, `cargo run -p zcash-svc`. Образ: `docker build -f zcash-svc/Dockerfile .` (контекст — корень). Операционный кошелёк для лимитов: `RegisterOperationalWallet`, `SendFromOperationalWallet`, `GetBalance{operational}`, флаг `operational` в событиях; ключ из `ZCASH_OPERATIONAL_SEED` (секрет, `.env`), порядок вызовов в `api/proto/README.md`. Документ для жюри: `docs/keys-and-signing.md`.

signer-wasm (Азамат): `@qor/signer-wasm` по `signer.d.ts`: DKG с шифрованием второго раунда (X25519 + XChaCha20-Poly1305) и кодом безопасности, commitments, подпись только после сверки PCZT с approved (суммы, получатели, сдача фонду, шифротексты, комиссия). Проверен в testnet: ключ из DKG signer'а, платёж подписан его долями (`signer-wasm/README.md`). Сборка `npm run build` в `signer-wasm/` (нужны clang и wasm-bindgen-cli), тесты `cargo test -p qor-signer-wasm` и `npm test`.

Backend (Мадияр). Этап 1 в main (platform, identity, funds, membership, ledger, audit, ws-хаб, outbox), заявки и голосование (PR #6). Этапы 2 и 3 бэкенда готовы в ветке, ждут ревью:
- Нумерация этапов по `web/docs/screens.md`: 2 = DKG и кошелёк, 3 = путь заявка -> подпись -> отправка -> confirmed.
- `keygen`: DKG-сессии (round1, round2, finalize, регистрация кошелька, `Maintain` по таймеру), `frost_identifier` участникам, фонд `active`. Блокировка состава подписантов в membership (`signer_roster_locked`).
- `wallet`: `fund_wallets`, адреса участников, `chain_transactions`, watcher потока `WatchTransactions` (курсор в той же транзакции, пополнение зачисляется в ledger ровно один раз, хук `OnDeposit` будит повтор резерва), баланс, адрес пополнения, история, сверка ledger с блокчейном (метрика `ledger_chain_mismatch_zat`, только алерт, без автокоррекции).
- `signing`: сессия подписи после одобрения (подписанты = проголосовавшие «за»), пакет через `BuildSigningPackage` вне блокировки фонда, доли, `AggregateAndBroadcast` с одним и тем же `request_id` при повторах, истечение с заменой сессии (до 3 попыток, затем `failed` и возврат резерва), исход из watcher (`OnTxConfirmed` -> `Settle`, `OnTxFailed` -> `Release`), опрос `TransactionStatus` для зависших. Фоновое задание `maintain_signing` раз в 2 с.
- Провайдер: `PaymentProvider` обновлён под proto v0 (курсоры, `CancelSigningPackage`, `MaxFee`, `VerificationPayload`). Реальный gRPC-клиент `wallet/adapters/grpc` (код `internal/gen/zcash/v1` генерирует `buf generate`). Выбор в `apiserver/provider.go`: `ZCASH_SVC_ADDR` задан -> gRPC (TLS по умолчанию вне local); иначе `FakePaymentProvider` только при `APP_ENV=local`; иначе API не стартует.
- Курс ZEC→KZT (только для показа ≈ суммы в тенге, учёт в zatoshi): `GET /api/v1/rates/zec-kzt` без сессии (`modules/rates`: клиент CoinGecko `simple/price?ids=zcash&vs_currencies=kzt` с таймаутом 3 с и лимитом тела, кэш 5 мин, single-flight, при сбое последнее удачное значение, иначе фиксированный `ZEC_KZT_FALLBACK_RATE`, по умолчанию `200000` тенге за 1 ZEC; `source` = `live`|`fallback`). Число разбирается через `big.Rat`, без float.
- Заглушек 501 больше нет, кроме `ConnectEvents` (WS собран отдельно). Миграции 00001-00020.
- Ограничения: `eligible` в сводке голосов считается по текущему числу подписантов; события `tx.*` и `proposal.approved` для замены сессии переиспользуют существующие схемы; zcash-svc и signer-wasm готовы (см. ниже).
- Этап 4 в ветке (стеком поверх этапов 2-3): копилки, займы, возмещения, разделение расходов. Лимиты трат решением владельца не делаем. Миграции 00012-00015.
  - Копилки (`pots`): счёт `pot:{id}`. Любой перенос в копилку и из неё это заявка `kind=pot_transfer` с голосованием порога без подписи в сети: при пороге сразу `ledger.Transfer`, статус `confirmed`. Расход из копилки: `spend` с `source_pot_id`, резерв, возврат остатка комиссии и release идут на счёт копилки. Закрыть можно пустую копилку без открытых заявок.
  - Займы (`loans`): заявка `kind=loan` проходит как расход; после подтверждения сетью сумма идёт на `receivable:loan:{id}`, создаётся заём (без процентов). Возврат: owner/admin/заёмщик засчитывают подтверждённое пополнение на адрес заёмщика (`receivable -x, external +x`), пополнение засчитывается не больше своей суммы. Заёмщик должен сначала запросить свой `deposit-address`, иначе пополнение не привязывается к нему.
  - Возмещения: заявка `kind=reimbursement`, получатель только автор, дальше как расход.
  - Разделение расходов и долги (`splits`): учёт вне ledger, равное деление с остатком первым участникам, сальдо и минимальные переводы, расчёт записывает кредитор (owner/admin/member). Блокировка `debts:<fund>` (advisory).
  - Ledger обобщён: `Reserve/Release/Settle` принимают счёт-источник, есть `Transfer`, `SettleToAsset`, `ApplyRepayment`, `OpenAccount`.
  - Голос «за» по `pot_transfer` всё равно требует commitment (CHECK из 00008), хотя подписи нет; клиент должен слать его.
- Локальный стенд: `/dev/funds/{id}/deposit` (опц. `member_id`) и `/dev/tx/{txid}/confirm|fail` только при `APP_ENV=local` с fake-провайдером.
- Этап 5 в ветке (стеком поверх этапа 4), миграции 00016-00020:
  - Гарантии по займам: участник блокирует свой свободный вклад (`fund:available` -> `hold:guarantee:{id}`), не больше остатка долга; снимаются при полном возврате; при списании долга (заявка `kind=loan_writeoff`, голосование порога без подписи) покрывают потерю в порядке создания. Чистый вклад участника (`equity`, `GET /funds/{id}/contributions`): пополнения минус выданные займы плюс покрытие по его займам минус покрытие, оплаченное им; возмещения вклад не уменьшают. У займа есть `due_at`.
  - Календарь: события фонда и личные напоминания, производные записи (срок голосования, срок займа, `ends_at`), задание раз в минуту шлёт `reminder.due` ровно один раз (`FOR UPDATE SKIP LOCKED`); не больше 500 будущих событий на участника.
  - Чат фонда: сообщения неизменяемы, пишут все участники (и restricted), 30 сообщений в минуту, событие `chat.message`.
  - Аналитика: ряды вход/выход/комиссии/остаток по дням, неделям или месяцам, пополнения по участникам, крупнейшие получатели. Пополнения участника считаются по времени подтверждения (`chain_transactions.confirmed_at`), как и приток в ledger.
  - Семейный режим без особой логики, ИИ-помощник не делаем (решение владельца).
- Закрытие временных фондов (`closing`, миграция 00019): владелец или фоновое задание по `ends_at` переводит фонд в `closing`, если копилки закрыты и пусты, нет займов с остатком (заём в полёте считается им) и активных гарантий; открытые заявки отменяет система, заявки в полёте завершаются. В закрывающемся фонде принимаются только выплата, списание долга и возврат займа. Выплата это заявка `kind=closing` с выходами по участникам (одна транзакция, `proposal_outputs`, сессия подписи копирует выходы): доли пропорциональны чистому вкладу, остаток округления получают большие дробные остатки (равные по id участника), при нулевых вкладах пул делится поровну между участниками с адресом выплаты. Подтверждение сети рассчитывает ledger и в той же транзакции переводит фонд в `closed`; закрытый фонд отвергает записи про деньги и состав. Если платить нечего (свободный остаток не больше комиссии по умолчанию, ничего не в полёте), фонд становится `closed` сразу при начале закрытия без заявки (событие `fund.closed` без `payout_proposal_id`); повторный `POST /funds/{id}/close` для закрывающегося фонда проверяет это заново, иначе возвращает текущее состояние. Подтверждённая выплата закрывает фонд, только если остаток не больше комиссии по умолчанию (иначе, например при позднем пополнении, фонд остаётся в `closing` и владелец создаёт следующую выплату); ожидаемые пополнения тоже откладывают закрытие. Закрытие, начатое по расписанию, фоновое задание доводит само, когда делить нечего. Закрывающийся и закрытый фонд не выдаёт новых адресов пополнения (`DepositAddress` даёт 409), а пополнения на уже выданные адреса после `closed` зачисляются и остаются неоплаченной пылью. Комиссия по умолчанию (`DefaultMaxFee`) оценка в предположении небольшого числа входных нот: комиссия ZIP-317 зависит и от числа входов, формулу нужно сверить с zcash-svc. Адрес выплаты участник задаёт сам (`member_payout_addresses`).
- Дальше: этап 6 (в основном фронт и QA) и интеграция с настоящим zcash-svc и signer-wasm.

Абай (web, ветка feat/web-key-storage): каркас Vite+React+Tailwind+TanStack, типы из OpenAPI v0, клиент openapi-fetch с CSRF и Idempotency-Key, WS-клиент с переподключением и картой инвалидации, моки MSW с живыми событиями и гостевым режимом (лендинг с описанием проекта и скриншотами на `/`, живое демо на `/demo`, дашборд после входа), дизайн 1:1 по «Zcash Fund дизайн экранов.html» (Manrope, токены и классы .card/.btn/.pill, суммы «1 245,90 ZEC», инлайн-голосование ✓/✗), экраны: дашборд, вход/регистрация, фонды, создание фонда, экран фонда, заявка с голосованием и подписью до confirmed, история, уведомления, профиль, приглашение. Этап 2 начат: хранилище доли ключа (IndexedDB+WebCrypto, AAD-привязка к фонду, разблокировка на сессию, бэкап, атомарные nonces) и адаптер signer.d.ts v0 с точкой подмены на @qor/signer-wasm. Тесты: 50 unit + 4 e2e. Ревью OpenAPI: web/docs/openapi-review.md. Дальше: карточка «Ключ фонда» в UI, экран DKG, три контекста браузера в Playwright.
