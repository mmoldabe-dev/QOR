-- +goose Up
-- Закрытие временного фонда: выплата долей одной транзакцией с несколькими выходами. Заявка kind=closing
-- хранит выходы в proposal_outputs, сессия подписи копирует их в signing_session_outputs.

ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check
    CHECK (kind IN ('spend', 'pot_transfer', 'loan', 'reimbursement', 'loan_writeoff', 'closing'));

-- У closing нет получателя: адреса лежат в выходах. Комиссия задаётся как у обычного платежа.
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
    OR (kind = 'closing'
        AND recipient = ''
        AND pot_id IS NULL AND direction IS NULL AND source_pot_id IS NULL
        AND borrower_member_id IS NULL AND payee_member_id IS NULL
        AND loan_id IS NULL AND due_at IS NULL)
);

-- У фонда не бывает двух выплат при закрытии одновременно: новая создаётся, только когда прежняя завершилась.
CREATE UNIQUE INDEX proposals_open_closing_idx ON proposals (fund_id)
    WHERE kind = 'closing' AND status IN ('voting', 'insufficient_funds', 'approved', 'signing', 'broadcast');

-- Выходы замораживаются при создании заявки: триггер не даёт их менять и удалять.
-- +goose StatementBegin
CREATE FUNCTION payment_outputs_guard() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% rows are never updated or deleted', TG_TABLE_NAME USING ERRCODE = '55000';
END;
$$;
-- +goose StatementEnd

CREATE TABLE proposal_outputs (
    proposal_id uuid   NOT NULL,
    fund_id     uuid   NOT NULL,
    idx         integer NOT NULL CHECK (idx >= 0),
    member_id   uuid   NOT NULL REFERENCES fund_members (id),
    address     text   NOT NULL CHECK (char_length(address) BETWEEN 1 AND 512),
    amount_zat  bigint NOT NULL CHECK (amount_zat > 0),
    PRIMARY KEY (proposal_id, idx),
    -- Один выход на участника: доля участника выплачивается целиком.
    UNIQUE (proposal_id, member_id),
    FOREIGN KEY (proposal_id, fund_id) REFERENCES proposals (id, fund_id)
);

CREATE TRIGGER proposal_outputs_immutable BEFORE UPDATE OR DELETE ON proposal_outputs
    FOR EACH ROW EXECUTE FUNCTION payment_outputs_guard();

-- Сессия подписи с несколькими выходами не имеет единого получателя: recipient пуст, а сумма сессии
-- равна сумме выходов. Для обычного платежа recipient по-прежнему обязателен, это проверяет приложение.
ALTER TABLE signing_sessions DROP CONSTRAINT signing_sessions_recipient_check;
ALTER TABLE signing_sessions ADD CONSTRAINT signing_sessions_recipient_length_check CHECK (char_length(recipient) <= 512);

CREATE TABLE signing_session_outputs (
    session_id uuid    NOT NULL REFERENCES signing_sessions (id),
    idx        integer NOT NULL CHECK (idx >= 0),
    member_id  uuid    NOT NULL REFERENCES fund_members (id),
    address    text    NOT NULL CHECK (char_length(address) BETWEEN 1 AND 512),
    amount_zat bigint  NOT NULL CHECK (amount_zat > 0),
    PRIMARY KEY (session_id, idx),
    UNIQUE (session_id, member_id)
);

CREATE TRIGGER signing_session_outputs_immutable BEFORE UPDATE OR DELETE ON signing_session_outputs
    FOR EACH ROW EXECUTE FUNCTION payment_outputs_guard();

-- Адрес, на который участник получит свою долю при закрытии фонда. Свой у каждого участника фонда.
CREATE TABLE member_payout_addresses (
    member_id  uuid        PRIMARY KEY REFERENCES fund_members (id),
    fund_id    uuid        NOT NULL REFERENCES funds (id),
    address    text        NOT NULL CHECK (char_length(address) BETWEEN 1 AND 512),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX member_payout_addresses_fund_idx ON member_payout_addresses (fund_id);

-- Плановое закрытие не удалось начать из-за препятствий: отметка нужна, чтобы писать в аудит один раз
-- на дату окончания, а не при каждом запуске задания.
CREATE TABLE fund_closing_blocks (
    fund_id  uuid        PRIMARY KEY REFERENCES funds (id),
    ends_at  timestamptz NOT NULL,
    blockers text[]      NOT NULL CHECK (cardinality(blockers) > 0),
    noted_at timestamptz NOT NULL DEFAULT now()
);

-- Фонд, закрытие которого началось по расписанию и ещё не завершено: задание возвращается к нему, пока
-- остаток не станет нечем делить, и закрывает без участия человека.
CREATE TABLE scheduled_closings (
    fund_id    uuid        PRIMARY KEY REFERENCES funds (id),
    started_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE scheduled_closings;
DROP TABLE fund_closing_blocks;
DROP TABLE member_payout_addresses;
DROP TABLE signing_session_outputs;
ALTER TABLE signing_sessions DROP CONSTRAINT signing_sessions_recipient_length_check;
ALTER TABLE signing_sessions ADD CONSTRAINT signing_sessions_recipient_check CHECK (char_length(recipient) BETWEEN 1 AND 512);
DROP TABLE proposal_outputs;
DROP FUNCTION payment_outputs_guard();
DROP INDEX proposals_open_closing_idx;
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
ALTER TABLE proposals DROP CONSTRAINT proposals_kind_check;
ALTER TABLE proposals ADD CONSTRAINT proposals_kind_check
    CHECK (kind IN ('spend', 'pot_transfer', 'loan', 'reimbursement', 'loan_writeoff'));
