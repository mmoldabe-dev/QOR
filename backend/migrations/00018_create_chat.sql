-- +goose Up
-- Сообщение чата неизменяемо: правка и удаление запрещены триггером.
CREATE TABLE chat_messages (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id          uuid        NOT NULL REFERENCES funds (id),
    author_member_id uuid        NOT NULL REFERENCES fund_members (id),
    body             text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX chat_messages_fund_created_idx ON chat_messages (fund_id, created_at DESC, id DESC);
-- Лимит частоты считает сообщения автора за последнюю минуту.
CREATE INDEX chat_messages_author_created_idx ON chat_messages (author_member_id, created_at DESC);

-- Аналитика фонда читает проводки по времени транзакции.
CREATE INDEX ledger_transactions_fund_created_idx ON ledger_transactions (fund_id, created_at);

-- +goose StatementBegin
CREATE FUNCTION chat_messages_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'chat_messages is append-only' USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER chat_messages_append_only BEFORE UPDATE OR DELETE ON chat_messages
    FOR EACH ROW EXECUTE FUNCTION chat_messages_forbid_change();
CREATE TRIGGER chat_messages_no_truncate BEFORE TRUNCATE ON chat_messages
    FOR EACH STATEMENT EXECUTE FUNCTION chat_messages_forbid_change();

-- +goose Down
DROP INDEX ledger_transactions_fund_created_idx;
DROP TABLE chat_messages;
DROP FUNCTION chat_messages_forbid_change();
