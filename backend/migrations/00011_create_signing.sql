-- +goose Up
-- Сессия подписи: одна попытка собрать подписи под одобренную заявку. Если срок вышел до
-- отправки в сеть, пакет отменяется и создаётся новая сессия (attempt + 1) с новыми commitments.
CREATE TABLE signing_sessions (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id              uuid        NOT NULL REFERENCES funds (id),
    proposal_id          uuid        NOT NULL,
    proposal_version     integer     NOT NULL CHECK (proposal_version >= 1),
    attempt              integer     NOT NULL CHECK (attempt >= 1),
    status               text        NOT NULL CHECK (status IN (
        'collecting_commitments', 'preparing_package', 'collecting_shares',
        'broadcasting', 'broadcast', 'expired', 'failed')),
    -- Условия копируются из одобренной заявки: после одобрения они не меняются,
    -- а подписывается именно эта трата.
    recipient            text        NOT NULL CHECK (char_length(recipient) BETWEEN 1 AND 512),
    amount_zat           bigint      NOT NULL CHECK (amount_zat > 0),
    max_fee_zat          bigint      NOT NULL CHECK (max_fee_zat >= 0),
    deadline             timestamptz NOT NULL,
    -- Пакет заполняется одним действием, когда провайдер собрал транзакцию.
    package_id           text,
    package              bytea,
    verification_payload bytea,
    fee_zat              bigint      NOT NULL DEFAULT 0 CHECK (fee_zat >= 0),
    expiry_height        bigint      NOT NULL DEFAULT 0 CHECK (expiry_height >= 0),
    txid                 text        CHECK (char_length(txid) BETWEEN 1 AND 128),
    broadcast_at         timestamptz,
    -- Исход после отправки: подтверждение или отказ сети. Пока пусто, ждём сеть.
    outcome              text        CHECK (outcome IN ('confirmed', 'failed')),
    outcome_at           timestamptz,
    -- Когда в последний раз сверяли статус транзакции с провайдером.
    checked_at           timestamptz,
    failure_reason       text,
    -- Сессия просрочена, но пакет у провайдера ещё не отменён: в каком статусе она была. Пока
    -- значение есть, заявка не получает замену и резерв не возвращается.
    retire_from          text        CHECK (retire_from IN ('collecting_commitments', 'preparing_package', 'collecting_shares')),
    -- Сбои обработки подряд и время следующей попытки: больной сеанс не занимает очередь здоровым.
    fail_count           integer     NOT NULL DEFAULT 0 CHECK (fail_count >= 0),
    next_attempt_at      timestamptz NOT NULL DEFAULT now(),
    -- Сеанс требует ручного разбора: отметка ставится один раз и снимается, когда он продвинулся.
    attention_at         timestamptz,
    attention_reason     text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (proposal_id, fund_id) REFERENCES proposals (id, fund_id),
    UNIQUE (proposal_id, attempt),
    CHECK ((package_id IS NULL) = (package IS NULL) AND (package IS NULL) = (verification_payload IS NULL)),
    CHECK (package IS NULL OR (length(package) > 0 AND length(verification_payload) > 0 AND package_id <> '')),
    CHECK (retire_from IS NULL OR status = 'expired'),
    CHECK ((attention_at IS NULL) = (attention_reason IS NULL)),
    CHECK (status NOT IN ('collecting_shares', 'broadcasting', 'broadcast') OR package_id IS NOT NULL),
    CHECK ((status = 'broadcast') = (txid IS NOT NULL)),
    CHECK (outcome IS NULL OR status = 'broadcast')
);

-- У заявки одновременно живёт не больше одной сессии, ждущей подписей или отправки.
CREATE UNIQUE INDEX signing_sessions_live_idx ON signing_sessions (proposal_id)
    WHERE status IN ('collecting_commitments', 'preparing_package', 'collecting_shares', 'broadcasting');
CREATE UNIQUE INDEX signing_sessions_txid_idx ON signing_sessions (fund_id, txid) WHERE txid IS NOT NULL;
-- Для фонового задания: всё, что ждёт обработки, в порядке очередной попытки.
CREATE INDEX signing_sessions_due_idx ON signing_sessions (next_attempt_at)
    WHERE status IN ('collecting_commitments', 'preparing_package', 'collecting_shares', 'broadcasting')
        OR retire_from IS NOT NULL OR (status = 'broadcast' AND outcome IS NULL);

-- Подписанты сессии. Commitment и доля подписи неизменяемы: после приёма их нельзя заменить.
CREATE TABLE signing_signers (
    session_id        uuid        NOT NULL REFERENCES signing_sessions (id),
    member_id         uuid        NOT NULL REFERENCES fund_members (id),
    commitment        bytea,
    commitment_at     timestamptz,
    share             bytea,
    share_at          timestamptz,
    -- Отпечаток нужен для поиска повторно использованных commitments: сам bytea велик для индекса.
    commitment_digest bytea GENERATED ALWAYS AS (sha256(commitment)) STORED,
    PRIMARY KEY (session_id, member_id),
    CHECK ((commitment IS NULL) = (commitment_at IS NULL)),
    CHECK ((share IS NULL) = (share_at IS NULL)),
    CHECK (share IS NULL OR commitment IS NOT NULL)
);

-- Один commitment участника можно использовать один раз за всё время: повторные nonces раскрывают долю ключа.
CREATE UNIQUE INDEX signing_signers_digest_idx ON signing_signers (member_id, commitment_digest)
    WHERE commitment_digest IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION signing_signers_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'signing_signers rows are never deleted' USING ERRCODE = '55000';
    END IF;
    IF NEW.session_id <> OLD.session_id OR NEW.member_id <> OLD.member_id
        OR (OLD.commitment IS NOT NULL AND NEW.commitment IS DISTINCT FROM OLD.commitment)
        OR (OLD.share IS NOT NULL AND NEW.share IS DISTINCT FROM OLD.share) THEN
        RAISE EXCEPTION 'signing_signers values are immutable once set' USING ERRCODE = '55000';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER signing_signers_immutable BEFORE UPDATE OR DELETE ON signing_signers
    FOR EACH ROW EXECUTE FUNCTION signing_signers_guard();

-- +goose Down
DROP TABLE signing_signers;
DROP TABLE signing_sessions;
DROP FUNCTION signing_signers_guard();
