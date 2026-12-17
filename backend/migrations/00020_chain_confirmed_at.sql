-- +goose Up
-- Момент, когда пополнение стало подтверждённым и попало в ledger: по нему аналитика группирует
-- пополнения тем же временем, что и проводка. updated_at для этого не годится: он растёт с числом подтверждений.
ALTER TABLE chain_transactions ADD COLUMN confirmed_at timestamptz;

UPDATE chain_transactions SET confirmed_at = updated_at WHERE direction = 'incoming' AND status = 'confirmed';

-- +goose Down
ALTER TABLE chain_transactions DROP COLUMN confirmed_at;
