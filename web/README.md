# QOR web

Фронтенд коллективных фондов на Zcash (testnet). React 19 + TypeScript strict + Vite,
Tailwind CSS 4, компоненты в стиле shadcn/ui, TanStack Router и Query.

## Запуск

```bash
npm install
npm run dev          # http://localhost:5173, работа на моках MSW (без бэкенда)
```

Моки включены в dev по умолчанию (`VITE_ENABLE_MSW=1`). Для работы с настоящим API:

```bash
cp .env.example .env # VITE_ENABLE_MSW=0
npm run dev          # /api/v1 проксируется на VITE_BACKEND_URL (по умолчанию 127.0.0.1:8080)
```

В моках вход принимает любой email и пароль: фронт можно смотреть без бэкенда.
Мок-сервер рассылает живые WebSocket-события: голоса, одобрения, статусы транзакций.

## Команды

| Команда | Что делает |
| --- | --- |
| `npm run dev` | dev-сервер Vite |
| `npm run build` | typecheck + production-сборка |
| `npm run test` | unit-тесты Vitest |
| `npm run test:watch` | то же, с наблюдением |
| `npm run test:e2e` | Playwright (нужны браузеры: `npx playwright install chromium`) |
| `npm run lint` | ESLint |
| `npm run typecheck` | только tsc |
| `npm run gen:api` | регенерация типов из `api/openapi/openapi.yaml` |

## Структура

```
src/
  api/            клиент openapi-fetch, типы из контракта, мутации, моки MSW
  app/            query-client, роутер, WebSocket-шина (событие → инвалидация запросов)
  components/     ui-примитивы, <Amount> (деньги), бейджи статусов, оболочки экранов
  lib/            деньги (zatoshi/bigint), статусы, даты, WS-клиент, заглушка signer-wasm
  pages/          экраны (карта — docs/screens.md)
  styles/         токены темы Tailwind 4
docs/
  screens.md          карта экранов и принципы интерфейса
  openapi-review.md   ревью контракта со стороны фронта
```

## Правила зоны

- Суммы: строка zatoshi из контракта или `bigint`. `number` для денег запрещён.
  Ввод пользователя парсит `parseZecToZat`, форматирование — `formatZec`/`<Amount>`.
- Сгенерированный код (`src/api/types.gen.ts`) руками не правим — только `npm run gen:api`.
- Доля ключа живёт в браузере (IndexedDB + WebCrypto, этап 2). Заглушка криптографии —
  `src/lib/signer-stub.ts`, у неё тот же интерфейс, что будет у signer-wasm.
- Логи: ключи, пароли, токены не логируются.
