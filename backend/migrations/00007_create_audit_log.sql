-- +goose Up
-- Журнал действий с цепочкой хешей. chain_key делит журнал на независимые цепочки
-- (fund:<id>, user:<id>), чтобы записи разных фондов не ждали друг друга.
CREATE TABLE audit_log (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chain_key     text        NOT NULL,
    seq           bigint      NOT NULL CHECK (seq >= 1),
    fund_id       uuid        REFERENCES funds (id),
    actor_user_id uuid        REFERENCES users (id),
    action        text        NOT NULL CHECK (char_length(action) BETWEEN 3 AND 100),
    -- Точный текст JSON, по которому посчитан хеш: jsonb пересортировал бы ключи.
    payload       text        NOT NULL,
    created_at    timestamptz NOT NULL,
    prev_hash     bytea       NOT NULL,
    hash          bytea       NOT NULL,
    UNIQUE (chain_key, seq)
);
CREATE INDEX audit_log_fund_idx ON audit_log (fund_id, id);

-- +goose StatementBegin
CREATE FUNCTION audit_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only' USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_append_only BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_forbid_change();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_forbid_change();

-- +goose Down
DROP TABLE audit_log;
DROP FUNCTION audit_forbid_change();
