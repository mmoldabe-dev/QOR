# QOR web

Фронтенд коллективных фондов на Zcash (testnet). React 19 + TypeScript strict + Vite,
Tailwind CSS 4, компоненты в стиле shadcn/ui, TanStack Router и Query.

## Запуск

```bash
npm install
cp .env.example .env # при необходимости: адрес бэкенда, Origin
npm run dev          # http://localhost:5173, настоящий бэкенд через прокси
```

По умолчанию фронт работает с настоящим API. Vite проксирует `/api/v1` (и WebSocket `/api/v1/ws`) на
`VITE_BACKEND_URL` (по умолчанию `http://127.0.0.1:8080`) и подставляет заголовок
`Origin: VITE_APP_ORIGIN` (по умолчанию `http://localhost:5173`): бэкенд принимает на изменяющих запросах
и WebSocket только свой Origin, поэтому dev-сервер работает на любом порту. То же прокси действует в
`npm run preview`.

Локальный стенд (бэкенд с FakePaymentProvider) слушает `127.0.0.1:18080`:

```bash
VITE_BACKEND_URL=http://127.0.0.1:18080 npm run dev -- --port 5180
```

Моки MSW включаются без бэкенда командой `VITE_ENABLE_MSW=1 npm run dev`. Тестовый аккаунт — `madiyar@example.test`
с паролем `example-password`. Новые тестовые аккаунты живут до перезагрузки вкладки. В production-сборку MSW не попадает.

Продукт называется QOR. Курс тенге берётся с `GET /api/v1/rates/zec-kzt` (живой с CoinGecko либо фиксированный `ZEC_KZT_FALLBACK_RATE` на бэкенде); в моках MSW он 20 000 ₸ за ZEC.

Гостевое демо `/demo` не зависит от режима: дашборд «Поездка в Бурабай» берёт готовый набор данных из
`src/demo/dataset.ts` и не обращается к API; любое действие уводит на вход.

Симуляция пополнения и исхода транзакции на локальном стенде (только `APP_ENV=local`):

```bash
curl -X POST http://127.0.0.1:18080/dev/funds/$FUND_ID/deposit -H 'Content-Type: application/json' \
  -H 'Origin: http://localhost:5173' -d '{"amount_zat": 500000000}'
curl -X POST http://127.0.0.1:18080/dev/tx/$TXID/confirm -H 'Origin: http://localhost:5173'   # или /fail
```

## Движение и анимации

Анимации устроены одной системой: токены и классы в `src/styles/app.css`, хуки в `src/lib/motion/`,
компоненты в `src/components/ui/motion.tsx`. Правила, список примитивов, чек-лист для нового экрана и
политика `prefers-reduced-motion` описаны в [docs/motion.md](docs/motion.md).

## Команды

| Команда | Что делает |
| --- | --- |
| `npm run dev` | dev-сервер Vite |
| `npm run build` | typecheck + production-сборка |
| `npm run test` | unit-тесты Vitest |
| `npm run test:watch` | то же, с наблюдением |
| `npm run test:e2e` | Playwright на моках MSW (нужны браузеры: `npx playwright install chromium`) |
| `E2E_BACKEND=1 npm run test:e2e` | Playwright на настоящем бэкенде, см. «E2E» |
| `npm run lint` | ESLint |
| `npm run typecheck` | только tsc |
| `npm run gen:api` | регенерация типов из `api/openapi/openapi.yaml` |

## E2E

Интерфейс по умолчанию открывается на английском. Добавьте `?lang=ru` или `?lang=en` к адресу, чтобы выбрать язык для текущей вкладки. Для локального стенда также можно задать `VITE_UI_LANGUAGE=ru`.

`e2e/smoke.spec.ts` идёт на моках: Playwright сам поднимает dev-сервер с `VITE_ENABLE_MSW=1` на порту 5174.

`e2e/backend.spec.ts` проходит весь демо-сценарий «2 из 3» на настоящем бэкенде тремя браузерными
контекстами: регистрация, фонд, приглашения, DKG, пополнение (приходит по WebSocket), расход с двумя голосами и подписями, повторный вход и выплата при закрытии. Нужен локальный API с fake-провайдером (`APP_ENV=local`):

