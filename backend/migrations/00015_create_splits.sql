-- +goose Up
-- Учёт долгов между участниками: деньги фонда и ledger не затрагиваются.
CREATE TABLE splits (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id              uuid        NOT NULL REFERENCES funds (id),
    title                text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    total_zat            bigint      NOT NULL CHECK (total_zat > 0),
    paid_by_member_id    uuid        NOT NULL REFERENCES fund_members (id),
    created_by_member_id uuid        NOT NULL REFERENCES fund_members (id),
    created_at           timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX splits_fund_created_idx ON splits (fund_id, created_at DESC, id DESC);

-- ord хранит порядок долей из запроса: ответ отдаёт их так же, как они были заданы.
CREATE TABLE split_shares (
    split_id  uuid     NOT NULL REFERENCES splits (id),
    member_id uuid     NOT NULL REFERENCES fund_members (id),
    share_zat bigint   NOT NULL CHECK (share_zat >= 0),
    ord       smallint NOT NULL CHECK (ord >= 0),
    PRIMARY KEY (split_id, member_id),
    UNIQUE (split_id, ord)
);

CREATE TABLE debt_settlements (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id        uuid        NOT NULL REFERENCES funds (id),
    from_member_id uuid        NOT NULL REFERENCES fund_members (id),
    to_member_id   uuid        NOT NULL REFERENCES fund_members (id),
    amount_zat     bigint      NOT NULL CHECK (amount_zat > 0),
    created_at     timestamptz NOT NULL DEFAULT now(),
    CHECK (from_member_id <> to_member_id)
);

CREATE INDEX debt_settlements_fund_idx ON debt_settlements (fund_id);

-- +goose StatementBegin
CREATE FUNCTION splits_forbid_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER splits_append_only BEFORE UPDATE OR DELETE ON splits
    FOR EACH ROW EXECUTE FUNCTION splits_forbid_change();
CREATE TRIGGER split_shares_append_only BEFORE UPDATE OR DELETE ON split_shares
    FOR EACH ROW EXECUTE FUNCTION splits_forbid_change();
CREATE TRIGGER debt_settlements_append_only BEFORE UPDATE OR DELETE ON debt_settlements
    FOR EACH ROW EXECUTE FUNCTION splits_forbid_change();
CREATE TRIGGER splits_no_truncate BEFORE TRUNCATE ON splits
    FOR EACH STATEMENT EXECUTE FUNCTION splits_forbid_change();
CREATE TRIGGER split_shares_no_truncate BEFORE TRUNCATE ON split_shares
    FOR EACH STATEMENT EXECUTE FUNCTION splits_forbid_change();
CREATE TRIGGER debt_settlements_no_truncate BEFORE TRUNCATE ON debt_settlements
    FOR EACH STATEMENT EXECUTE FUNCTION splits_forbid_change();

-- +goose Down
DROP TABLE debt_settlements;
DROP TABLE split_shares;
DROP TABLE splits;
DROP FUNCTION splits_forbid_change();
