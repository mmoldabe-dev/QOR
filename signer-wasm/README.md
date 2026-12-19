# signer-wasm

`@qor/signer-wasm` — подписант участника фонда в браузере. Создаёт ключ фонда вместе с другими участниками (DKG) и ставит частичную подпись FROST под платежом. Доля ключа не покидает устройство.

Интерфейс описан в [signer.d.ts](signer.d.ts), реализация в `index.js` поверх wasm из `pkg/`. Форматы, общие с zcash-svc, лежат в крейте [qor-frost](../crates/qor-frost) и описаны в [api/proto/README.md](../api/proto/README.md).

## Подключение

```ts
import { loadSigner } from "@qor/signer-wasm";

const signer = await loadSigner();
const r1 = await signer.keygenRound1({ keygenSessionId, fundId, threshold, myMemberId, participants });
```

Модуль собран как ES-модуль (`wasm-bindgen --target web`). Vite находит `.wasm` по `import.meta.url` сам. Где этого нет (Node, тесты), передайте байты или URL: `loadSigner(bytes)`.

Порядок вызовов и обращение с секретами описаны в комментариях `signer.d.ts`. Главное:

- `state`, `keyShare` и `nonces` — секреты: только в зашифрованном виде в IndexedDB, обнулять после использования.
- Nonces одноразовые. Перед `sign` их нужно прочитать и удалить из IndexedDB в одной транзакции, и при сбое повторять отправку доли, а не `sign`.
- `safetyCode` (25 цифр) участники сверяют голосом до пополнения фонда. Несовпадение значит, что сервер подменил пакеты.

## Сборка

Нужны:

- Rust stable и `rustup target add wasm32-unknown-unknown`;
- clang и llvm-ar: роль подписанта в `pczt` тянет secp256k1 на C. На Windows подходит MSYS2: `pacman -S mingw-w64-x86_64-clang mingw-w64-x86_64-llvm`;
- `wasm-bindgen-cli` той же версии, что в `Cargo.lock`: `cargo install wasm-bindgen-cli --version <версия> --locked`;
- по желанию `wasm-opt` из binaryen для сжатия.

```sh
npm run build   # cargo build --release под wasm32 и wasm-bindgen в pkg/
npm test        # проверка собранного пакета в Node
cargo test -p qor-signer-wasm   # логика на Rust, из корня репозитория
```

Без `wasm-opt` файл весит около 2,5 МБ, после gzip около 1 МБ.

Собранный `pkg/` лежит в git, чтобы web мог подключить пакет (`"@qor/signer-wasm": "file:../signer-wasm"`) без Rust и clang. После изменений в `src/` пересоберите его и закоммитьте вместе с кодом.

## Создание ключа

Три шага DKG FROST (RedPallas). В тех же пакетах участники согласуют общий `sk`, из которого выводится ключ просмотра фонда (ZIP 2005, см. `qor_frost::dkg`).

| Данные | Формат v1 |
| --- | --- |
| `publicPackage` | `[1] ‖ commit(c_i):32 ‖ round1::Package` |
| `transportPublicKey` | X25519, 32 байта |
| `encryptedPackage` | `[1] ‖ nonce:24 ‖ XChaCha20-Poly1305(c_i:32 ‖ round2::Package)` |
| `groupPublicPackage` | как `group_public_package` в proto |
| `keyShare` | `[1] ‖ id:u8 ‖ len:u16 ‖ fund_id ‖ len:u16 ‖ KeyPackage ‖ group_public_package` |

- `c_i` — случайный вклад участника в `sk`, `commit(c_i) = BLAKE2b-256("QOR_SkCommit_v1", session_id ‖ id ‖ c_i)`. Вклад раскрывается только получателю во втором раунде и сверяется с commitment из первого.
- Транскрипт — BLAKE2b-512 от сессии, фонда, порога и пакетов первого раунда всех участников. Код безопасности получается из транскрипта.
- Ключ шифрования второго раунда — BLAKE2b от X25519 двух участников, их ключей, транскрипта и идентификаторов. Если сервер подменил первый раунд у кого-то одного, пакеты не расшифруются.
- Пакет, который не расшифровался или не прошёл проверку FROST, даёт `invalid_keygen_package` с `memberId` отправителя.

`state` между шагами — внутренний формат, его читает только сам signer.

## Проверка перед подписью

`sign` разбирает транзакцию из `verificationPayload` и сверяет её с `approved`, а не с пакетом подписи. Каждая сумма и каждый получатель проверяются по криптографии самой транзакции: commitment ноты и commitment суммы.

Подпись ставится, только если выполнено всё:

- нет прозрачных входов, Sapling и Orchard, только пул Ironwood;
- каждый выход из `approved` есть в транзакции с тем же адресом и суммой;
- остальные ненулевые выходы — сдача на адрес самого фонда;
- шифротекст каждого ненулевого выхода сходится с нотой. Сдачу фонд расшифровывает своим ключом, внешний выход восстанавливает ключом исходящих;
- траты под подпись группы — ноты фонда (проверены nullifier и `rk`), и это ровно те действия, что в пакете;
- комиссия, то есть всё, что ушло сверх выходов, не больше `maxFeeZat`;
- sighash и `alpha` signer считает сам из транзакции.

Иначе `transaction_mismatch`; это повод для тревоги, а не для повтора. Чужой фонд или чужие commitments в пакете дают `package_mismatch`.

Мемо не сверяется.

## Проверено

- `cargo test -p qor-signer-wasm`, 12 тестов: DKG 2-из-3 и 3-из-5 с подписью полученными долями; подмена пакета первого раунда меняет код безопасности и ломает финал с указанием виновного; подмена собственного пакета; испорченный или чужой пакет второго раунда; проверка входа.
- `npm test`, 4 теста собранного wasm: типы на границе JS, одинаковые ключ и код, `SignerError` с кодом и `memberId`.
- Testnet, 20.12.2026, через `cargo run --example signer` в zcash-svc:
  - DKG 2-из-3 и регистрация фонда `signer-1`;
  - платёж 0,005 TAZ из фонда спайка подписан через `sign` на настоящем PCZT, txid `9e662b878856e973f3bffa8f8b0494443e05a3a768961206e8df5c3c642774a8`;
  - из `signer-1` ушло 0,001 TAZ обратно спайку, подписали участники 2 и 3 долями из DKG signer'а: txid `26bee245c11539dd8f803a829d8b8f837cbacd5aa88e7697d4ead2c994e3d81e`;
  - в обоих платежах отклонены: другая сумма, другой получатель, комиссия выше одобренной, испорченный шифротекст выхода.
