-- +goose Up
-- Церемония распределённой генерации ключа (DKG). Состав и идентификаторы фиксируются при запуске.
CREATE TABLE keygen_sessions (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id              uuid        NOT NULL REFERENCES funds (id),
    status               text        NOT NULL DEFAULT 'round1' CHECK (status IN (
        'round1', 'round2', 'finalizing', 'registering_wallet', 'completed', 'failed', 'expired')),
    threshold            integer     NOT NULL CHECK (threshold >= 2),
    created_by           uuid        NOT NULL REFERENCES fund_members (id),
    expires_at           timestamptz NOT NULL,
    -- Согласованный всеми публичный пакет группы: содержит ключ просмотра, наружу не отдаётся и не логируется.
    group_public_package bytea,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK (group_public_package IS NULL OR status IN ('registering_wallet', 'completed', 'failed'))
);

-- Не больше одной действующей церемонии на фонд, и ключ у фонда может быть создан только один раз.
CREATE UNIQUE INDEX keygen_sessions_live_key ON keygen_sessions (fund_id)
    WHERE status IN ('round1', 'round2', 'finalizing', 'registering_wallet');
CREATE UNIQUE INDEX keygen_sessions_completed_key ON keygen_sessions (fund_id) WHERE status = 'completed';
-- Для фоновой проверки сроков и повтора регистрации кошелька.
CREATE INDEX keygen_sessions_due_idx ON keygen_sessions (expires_at) WHERE status IN ('round1', 'round2', 'finalizing');
CREATE INDEX keygen_sessions_registering_idx ON keygen_sessions (created_at) WHERE status = 'registering_wallet';

CREATE TABLE keygen_participants (
    session_id           uuid        NOT NULL REFERENCES keygen_sessions (id),
    member_id            uuid        NOT NULL REFERENCES fund_members (id),
    -- FROST-идентификатор это один байт (api/proto/README.md).
    frost_identifier     integer     NOT NULL CHECK (frost_identifier BETWEEN 1 AND 255),
    round1_package       bytea,
    transport_public_key bytea,
    round1_at            timestamptz,
    round2_at            timestamptz,
    group_public_package bytea,
    finalized_at         timestamptz,
    PRIMARY KEY (session_id, member_id),
    UNIQUE (session_id, frost_identifier),
    CHECK ((round1_package IS NULL) = (transport_public_key IS NULL) AND (round1_package IS NULL) = (round1_at IS NULL)),
    CHECK ((group_public_package IS NULL) = (finalized_at IS NULL))
);

-- Шифротексты второго раунда: ровно один от каждого участника каждому другому. Сервер их не читает.
CREATE TABLE keygen_round2_packages (
    session_id          uuid        NOT NULL,
    sender_member_id    uuid        NOT NULL,
    recipient_member_id uuid        NOT NULL,
    encrypted_package   bytea       NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, sender_member_id, recipient_member_id),
    FOREIGN KEY (session_id, sender_member_id) REFERENCES keygen_participants (session_id, member_id),
    FOREIGN KEY (session_id, recipient_member_id) REFERENCES keygen_participants (session_id, member_id),
    CHECK (sender_member_id <> recipient_member_id)
);

-- +goose StatementBegin
CREATE FUNCTION keygen_round2_packages_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'keygen_round2_packages is append-only' USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER keygen_round2_packages_append_only BEFORE UPDATE OR DELETE ON keygen_round2_packages
    FOR EACH ROW EXECUTE FUNCTION keygen_round2_packages_forbid_change();

-- +goose Down
DROP TABLE keygen_round2_packages;
DROP TABLE keygen_participants;
DROP TABLE keygen_sessions;
DROP FUNCTION keygen_round2_packages_forbid_change();
