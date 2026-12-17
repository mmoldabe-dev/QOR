-- name: GetWallet :one
SELECT fund_id, address, ufvk, birthday_height, group_package_hash FROM fund_wallets WHERE fund_id = @fund_id;

-- name: InsertWallet :execrows
INSERT INTO fund_wallets (fund_id, address, ufvk, birthday_height, group_package_hash)
VALUES (@fund_id, @address, @ufvk, @birthday_height, @group_package_hash)
ON CONFLICT (fund_id) DO NOTHING;

-- name: ListWalletFunds :many
SELECT fund_id FROM fund_wallets ORDER BY created_at, fund_id;

-- name: GetMemberAddress :one
SELECT address FROM member_addresses WHERE fund_id = @fund_id AND member_id = @member_id;

-- Параллельные запросы одного участника сходятся на одной строке.
-- name: InsertMemberAddress :exec
INSERT INTO member_addresses (fund_id, member_id, address)
VALUES (@fund_id, @member_id, @address)
ON CONFLICT DO NOTHING;

-- name: GetMemberByAddress :one
SELECT member_id FROM member_addresses WHERE fund_id = @fund_id AND address = @address;

-- name: GetChainTransaction :one
SELECT id, status, confirmations FROM chain_transactions
WHERE fund_id = @fund_id AND txid = @txid AND output_index = @output_index;

-- name: GetIncomingDeposit :one
SELECT amount_zat, member_id, status FROM chain_transactions
WHERE fund_id = @fund_id AND txid = @txid AND output_index = @output_index AND direction = 'incoming';

-- name: InsertIncoming :exec
INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status, confirmations, confirmed_at)
VALUES (@fund_id, @txid, @output_index, 'incoming', @amount_zat, @address, sqlc.narg(member_id), @status, @confirmations,
        CASE WHEN @status::text = 'confirmed' THEN now() END);

-- name: ConfirmIncoming :exec
UPDATE chain_transactions
SET status = 'confirmed', amount_zat = @amount_zat, confirmations = @confirmations, updated_at = now(),
    confirmed_at = COALESCE(confirmed_at, now())
WHERE id = @id;

-- name: SetConfirmations :exec
UPDATE chain_transactions SET confirmations = @confirmations, updated_at = now() WHERE id = @id;

-- Завершённая транзакция не возвращается в другое состояние повтором события.
-- name: UpsertOutgoing :exec
INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, fee_zat, status, confirmations)
VALUES (@fund_id, @txid, @output_index, 'outgoing', @amount_zat, @fee_zat, @status, @confirmations)
ON CONFLICT (fund_id, txid, output_index) DO UPDATE
SET status = EXCLUDED.status, amount_zat = EXCLUDED.amount_zat, fee_zat = EXCLUDED.fee_zat,
    confirmations = EXCLUDED.confirmations, updated_at = now()
WHERE chain_transactions.direction = 'outgoing' AND chain_transactions.status = 'pending';

-- name: SumPendingIncoming :one
SELECT COALESCE(SUM(amount_zat), 0)::bigint AS total FROM chain_transactions
WHERE fund_id = @fund_id AND direction = 'incoming' AND status = 'pending';

-- Одна запись на txid: выходы фонда суммируются, статус худший из строк группы.
-- name: ListTransactions :many
SELECT g.txid, g.direction, g.amount_zat, g.fee_zat, g.confirmations, g.status, g.detected_at, g.my_deposit_zat
FROM (
    SELECT t.txid,
           min(t.direction)::text AS direction,
           sum(t.amount_zat)::bigint AS amount_zat,
           sum(t.fee_zat)::bigint AS fee_zat,
           min(t.confirmations)::int AS confirmations,
           (CASE WHEN bool_or(t.status = 'failed') THEN 'failed'
                 WHEN bool_or(t.status = 'pending') THEN 'pending'
                 ELSE 'confirmed' END)::text AS status,
           min(t.detected_at)::timestamptz AS detected_at,
           COALESCE(sum(t.amount_zat) FILTER (WHERE t.direction = 'incoming' AND t.member_id = @member_id), 0)::bigint AS my_deposit_zat
    FROM chain_transactions t
    WHERE t.fund_id = @fund_id
    GROUP BY t.txid
) g
WHERE sqlc.narg(after_detected_at)::timestamptz IS NULL
   OR (g.detected_at, g.txid) < (sqlc.narg(after_detected_at)::timestamptz, sqlc.narg(after_txid)::text)
ORDER BY g.detected_at DESC, g.txid DESC
LIMIT @page_size;

-- name: GetWatcherCursor :one
SELECT cursor FROM watcher_cursors WHERE name = @name;

-- name: SaveWatcherCursor :exec
INSERT INTO watcher_cursors (name, cursor) VALUES (@name, @cursor)
ON CONFLICT (name) DO UPDATE SET cursor = EXCLUDED.cursor, updated_at = now();

-- Повтор отложенного события (после сбоя между откатом и записью) не создаёт вторую строку.
-- name: InsertParkedEvent :exec
INSERT INTO parked_events (cursor, fund_id, txid, kind, error_code, payload)
VALUES (@cursor, @fund_id, @txid, @kind, @error_code, @payload)
ON CONFLICT (cursor) DO NOTHING;

-- Подтверждённые пополнения по участникам за [from, to); время подтверждения совпадает со временем проводки в ledger.
-- name: SumMemberDepositsBetween :many
SELECT member_id, SUM(amount_zat)::bigint AS total
FROM chain_transactions
WHERE fund_id = @fund_id AND direction = 'incoming' AND status = 'confirmed' AND member_id IS NOT NULL
  AND confirmed_at >= @from_at AND confirmed_at < @to_at
GROUP BY member_id;

-- Подтверждённые пополнения по участникам за всё время: основа чистого вклада.
-- name: SumMemberDeposits :many
SELECT member_id, SUM(amount_zat)::bigint AS total
FROM chain_transactions
WHERE fund_id = @fund_id AND direction = 'incoming' AND status = 'confirmed' AND member_id IS NOT NULL
GROUP BY member_id;
