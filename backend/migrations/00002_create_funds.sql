-- +goose Up
CREATE TABLE funds (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    type       text        NOT NULL DEFAULT 'permanent' CHECK (type IN ('permanent', 'temporary', 'family')),
    status     text        NOT NULL DEFAULT 'keygen' CHECK (status IN ('keygen', 'active', 'closing', 'closed')),
    threshold  integer     NOT NULL CHECK (threshold >= 2),
    starts_at  timestamptz,
    ends_at    timestamptz,
    created_by uuid        NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at IS NULL OR starts_at IS NULL OR ends_at > starts_at)
);

CREATE INDEX funds_created_by_idx ON funds (created_by);

-- Участник фонда. is_signer в API это frost_identifier IS NOT NULL.
CREATE TABLE fund_members (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id         uuid        NOT NULL REFERENCES funds (id),
    user_id         uuid        NOT NULL REFERENCES users (id),
    role            text        NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'restricted')),
    frost_identifier integer    CHECK (frost_identifier > 0),
    joined_at       timestamptz NOT NULL DEFAULT now(),
    left_at         timestamptz,
    CHECK (left_at IS NULL OR left_at >= joined_at)
);

-- Один действующий участник на пару фонд и пользователь, после выхода можно вступить снова.
CREATE UNIQUE INDEX fund_members_active_user_key ON fund_members (fund_id, user_id) WHERE left_at IS NULL;
-- В фонде ровно один действующий владелец.
CREATE UNIQUE INDEX fund_members_active_owner_key ON fund_members (fund_id) WHERE role = 'owner' AND left_at IS NULL;
-- FROST-идентификатор уникален в фонде: он зашит в ключ и не переиспользуется.
CREATE UNIQUE INDEX fund_members_frost_identifier_key ON fund_members (fund_id, frost_identifier) WHERE frost_identifier IS NOT NULL;
CREATE INDEX fund_members_user_idx ON fund_members (user_id) WHERE left_at IS NULL;

-- +goose Down
DROP TABLE fund_members;
DROP TABLE funds;
