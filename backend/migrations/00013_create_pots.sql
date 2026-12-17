-- +goose Up
CREATE TABLE pots (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id              uuid        NOT NULL REFERENCES funds (id),
    name                 text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    target_zat           bigint      CHECK (target_zat > 0),
    status               text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'closed')),
    created_by_member_id uuid        NOT NULL REFERENCES fund_members (id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    closed_at            timestamptz,
    CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
    UNIQUE (id, fund_id)
);

CREATE INDEX pots_fund_created_idx ON pots (fund_id, created_at DESC, id DESC);
-- Закрытая копилка освобождает название.
CREATE UNIQUE INDEX pots_active_name_idx ON pots (fund_id, lower(name)) WHERE status = 'active';

-- Заявка ссылается на копилку только своего фонда: приложение это проверяет, БД подстраховывает.
ALTER TABLE proposals ADD CONSTRAINT proposals_pot_fund_fkey FOREIGN KEY (pot_id, fund_id) REFERENCES pots (id, fund_id);
ALTER TABLE proposals ADD CONSTRAINT proposals_source_pot_fund_fkey FOREIGN KEY (source_pot_id, fund_id) REFERENCES pots (id, fund_id);

-- +goose Down
ALTER TABLE proposals DROP CONSTRAINT proposals_source_pot_fund_fkey;
ALTER TABLE proposals DROP CONSTRAINT proposals_pot_fund_fkey;
DROP TABLE pots;
