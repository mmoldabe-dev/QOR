-- +goose Up
-- Кошелёк фонда в провайдере. group_package_hash нужен, чтобы повторную регистрацию с тем же
-- пакетом принять, а с другим отвергнуть. ufvk это ключ просмотра: наружу не отдаётся и не логируется.
CREATE TABLE fund_wallets (
    fund_id            uuid        PRIMARY KEY REFERENCES funds (id),
    address            text        NOT NULL CHECK (char_length(address) BETWEEN 1 AND 512),
    ufvk               text        NOT NULL CHECK (char_length(ufvk) >= 1),
    birthday_height    bigint      NOT NULL CHECK (birthday_height >= 0),
    group_package_hash bytea       NOT NULL CHECK (octet_length(group_package_hash) = 32),
    created_at         timestamptz NOT NULL DEFAULT now()
);

-- Адрес пополнения участника. Один адрес на участника и фонд, адрес принадлежит одному участнику.
CREATE TABLE member_addresses (
    fund_id    uuid        NOT NULL REFERENCES fund_wallets (fund_id),
    member_id  uuid        NOT NULL REFERENCES fund_members (id),
    address    text        NOT NULL CHECK (char_length(address) BETWEEN 1 AND 512),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (fund_id, member_id),
    UNIQUE (address)
);

-- Одна строка на выход транзакции: в одной транзакции может быть несколько пополнений фонда.
-- Блокчейн источник правды о сумме, строка помнит то, что сообщил провайдер.
CREATE TABLE chain_transactions (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    fund_id       uuid        NOT NULL REFERENCES funds (id),
    txid          text        NOT NULL CHECK (char_length(txid) BETWEEN 1 AND 128),
    output_index  integer     NOT NULL DEFAULT 0 CHECK (output_index >= 0),
    direction     text        NOT NULL CHECK (direction IN ('incoming', 'outgoing')),
    -- У исходящей транзакции сумма без комиссии.
    amount_zat    bigint      NOT NULL CHECK (amount_zat > 0),
    fee_zat       bigint      NOT NULL DEFAULT 0 CHECK (fee_zat >= 0),
    address       text,
    member_id     uuid        REFERENCES fund_members (id),
    status        text        NOT NULL CHECK (status IN ('pending', 'confirmed', 'failed')),
    confirmations integer     NOT NULL DEFAULT 0 CHECK (confirmations >= 0),
    detected_at   timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((direction = 'incoming') = (address IS NOT NULL)),
    CHECK (direction = 'outgoing' OR (status <> 'failed' AND fee_zat = 0)),
    UNIQUE (fund_id, txid, output_index)
);

CREATE INDEX chain_transactions_fund_detected_idx ON chain_transactions (fund_id, detected_at DESC, txid DESC);
CREATE INDEX chain_transactions_pending_incoming_idx ON chain_transactions (fund_id)
    WHERE direction = 'incoming' AND status = 'pending';

-- Позиция чтения потока событий провайдера. Пишется в той же транзакции, что и последствия события.
CREATE TABLE watcher_cursors (
    name       text        PRIMARY KEY CHECK (char_length(name) BETWEEN 1 AND 100),
    cursor     text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- События провайдера, которые нельзя применить (бизнес-ошибка или некорректные данные). Повтор
-- не поможет, а блокировал бы поток всех фондов, поэтому событие откладывается для разбора,
-- а позиция потока идёт дальше. Деньги такое событие не двигает. payload без секретов.
CREATE TABLE parked_events (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    cursor     text        NOT NULL UNIQUE,
    fund_id    text        NOT NULL,
    txid       text        NOT NULL,
    kind       text        NOT NULL,
    error_code text        NOT NULL,
    payload    jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE parked_events;
DROP TABLE watcher_cursors;
DROP TABLE chain_transactions;
DROP TABLE member_addresses;
DROP TABLE fund_wallets;
