-- +goose Up
-- Заявка остаётся одной сущностью голосования; поля вида лежат в той же строке. Идентификаторы
-- копилок без внешнего ключа: таблица pots создаётся позже, существование и принадлежность
-- фонду проверяет приложение под блокировкой фонда.
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check
    CHECK (kind IN ('spend', 'pot_transfer', 'loan', 'reimbursement'));

-- У pot_transfer нет получателя и комиссии: деньги не покидают фонд.
ALTER TABLE proposals DROP CONSTRAINT proposals_recipient_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_recipient_length_check CHECK (char_length(recipient) <= 512);

ALTER TABLE proposals
    ADD COLUMN pot_id             uuid,
    ADD COLUMN direction          text CHECK (direction IN ('to_pot', 'from_pot')),
    ADD COLUMN source_pot_id      uuid,
    ADD COLUMN borrower_member_id uuid REFERENCES fund_members (id),
    ADD COLUMN payee_member_id    uuid REFERENCES fund_members (id);

-- Какие поля допустимы, определяет вид. Условия записаны так, чтобы не давать NULL:
-- NULL в CHECK считался бы пройденной проверкой.
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_fields_check CHECK (
    (kind = 'spend'
        AND char_length(recipient) >= 1
        AND pot_id IS NULL AND direction IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL)
    OR (kind = 'pot_transfer'
        AND recipient = '' AND max_fee_zat = 0
        AND pot_id IS NOT NULL AND direction IS NOT NULL AND source_pot_id IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL)
    OR (kind = 'loan'
        AND char_length(recipient) >= 1
        AND borrower_member_id IS NOT NULL AND source_pot_id IS NULL
        AND pot_id IS NULL AND direction IS NULL AND payee_member_id IS NULL)
    OR (kind = 'reimbursement'
        AND char_length(recipient) >= 1
        AND payee_member_id IS NOT NULL AND payee_member_id = author_member_id AND source_pot_id IS NULL
        AND pot_id IS NULL AND direction IS NULL AND borrower_member_id IS NULL)
);

-- Закрытие копилки ищет незавершённые заявки, которые на неё ссылаются.
CREATE INDEX proposals_pot_open_idx ON proposals (pot_id)
    WHERE pot_id IS NOT NULL AND status IN ('voting', 'insufficient_funds', 'approved', 'signing', 'broadcast');
CREATE INDEX proposals_source_pot_open_idx ON proposals (source_pot_id)
    WHERE source_pot_id IS NOT NULL AND status IN ('voting', 'insufficient_funds', 'approved', 'signing', 'broadcast');

-- +goose Down
DROP INDEX proposals_source_pot_open_idx;
DROP INDEX proposals_pot_open_idx;
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_fields_check;
ALTER TABLE proposals
    DROP COLUMN payee_member_id,
    DROP COLUMN borrower_member_id,
    DROP COLUMN source_pot_id,
    DROP COLUMN direction,
    DROP COLUMN pot_id;
ALTER TABLE proposals DROP CONSTRAINT proposals_recipient_length_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_recipient_check CHECK (char_length(recipient) BETWEEN 1 AND 512);
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check CHECK (kind IN ('spend'));
