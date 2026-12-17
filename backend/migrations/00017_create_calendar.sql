-- +goose Up
-- События календаря: общие для фонда и личные напоминания. Удаление мягкое: событие
-- исчезает из выдачи и больше не напоминает, строка остаётся.
CREATE TABLE calendar_events (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id              uuid        NOT NULL REFERENCES funds (id),
    title                text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    starts_at            timestamptz NOT NULL,
    remind_at            timestamptz,
    visibility           text        NOT NULL CHECK (visibility IN ('personal', 'fund')),
    created_by_member_id uuid        NOT NULL REFERENCES fund_members (id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    -- Время, когда напоминание ушло в outbox: по нему событие напоминает один раз.
    reminded_at          timestamptz,
    deleted_at           timestamptz,
    CHECK (remind_at IS NULL OR remind_at <= starts_at),
    CHECK (reminded_at IS NULL OR remind_at IS NOT NULL)
);

CREATE INDEX calendar_events_fund_starts_idx ON calendar_events (fund_id, starts_at) WHERE deleted_at IS NULL;
CREATE INDEX calendar_events_author_idx ON calendar_events (created_by_member_id) WHERE deleted_at IS NULL;
CREATE INDEX calendar_events_due_idx ON calendar_events (remind_at)
    WHERE remind_at IS NOT NULL AND reminded_at IS NULL AND deleted_at IS NULL;

-- +goose Down
DROP TABLE calendar_events;
