-- +goose Up
-- Заём получает срок возврата и новое состояние: остаток долга может быть списан решением голосования.
-- Остаток считается как principal - repaid - written_off; статус всегда согласован с суммами.
ALTER TABLE loans
    ADD COLUMN due_at              timestamptz,
    ADD COLUMN written_off_zat     bigint NOT NULL DEFAULT 0 CHECK (written_off_zat >= 0),
    -- Заявка loan_writeoff, которой списан долг: повтор той же заявки ничего не проводит.
    ADD COLUMN writeoff_proposal_id uuid UNIQUE REFERENCES proposals (id);

ALTER TABLE loans DROP CONSTRAINT loans_status_check;
ALTER TABLE loans ADD CONSTRAINT loans_status_check CHECK (status IN ('active', 'repaid', 'written_off'));
ALTER TABLE loans ADD CONSTRAINT loans_written_off_check CHECK (
    repaid_zat + written_off_zat <= principal_zat
    AND (status = 'written_off') = (written_off_zat > 0)
    AND (status = 'written_off') = (writeoff_proposal_id IS NOT NULL)
    AND (status = 'active') = (repaid_zat + written_off_zat < principal_zat)
);

-- Срок возврата и списания ищут активные займы фонда.
CREATE INDEX loans_active_due_idx ON loans (fund_id, due_at) WHERE status = 'active' AND due_at IS NOT NULL;

-- Гарантия блокирует деньги гаранта в фонде на счёте hold:guarantee:{id}. Покрытие появляется только при
-- списании долга: тогда гарантия становится called, иначе при снятии залога released.
CREATE TABLE loan_guarantees (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    loan_id             uuid        NOT NULL,
    fund_id             uuid        NOT NULL REFERENCES funds (id),
    guarantor_member_id uuid        NOT NULL REFERENCES fund_members (id),
    amount_zat          bigint      NOT NULL CHECK (amount_zat > 0),
    status              text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'released', 'called')),
    covered_zat         bigint      NOT NULL DEFAULT 0 CHECK (covered_zat >= 0),
    -- Время вставки, а не начала транзакции: под блокировкой фонда порядок гарантий совпадает с порядком выдачи.
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    closed_at           timestamptz,
    FOREIGN KEY (loan_id, fund_id) REFERENCES loans (id, fund_id),
    CHECK (covered_zat <= amount_zat),
    CHECK ((status = 'active') = (closed_at IS NULL)),
    CHECK ((status = 'called') = (covered_zat > 0))
);

CREATE INDEX loan_guarantees_loan_created_idx ON loan_guarantees (loan_id, created_at DESC, id DESC);
-- Сумма активных залогов участника и заём, по которому нужно снять залог.
CREATE INDEX loan_guarantees_active_idx ON loan_guarantees (fund_id, guarantor_member_id) WHERE status = 'active';
CREATE INDEX loan_guarantees_called_idx ON loan_guarantees (fund_id) WHERE covered_zat > 0;

-- Заявка получает срок возврата займа и ссылку на списываемый заём (только в своём фонде).
ALTER TABLE proposals
    ADD COLUMN due_at  timestamptz,
    ADD COLUMN loan_id uuid;

ALTER TABLE proposals ADD CONSTRAINT proposals_loan_fund_fkey FOREIGN KEY (loan_id, fund_id) REFERENCES loans (id, fund_id);

ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check
    CHECK (kind IN ('spend', 'pot_transfer', 'loan', 'reimbursement', 'loan_writeoff'));

-- loan_writeoff, как и pot_transfer, не платит наружу: ни получателя, ни комиссии. loan_id
-- есть только у него, due_at только у займа. Условия записаны так, чтобы не давать NULL.
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_fields_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_fields_check CHECK (
    (kind = 'spend'
        AND char_length(recipient) >= 1
        AND pot_id IS NULL AND direction IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL
        AND loan_id IS NULL AND due_at IS NULL)
    OR (kind = 'pot_transfer'
        AND recipient = '' AND max_fee_zat = 0
        AND pot_id IS NOT NULL AND direction IS NOT NULL AND source_pot_id IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL
        AND loan_id IS NULL AND due_at IS NULL)
    OR (kind = 'loan'
        AND char_length(recipient) >= 1
        AND borrower_member_id IS NOT NULL AND source_pot_id IS NULL
        AND pot_id IS NULL AND direction IS NULL AND payee_member_id IS NULL
        AND loan_id IS NULL)
    OR (kind = 'reimbursement'
        AND char_length(recipient) >= 1
        AND payee_member_id IS NOT NULL AND payee_member_id = author_member_id AND source_pot_id IS NULL
        AND pot_id IS NULL AND direction IS NULL AND borrower_member_id IS NULL
        AND loan_id IS NULL AND due_at IS NULL)
    OR (kind = 'loan_writeoff'
        AND recipient = '' AND max_fee_zat = 0
        AND loan_id IS NOT NULL AND due_at IS NULL
        AND pot_id IS NULL AND direction IS NULL AND source_pot_id IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL)
);

-- По одному займу не может идти два голосования о списании.
CREATE UNIQUE INDEX proposals_open_writeoff_idx ON proposals (loan_id)
    WHERE kind = 'loan_writeoff' AND status = 'voting';

-- +goose Down
DROP INDEX proposals_open_writeoff_idx;
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_fields_check;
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
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check
    CHECK (kind IN ('spend', 'pot_transfer', 'loan', 'reimbursement'));
ALTER TABLE proposals DROP CONSTRAINT proposals_loan_fund_fkey;
ALTER TABLE proposals
    DROP COLUMN loan_id,
    DROP COLUMN due_at;
DROP TABLE loan_guarantees;
DROP INDEX loans_active_due_idx;
ALTER TABLE loans DROP CONSTRAINT loans_written_off_check;
ALTER TABLE loans DROP CONSTRAINT loans_status_check;
ALTER TABLE loans ADD CONSTRAINT loans_status_check CHECK (status IN ('active', 'repaid'));
ALTER TABLE loans
    DROP COLUMN writeoff_proposal_id,
    DROP COLUMN written_off_zat,
    DROP COLUMN due_at;
