-- name: LockFundDebts :exec
SELECT pg_advisory_xact_lock(hashtextextended('debts:' || @fund_id::text, 0));

-- name: InsertSplit :one
INSERT INTO splits (fund_id, title, total_zat, paid_by_member_id, created_by_member_id)
VALUES (@fund_id, @title, @total_zat, @paid_by_member_id, @created_by_member_id)
RETURNING *;

-- name: InsertSplitShare :exec
INSERT INTO split_shares (split_id, member_id, share_zat, ord)
VALUES (@split_id, @member_id, @share_zat, @ord);

-- name: ListSplits :many
SELECT * FROM splits
WHERE fund_id = @fund_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: ListSplitShares :many
SELECT split_id, member_id, share_zat FROM split_shares
WHERE split_id = ANY(@split_ids::uuid[])
ORDER BY split_id, ord;

-- Сальдо участников, которые участвовали хотя бы в одном расходе или расчёте.
-- name: ListDebtBalances :many
SELECT member_id, sum(net)::bigint AS net_zat FROM (
    SELECT paid_by_member_id AS member_id, total_zat AS net FROM splits sp WHERE sp.fund_id = @fund_id
    UNION ALL
    SELECT sh.member_id, -sh.share_zat FROM split_shares sh JOIN splits s ON s.id = sh.split_id WHERE s.fund_id = @fund_id
    UNION ALL
    SELECT from_member_id, amount_zat FROM debt_settlements ds WHERE ds.fund_id = @fund_id
    UNION ALL
    SELECT to_member_id, -amount_zat FROM debt_settlements ds WHERE ds.fund_id = @fund_id
) t
GROUP BY member_id
ORDER BY member_id;

-- name: InsertDebtSettlement :one
INSERT INTO debt_settlements (fund_id, from_member_id, to_member_id, amount_zat)
VALUES (@fund_id, @from_member_id, @to_member_id, @amount_zat)
RETURNING *;
