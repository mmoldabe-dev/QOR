# Контракт api <-> zcash-svc (v0)

Сервис описан в `zcash/v1/zcash.proto`, причины ошибок в `zcash/v1/errors.proto`. Это черновик: форматы байтов подтверждаются спайком FROST.

## Команды

Из каталога `api/proto`:

```
buf lint
buf breaking --against '../../.git#branch=main,subdir=api/proto'
buf generate
```

`buf generate` пишет Go-код в `backend/internal/gen/zcash/v1`. Нужны `protoc-gen-go` и `protoc-gen-go-grpc`.

## Порядок вызовов

1. Все участники прислали одинаковый `group_public_package`: api вызывает `RegisterFundWallet`, сохраняет `ufvk` и `birthday_height`.
2. api держит один поток `WatchTransactions` и сохраняет `cursor` вместе с обработкой события.
3. Набран порог, деньги зарезервированы: `BuildSigningPackage`.
4. Подписи собраны: `AggregateAndBroadcast`.
5. Подписи не собраны к дедлайну: `CancelSigningPackage`, затем новый `BuildSigningPackage` с новым `request_id` и свежими commitments. Пока отмена не прошла успешно, новый пакет собирать нельзя.

Резерв возвращается только после успешного `CancelSigningPackage` или состояния `FAILED`. Таймаут и `UNAVAILABLE` у `AggregateAndBroadcast` не значат, что деньги не ушли: запрос повторяют с тем же `request_id`.

## Операционный кошелёк

Нужен для трат в пределах лимита без голосования. Ключ у zcash-svc, поэтому баланс держат маленьким. Пороговая защита основного фонда при этом не меняется.

1. Фонд заведён. api вызывает `RegisterOperationalWallet`, сохраняет адрес и `birthday_height`. Повторный вызов возвращает тот же адрес. При восстановлении передают сохранённую высоту.
2. Пополнение — обычный платёж фонда на этот адрес: голосование, `BuildSigningPackage`, `AggregateAndBroadcast`. Придут `TX_CONFIRMED` фонда и `DEPOSIT_DETECTED`/`DEPOSIT_CONFIRMED` с `operational = true`.
3. Трата в пределах лимита: api проверяет лимит за период, резервирует сумму и вызывает `SendFromOperationalWallet`. Ответ — txid и комиссия. Повтор с тем же `request_id` возвращает ту же транзакцию.
4. Итог приходит событием `TX_CONFIRMED` или `TX_FAILED` с `operational = true`, статус — через `GetTransactionStatus`.
5. Баланс: `GetBalance` с `operational = true`.

Если у сервиса не задан `ZCASH_OPERATIONAL_SEED`, методы отвечают `OPERATIONAL_WALLET_DISABLED`. Если кошелёк не заведён — `OPERATIONAL_WALLET_NOT_FOUND`.

## Байты

Для api все эти поля непрозрачны: base64 из OpenAPI декодируется и передаётся дальше без изменений. Первый байт каждого формата, кроме `identifier`, это версия, сейчас `1`.

| Поле | Кто создаёт | Содержимое |
| --- | --- | --- |
| `identifier` (OpenAPI) | api | `frost_identifier` одним байтом, от 1 до 255 |
| `group_public_package` | signer-wasm | публичный пакет FROST и части ключа просмотра `ak`, `nk`, `rivk` |
| `commitment` | signer-wasm | 16 независимых commitments |
| `package` | zcash-svc | для каждой траты: commitments подписантов и рандомизатор |
| `verification_payload` | zcash-svc | транзакция в формате PCZT, по ней браузер проверяет получателя, сумму и комиссию |
| `signature_share` | signer-wasm | по одной доле подписи на каждую трату |

Почему commitments 16: каждая потраченная нота требует своей подписи и своих nonces, а при голосовании число нот ещё неизвестно. Отсюда предел: не больше 16 нот в одной транзакции, иначе `TOO_MANY_NOTES`.

Раскладка v1 (код в `crates/qor-frost/src/wire.rs`). Числа big-endian, ключи и скаляры Pallas по 32 байта.