```bash
E2E_BACKEND=1 E2E_BACKEND_URL=http://127.0.0.1:18080 npm run test:e2e -- backend
```

Для API с реальным zcash-svc тот же тест проверяет WASM DKG, совпадение кода безопасности, резервные копии,
получение адреса testnet и восстановление доли на новом устройстве. Используйте отдельный тестовый стенд.

```bash
E2E_BACKEND=1 E2E_SIGNER_WASM=1 E2E_BACKEND_URL=http://127.0.0.1:8080 npm run test:e2e -- backend
```

Для проверки готовой сборки вместо Vite укажите её адрес через `E2E_BASE_URL`, например `E2E_BACKEND=1 E2E_SIGNER_WASM=1 E2E_BASE_URL=http://localhost:8080 npm run test:e2e -- backend` после `make up`.

`e2e/social.spec.ts` на том же стенде проверяет расходы и долги (четыре режима, расчёт), календарь (включая
настоящее напоминание, оно срабатывает за минуту), чат (live, rate limit) и аналитику, плюс адаптивность 390×844:

```bash
E2E_BACKEND=1 E2E_BACKEND_URL=http://127.0.0.1:18080 npm run test:e2e -- social
```

Скриншоты экранов складываются в каталог `SHOTS_DIR`, если он задан.

`e2e/motion.spec.ts` проверяет слой движения (проект `motion`, без «уменьшить движение»): финальные состояния
после анимаций, точность докрутки сумм, закрытие окон, анимацию только новых сообщений чата, действие
reduced motion и отсутствие долгих задач. Остальные сценарии идут с `reducedMotion: 'reduce'`, чтобы анимации
не мешали ожиданиям; `E2E_REDUCED_MOTION=0` отключает эту настройку. Подробности: [docs/motion.md](docs/motion.md).

Переменные: `E2E_BACKEND_URL` (адрес бэкенда и dev-эндпоинтов, по умолчанию `127.0.0.1:8080`), `E2E_PORT`
(порт dev-сервера, по умолчанию 5174; занятый порт с уже запущенным сервером переиспользуется),
`E2E_CHROMIUM_PATH` (свой бинарник Chromium, если нужной версии нет в кэше Playwright).
Без `E2E_BACKEND=1` `backend.spec.ts` пропускается; с ним из `smoke.spec.ts` идут только гостевые проверки
(лендинг и демо), тесты на мок-данных пропускаются.

## Структура

```
src/
  api/            клиент openapi-fetch, типы из контракта, запросы (карта ключей в шапке queries.ts),
                  мутации, карта ошибок, моки MSW
  demo/           статический набор данных гостевого демо и обёртка DemoScope
  app/            query-client, роутер, WebSocket-шина (событие → инвалидация запросов)
  components/     ui-примитивы, <Amount> (деньги), бейджи статусов, оболочки экранов
  lib/            деньги (zatoshi/bigint), статусы, даты, WS-клиент, загрузчик signer-wasm
  pages/          экраны (карта — docs/screens.md)
  styles/         токены темы Tailwind 4
docs/
  screens.md          карта экранов и принципы интерфейса
  openapi-review.md   ревью контракта со стороны фронта
```

## Правила зоны

- Суммы в API идут строками zatoshi, при вычислениях используются `bigint`. Интерфейс показывает тенге первым
  и конвертирует ввод в zatoshi. При недоступности курса поля и суммы переходят на ZEC.
- Сгенерированный код (`src/api/types.gen.ts`) руками не правим — только `npm run gen:api`.
- Доля ключа живёт в браузере (IndexedDB + WebCrypto). После перезагрузки её нужно разблокировать паролем.
  По умолчанию используется `@qor/signer-wasm`. Заглушка включается только в dev с MSW или `VITE_SIGNER_MODE=stub`.
- Логи: ключи, пароли, токены не логируются.
