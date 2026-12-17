-- +goose Up
-- Заём появляется, когда заявка kind=loan подтверждена сетью: сумма стала дебиторкой
-- receivable:loan:{id}. Заём по заявке один: повторное подтверждение не создаёт второй.
CREATE TABLE loans (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    fund_id            uuid        NOT NULL REFERENCES funds (id),
    proposal_id        uuid        NOT NULL UNIQUE,
    borrower_member_id uuid        NOT NULL REFERENCES fund_members (id),
    principal_zat      bigint      NOT NULL CHECK (principal_zat > 0),
    repaid_zat         bigint      NOT NULL DEFAULT 0 CHECK (repaid_zat >= 0),
    status             text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'repaid')),
    created_at         timestamptz NOT NULL DEFAULT now(),
    -- Погашен ровно тогда, когда возвращено всё: статус не расходится с суммой.
    CHECK (repaid_zat <= principal_zat),
    CHECK ((status = 'repaid') = (repaid_zat = principal_zat)),
    FOREIGN KEY (proposal_id, fund_id) REFERENCES proposals (id, fund_id),
    UNIQUE (id, fund_id)
);

CREATE INDEX loans_fund_created_idx ON loans (fund_id, created_at DESC, id DESC);

-- Возврат засчитывает часть подтверждённого пополнения заёмщика. Пополнение (txid, выход)
-- можно засчитать не больше его суммы в целом по фонду; сумму считает app под блокировкой фонда.
CREATE TABLE loan_repayments (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    loan_id               uuid        NOT NULL,
    fund_id               uuid        NOT NULL REFERENCES funds (id),
    txid                  text        NOT NULL CHECK (char_length(txid) BETWEEN 1 AND 128),
    output_index          integer     NOT NULL DEFAULT 0 CHECK (output_index >= 0),
    amount_zat            bigint      NOT NULL CHECK (amount_zat > 0),
    recorded_by_member_id uuid        NOT NULL REFERENCES fund_members (id),
    created_at            timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (loan_id, fund_id) REFERENCES loans (id, fund_id)
);

CREATE INDEX loan_repayments_loan_created_idx ON loan_repayments (loan_id, created_at DESC, id DESC);
CREATE INDEX loan_repayments_deposit_idx ON loan_repayments (fund_id, txid, output_index);

-- +goose Down
DROP TABLE loan_repayments;
DROP TABLE loans;
