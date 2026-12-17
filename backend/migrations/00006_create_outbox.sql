-- +goose Up
-- События пишутся в той же транзакции, что и изменение, и потом рассылаются отдельно.
CREATE TABLE outbox (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id     uuid        NOT NULL DEFAULT gen_random_uuid(),
    fund_id      uuid        NOT NULL REFERENCES funds (id),
    type         text        NOT NULL CHECK (char_length(type) BETWEEN 3 AND 100),
    data         jsonb       NOT NULL,
    -- Если задано, событие получают только эти участники фонда (например, подписанты).
    member_ids   uuid[],
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox;
