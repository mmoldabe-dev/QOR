# zcash-svc

Кошельки фондов в сети Zcash (testnet). Реализует контракт `api/proto/zcash/v1`: регистрация фонда, адреса, баланс, поток событий, сборка транзакции, склейка подписей FROST и отправка.

Сервис хранит только ключи просмотра фондов. Без долей подписи участников он не может потратить ни одной ноты. Исключение — операционные кошельки для лимитов: их ключ выводится из `ZCASH_OPERATIONAL_SEED`, а баланс держат маленьким (см. [docs/keys-and-signing.md](../docs/keys-and-signing.md)).

## Docker

```
docker build -f zcash-svc/Dockerfile -t qor/zcash-svc .
docker run -v zcash-data:/data -p 50051:50051 -p 9102:9102 --env-file .env qor/zcash-svc
```

Контекст сборки — корень репозитория. Лишнее отсекает `zcash-svc/Dockerfile.dockerignore`, для этого нужен BuildKit (в Docker Desktop он включён). Данные лежат в томе `/data`. Healthcheck образа опрашивает `/healthz`; в compose готовность лучше ждать по `/readyz`.

## Запуск

```
cargo run -p zcash-svc --release
```

Нужен Rust 1.90 или новее. На Windows собирается toolchain `stable-x86_64-pc-windows-gnu` с MinGW из MSYS2 в `PATH`. Системный `protoc` не нужен: `.proto` разбирает `protox` при сборке.

Ключи доказательства и проверки Halo 2 строятся при первом платеже за несколько секунд, дальше живут в памяти процесса.

## Переменные окружения

| Переменная | По умолчанию | Что это |
| --- | --- | --- |
| `ZCASH_SVC_GRPC_ADDR` | `0.0.0.0:50051` | gRPC |
| `ZCASH_SVC_HTTP_ADDR` | `0.0.0.0:9102` | `/metrics`, `/healthz`, `/readyz` |
| `ZCASH_SVC_DATA_DIR` | `data` | `wallet.sqlite` и `svc.sqlite`, нужен постоянный том |
| `ZCASH_LIGHTWALLETD_URL` | `https://testnet.zec.rocks:443` | lightwalletd |
| `ZCASH_NETWORK` | `testnet` | другие сети не поддерживаются |
| `ZCASH_SVC_TLS_CERT`, `ZCASH_SVC_TLS_KEY` | не заданы | PEM для TLS gRPC, задаются вместе |
| `ZCASH_SYNC_INTERVAL_SECONDS` | `10` | пауза между циклами синка |
| `ZCASH_DEPOSIT_CONFIRMATIONS` | `10` | когда пополнение подтверждено (ZIP 315) |
| `ZCASH_OUTGOING_CONFIRMATIONS` | `3` | когда исходящая транзакция подтверждена |
| `ZCASH_OPERATIONAL_SEED` | не задан | сид операционных кошельков, hex от 32 байт. Без него операционные кошельки выключены. Секрет: только в `.env` |
| `RUST_LOG` | `info,schemerz=warn,zcash_client_backend=warn` | фильтр логов, формат JSON |

Единственный секрет — `ZCASH_OPERATIONAL_SEED`, он не логируется. Сгенерировать: `openssl rand -hex 32`. Если сменить сид, адреса операционных кошельков станут другими, а деньги на старых будут доступны только со старым сидом. `svc.sqlite` содержит ключи просмотра фондов: по ним видна вся история, поэтому каталог данных закрывают так же, как БД api.

api подключается через `ZCASH_SVC_ADDR`. Без TLS только при `APP_ENV=local`.

## Наблюдаемость

- `zcash_sync_height`, `zcash_chain_tip_height`: разница больше пары блоков значит, что синк отстаёт.
- `zcash_sync_errors_total`, `zcash_broadcast_total{result}`, `zcash_events_total{kind}`, `zcash_grpc_requests_total{method,code}`.
- `/readyz` отдаёт 503, пока синк не прошёл успешно в последние три интервала.
- gRPC health (`grpc.health.v1.Health`) для `zcash.v1.ZcashService`.

## Как устроено

