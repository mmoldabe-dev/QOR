-- +goose Up
CREATE TABLE invites (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id    uuid        NOT NULL REFERENCES funds (id),
    role       text        NOT NULL CHECK (role IN ('member', 'restricted')),
    token_hash bytea       NOT NULL UNIQUE,
    created_by uuid        NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_by    uuid        REFERENCES users (id),
    used_at    timestamptz,
    CHECK (expires_at > created_at),
    CHECK ((used_by IS NULL) = (used_at IS NULL))
);
CREATE INDEX invites_fund_idx ON invites (fund_id);

-- +goose Down
DROP TABLE invites;
