# spike-frost

Спайк FROST 2-из-3 на Zcash testnet (пул Ironwood). Результаты и решения: `docs/spike-frost.md`.

Только testnet: все доли ключа лежат в `.data/group.json` открытым текстом.

```
cargo test                       # криптография без сети
cargo run -- dkg 3 2             # DKG, адрес группы
cargo run -- init                # кошелёк с ключом просмотра
cargo run -- sync                # синк и баланс
cargo run -- send <адрес> <zat> 1,3   # отправка, подписывают участники 1 и 3
```

Lightwalletd: переменная `LWD_URL`, по умолчанию `https://testnet.zec.rocks:443`.

Сборка на Windows без Visual Studio: toolchain `stable-x86_64-pc-windows-gnu` и `gcc` из MSYS2 (`C:\msys64\mingw64\bin`) в `PATH`.

Схема ключей ZIP 2005 повторяет zkool2 (https://github.com/hhanh00/zkool2, MIT), векторы взяты оттуда же.