| Формат | Байты |
| --- | --- |
| `group_public_package` | `01 ‖ ak ‖ nk ‖ rivk ‖ PublicKeyPackage` (сериализация frost-core) |
| `commitment` | `01 ‖ 16 × (hiding ‖ binding)`, 1025 байт |
| `package` | `01 ‖ ak ‖ n:u8 ‖ action:u16 × n ‖ m:u8 ‖ (id:u8 ‖ commitment × n) × m` |
| `verification_payload` | `01 ‖ PCZT` с доказательствами, обычно около 12 КБ |
| `signature_share` | `01 ‖ n:u8 ‖ доля × n` |

`action` это номер действия в бандле Ironwood, который подписывает группа. Для k-й траты из списка участник берёт свой k-й commitment. Сообщение (sighash) и рандомизатор `alpha` участник читает из самой транзакции в `verification_payload`, а не из `package`: так координатор не подсунет чужую трату.

`group_public_package` содержит ключ просмотра, поэтому его нельзя логировать.

## События

`DEPOSIT_DETECTED` приходит, когда пополнение попало в блок. `DEPOSIT_CONFIRMED` через 10 подтверждений: по ZIP 315 с этого момента чужие ноты можно тратить. `TX_CONFIRMED` через 3 подтверждения, столько нужно своей сдаче. `TX_FAILED` с `EXPIRED`, если транзакция не попала в блок до `expiry_height`. Пороги задаются в zcash-svc переменными `ZCASH_DEPOSIT_CONFIRMATIONS` и `ZCASH_OUTGOING_CONFIRMATIONS`.

После регистрации фонда с `birthday_height` поток отдаёт и старые пополнения с этой высоты. Повтор события отсекается по ключу `(kind, fund_id, txid, output_index)`.

`operational = true` означает событие операционного кошелька фонда, `false` — основного.

## Комиссия

По ZIP 317 (Revision 2, ZIP 2009) это 1000 zatoshi за действие, минимум два действия. В testnet правило действует с блока 4 465 026, до него было 5000. Обычный платёж с одной-двумя нотами стоит 2000, с 16 нотами 16 000. Число не зашивать в код: брать `fee_zat` из ответа. `max_fee_zat` это предел, под который api резервирует деньги. Если его не хватает, вернётся `FEE_LIMIT_EXCEEDED`.

## Ошибки

К статусу прикладывается `ErrorDetail`. Код gRPC для каждой причины указан в `errors.proto`. Повторять с тем же `request_id` имеет смысл только `UNAVAILABLE` и `DEADLINE_EXCEEDED`.

| `reason` | Ошибка порта `PaymentProvider` |
| --- | --- |
| `INVALID_ADDRESS` | `ErrInvalidAddress` |
| `INVALID_SIGNATURE_SHARE` | `ErrInvalidShare` |
| `INVALID_INPUT`, `INVALID_COMMITMENT` | `ErrInvalidInput` |
| `*_NOT_FOUND` | `ErrNotFound` |
| `REQUEST_CONFLICT` | `ErrConflict` |
| `INSUFFICIENT_FUNDS` | `ErrInsufficientFunds` |
| остальные | в порту пока нет |

## Что нужно изменить в порту `PaymentProvider`

- `RegisterFundWalletRequest`: добавить порог и подписантов (`member_id`, `frost_identifier`), в ответ `ufvk` и `birthday_height`.
- `BuildSigningPackageRequest`: добавить `MaxFee`.
- `SigningPackage`: вместо `Randomizer` нужны `VerificationPayload` и `ExpiryHeight`. Рандомизаторы лежат внутри `package`.
- Новый метод `CancelSigningPackage`.
- `WatchTransactions`: принимать `cursor`. В событие добавить `Cursor`, `OutputIndex`, `Fee` и причину отказа.
- `TransactionEvent.Amount` исходящей транзакции в `FakePaymentProvider` включает комиссию, здесь она отдельно в `fee_zat`.
- `Balance`: добавить сдачу в пути (`pending_change_zat`), иначе сверка покажет ложное расхождение, пока платёж не подтверждён.
- `chain_transactions` из ТЗ уникальна по `(fund_id, txid)`, но в одной транзакции может быть несколько пополнений фонда: нужен ещё `output_index`.
