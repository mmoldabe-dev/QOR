-- +goose Up
CREATE TABLE proposals (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id          uuid        NOT NULL REFERENCES funds (id),
    author_member_id uuid        NOT NULL REFERENCES fund_members (id),
    kind             text        NOT NULL DEFAULT 'spend' CHECK (kind IN ('spend')),
    -- Версия растёт при каждом изменении условий; голоса считаются только по текущей.
    version          integer     NOT NULL DEFAULT 1 CHECK (version >= 1),
    status           text        NOT NULL DEFAULT 'voting' CHECK (status IN (
        'voting', 'approved', 'insufficient_funds', 'rejected', 'cancelled', 'expired',
        'signing', 'broadcast', 'confirmed', 'failed')),
    amount_zat       bigint      NOT NULL CHECK (amount_zat > 0),
    max_fee_zat      bigint      NOT NULL CHECK (max_fee_zat >= 0),
    recipient        text        NOT NULL CHECK (char_length(recipient) BETWEEN 1 AND 512),
    purpose          text        NOT NULL CHECK (char_length(purpose) BETWEEN 1 AND 500),
    expires_at       timestamptz NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    -- Сумма с комиссией помещается в int64: её резервирует ledger.
    CHECK (amount_zat <= 9223372036854775807 - max_fee_zat),
    UNIQUE (id, fund_id)
);

CREATE INDEX proposals_fund_created_idx ON proposals (fund_id, created_at DESC, id DESC);
-- Для фоновой проверки сроков и повторной проверки баланса.
CREATE INDEX proposals_open_idx ON proposals (expires_at) WHERE status IN ('voting', 'insufficient_funds');

-- Голос неизменяем, один на участника и версию заявки. Голоса прошлых версий остаются
-- в истории и в подсчёте не участвуют.
CREATE TABLE proposal_votes (
    id               bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    proposal_id      uuid        NOT NULL REFERENCES proposals (id),
    proposal_version integer     NOT NULL CHECK (proposal_version >= 1),
    member_id        uuid        NOT NULL REFERENCES fund_members (id),
    decision         text        NOT NULL CHECK (decision IN ('approve', 'reject')),
    -- Commitment нужен только голосу за и непрозрачен для сервера.
    commitment       bytea,
    created_at       timestamptz NOT NULL DEFAULT now(),
    -- Отпечаток для поиска повторного использования: сам bytea велик для индекса.
    commitment_digest bytea GENERATED ALWAYS AS (sha256(commitment)) STORED,
    CHECK ((decision = 'approve') = (commitment IS NOT NULL)),
    UNIQUE (proposal_id, proposal_version, member_id)
);

-- Один commitment участника годится для одного голоса за всё время: те же nonces под другим
-- сообщением раскрыли бы долю ключа.
CREATE UNIQUE INDEX proposal_votes_commitment_idx ON proposal_votes (member_id, commitment_digest)
    WHERE commitment_digest IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION proposal_votes_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'proposal_votes is append-only' USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER proposal_votes_append_only BEFORE UPDATE OR DELETE ON proposal_votes
    FOR EACH ROW EXECUTE FUNCTION proposal_votes_forbid_change();

-- +goose Down
DROP TABLE proposal_votes;
DROP TABLE proposals;
DROP FUNCTION proposal_votes_forbid_change();
