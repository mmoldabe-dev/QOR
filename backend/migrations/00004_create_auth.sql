-- +goose Up
-- Сессии: в БД только хеш токена, сам токен знает только браузер.
CREATE TABLE sessions (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id),
    token_hash bytea       NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- Окно ограничения запросов: ключ это хеш от действия и субъекта (почта или IP).
CREATE TABLE rate_limits (
    key          text        PRIMARY KEY,
    hits         integer     NOT NULL CHECK (hits >= 0),
    window_start timestamptz NOT NULL
);

-- Идемпотентность POST: повтор с тем же ключом и телом возвращает сохранённый ответ.
CREATE TABLE idempotency_keys (
    user_id       uuid        NOT NULL REFERENCES users (id),
    operation     text        NOT NULL,
    key           text        NOT NULL CHECK (char_length(key) BETWEEN 1 AND 128),
    request_hash  bytea       NOT NULL,
    status_code   integer     NOT NULL,
    response_body bytea       NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, operation, key)
);

-- +goose Down
DROP TABLE idempotency_keys;
DROP TABLE rate_limits;
DROP TABLE sessions;