- `wallet.rs`: один `wallet.sqlite` (zcash_client_sqlite), у каждого фонда свой счёт с UFVK. Ноты под пакет блокируются средствами библиотеки до конца срока транзакции.
- `worker.rs`: отдельный поток синкает кошелёк, пишет события в `svc.sqlite`, следит за отправленными транзакциями и повторяет отправку, пока не истёк срок.
- `service.rs`: методы gRPC. Идемпотентность по `request_id` хранится в `svc.sqlite`. Commitment принимается один раз навсегда.
- Операционный кошелёк фонда — отдельный счёт в том же `wallet.sqlite`. Ключ Orchard выводится по ZIP 32 из сида и номера счёта (хеш `fund_id`) и живёт только во время подписи. Платёж проходит те же шаги, что и платёж FROST: блокировка нот, PCZT, доказательство, сохранение, повтор отправки, события.
- `crates/qor-frost`: ключ фонда по ZIP 2005, форматы байтов v1, подпись и агрегация FROST. Его же использует signer-wasm.

## Проверка в testnet

`examples/e2e.rs` играет роль api и браузеров. Доли берёт из файла спайка `spike-frost/.data/group.json` (в git его нет).

```
cargo run -p zcash-svc --example e2e -- <group.json> register spike 4762416
cargo run -p zcash-svc --example e2e -- <group.json> fresh-fund fund-b
cargo run -p zcash-svc --example e2e -- <group.json> send spike <адрес> 1000000 1,3
cargo run -p zcash-svc --example e2e -- <group.json> negative spike <адрес>
cargo run -p zcash-svc --example e2e -- <group.json> watch [cursor]
cargo run -p zcash-svc --example e2e -- <group.json> op-register <fund_id>
cargo run -p zcash-svc --example e2e -- <group.json> op-balance <fund_id>
cargo run -p zcash-svc --example e2e -- <group.json> op-send <fund_id> <адрес> <zat>
```

19 декабря 2026 года так проверено:

- регистрация фонда спайка дала тот же адрес, что в спайке, баланс 11 498 000 zat;
- платёж 1 000 000 zat второму фонду, подписи участников 1 и 3: комиссия 2000 zat, сборка с доказательством 4,2 с, txid `85f3277311f6152025dcf6863857d2a56b9fbc43258f5f565de8ea605ea879e9`;
- повтор `AggregateAndBroadcast` с тем же `request_id` вернул тот же txid;
- события: `DEPOSIT_DETECTED` второму фонду на первом подтверждении, `TX_CONFIRMED` на третьем, `DEPOSIT_CONFIRMED` на десятом; после переподключения с курсором поток отдал пропущенное;
- отказы: повтор commitments (`COMMITMENT_REUSED` с именами участников), неверная доля (`INVALID_SIGNATURE_SHARE`, виновный назван), предел комиссии (`FEE_LIMIT_EXCEEDED`), подпись отменённого пакета (`PACKAGE_CLOSED`), второй пакет на занятые ноты (`INSUFFICIENT_FUNDS`);
- перезапуск сервиса: данные и курсоры сохранились.

20 декабря 2026 года, операционный кошелёк фонда `signer-1`:

- `RegisterOperationalWallet` выдал адрес, повтор вернул тот же; миграция старой `svc.sqlite` прошла при запуске;
- пополнение 150 000 zat из фонда платежом FROST через signer-wasm, txid `f1841852841e8034c472c20222b4c63b1c80f42296f8aea4ec8abefdffabede5`: `TX_CONFIRMED` фонда и `DEPOSIT_*` с `operational = true`;
- `SendFromOperationalWallet` 50 000 zat фонду спайка: при пределе 1999 отказ `FEE_LIMIT_EXCEEDED`, затем txid `5909ce2aadbb16f2dec74de6394fbdc6861fac52e21102c911842a4901d43dda`, комиссия 2000, повтор с тем же `request_id` вернул тот же txid;
- сдача 98 000 zat сошлась до zatoshi, `TX_CONFIRMED` с `operational = true`, `GetTransactionStatus` — `CONFIRMED`; сида в логах нет.

Не проверено: транзакция с 16 нотами, реорганизация цепочки, истечение отправленной транзакции (`TX_FAILED`).
