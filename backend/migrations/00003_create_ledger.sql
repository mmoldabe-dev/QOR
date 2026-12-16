-- +goose Up
-- Счета фонда: fund:available, pot:{id}, hold:outgoing, external, fees и т.д.
CREATE TABLE ledger_accounts (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id        uuid        NOT NULL REFERENCES funds (id),
    code           text        NOT NULL CHECK (char_length(code) BETWEEN 1 AND 100),
    -- Только external и fees могут уходить в минус, остальные нет.
    allow_negative boolean     NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (fund_id, code),
    UNIQUE (id, fund_id)
);

CREATE TABLE ledger_transactions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id         uuid        NOT NULL REFERENCES funds (id),
    -- Ключ уникален внутри фонда: повтор события не создаёт вторую транзакцию.
    idempotency_key text        NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 200),
    kind            text        NOT NULL CHECK (char_length(kind) BETWEEN 1 AND 50),
    -- Транзакция БД, в которой создана запись: дописывать проводки позже нельзя.
    xact_id         xid8        NOT NULL DEFAULT pg_current_xact_id(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (fund_id, idempotency_key),
    UNIQUE (id, fund_id)
);

CREATE TABLE ledger_entries (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id uuid   NOT NULL,
    account_id     uuid   NOT NULL,
    fund_id        uuid   NOT NULL,
    amount_zat     bigint NOT NULL CHECK (amount_zat <> 0),
    -- Составные ключи запрещают проводку на счёт другого фонда.
    FOREIGN KEY (transaction_id, fund_id) REFERENCES ledger_transactions (id, fund_id),
    FOREIGN KEY (account_id, fund_id) REFERENCES ledger_accounts (id, fund_id)
);

CREATE INDEX ledger_entries_transaction_idx ON ledger_entries (transaction_id);
CREATE INDEX ledger_entries_account_idx ON ledger_entries (account_id);

-- Проводки только добавляются.
-- +goose StatementBegin
CREATE FUNCTION ledger_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger: % is append-only', TG_TABLE_NAME USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ledger_entries_append_only BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION ledger_forbid_change();
CREATE TRIGGER ledger_transactions_append_only BEFORE UPDATE OR DELETE ON ledger_transactions
    FOR EACH ROW EXECUTE FUNCTION ledger_forbid_change();
CREATE TRIGGER ledger_accounts_immutable BEFORE UPDATE OR DELETE ON ledger_accounts
    FOR EACH ROW EXECUTE FUNCTION ledger_forbid_change();
CREATE TRIGGER ledger_entries_no_truncate BEFORE TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_forbid_change();
CREATE TRIGGER ledger_transactions_no_truncate BEFORE TRUNCATE ON ledger_transactions
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_forbid_change();

-- Проводки добавляются только в той же транзакции БД, где создана ledger-транзакция.
-- Иначе в закрытую транзакцию можно дописать сбалансированную пару проводок.
-- +goose StatementBegin
CREATE FUNCTION ledger_check_entry_transaction() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM ledger_transactions
        WHERE id = NEW.transaction_id AND xact_id = pg_current_xact_id()
    ) THEN
        RAISE EXCEPTION 'ledger: entries can only be added in the transaction that created %', NEW.transaction_id
            USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ledger_entries_same_xact BEFORE INSERT ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION ledger_check_entry_transaction();

-- Сумма проводок транзакции равна нулю и проводки есть. Проверка откладывается до COMMIT,
-- чтобы проводки можно было вставлять в любом порядке.
-- +goose StatementBegin
CREATE FUNCTION ledger_check_transaction_balanced() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    tx_id uuid;
    entry_count bigint;
    total numeric;
BEGIN
    IF TG_TABLE_NAME = 'ledger_transactions' THEN
        tx_id := NEW.id;
    ELSE
        tx_id := NEW.transaction_id;
    END IF;

    SELECT count(*), COALESCE(sum(amount_zat), 0) INTO entry_count, total
    FROM ledger_entries WHERE transaction_id = tx_id;

    IF entry_count = 0 OR total <> 0 THEN
        RAISE EXCEPTION 'ledger: transaction % is not balanced', tx_id USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER ledger_entries_balanced AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_check_transaction_balanced();
CREATE CONSTRAINT TRIGGER ledger_transactions_balanced AFTER INSERT ON ledger_transactions
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_check_transaction_balanced();

-- Счёт без allow_negative не уходит в минус. Блокировка на счёт сериализует параллельные
-- коммиты: вторая транзакция ждёт первую и видит её проводки. Без неё две транзакции могли бы
-- обе пройти проверку и увести счёт в минус. Блокировка строки фонда в app остаётся основной.
-- +goose StatementBegin
CREATE FUNCTION ledger_check_account_balance() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    negative_allowed boolean;
    balance numeric;
BEGIN
    SELECT allow_negative INTO negative_allowed FROM ledger_accounts WHERE id = NEW.account_id;
    IF NOT negative_allowed THEN
        PERFORM pg_advisory_xact_lock(hashtextextended(NEW.account_id::text, 0));
        SELECT COALESCE(sum(amount_zat), 0) INTO balance FROM ledger_entries WHERE account_id = NEW.account_id;
        IF balance < 0 THEN
            RAISE EXCEPTION 'ledger: account % balance would be negative', NEW.account_id USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER ledger_entries_non_negative AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_check_account_balance();

-- +goose Down
DROP TABLE ledger_entries;
DROP TABLE ledger_transactions;
DROP TABLE ledger_accounts;
DROP FUNCTION ledger_check_account_balance();
DROP FUNCTION ledger_check_entry_transaction();
DROP FUNCTION ledger_check_transaction_balanced();
DROP FUNCTION ledger_forbid_change();
