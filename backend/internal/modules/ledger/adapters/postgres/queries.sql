-- name: CreateAccount :exec
INSERT INTO ledger_accounts (fund_id, code, allow_negative) VALUES (@fund_id, @code, @allow_negative)
ON CONFLICT (fund_id, code) DO NOTHING;

-- name: GetAccountID :one
SELECT id FROM ledger_accounts WHERE fund_id = @fund_id AND code = @code;

-- name: ListAccountBalances :many
SELECT a.code, COALESCE(SUM(e.amount_zat), 0)::bigint AS balance
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id = a.id
WHERE a.fund_id = @fund_id
GROUP BY a.code ORDER BY a.code;

-- name: GetAccountBalance :one
SELECT COALESCE(SUM(e.amount_zat), 0)::bigint AS balance
FROM ledger_accounts a LEFT JOIN ledger_entries e ON e.account_id = a.id
WHERE a.fund_id = @fund_id AND a.code = @code;

-- name: FindTransaction :one
SELECT id, kind FROM ledger_transactions WHERE fund_id = @fund_id AND idempotency_key = @idempotency_key;

-- name: ListTransactionEntries :many
SELECT a.code, e.amount_zat FROM ledger_entries e JOIN ledger_accounts a ON a.id = e.account_id
WHERE e.transaction_id = @transaction_id ORDER BY a.code;

-- name: InsertTransaction :one
INSERT INTO ledger_transactions (fund_id, idempotency_key, kind) VALUES (@fund_id, @idempotency_key, @kind)
RETURNING id;

-- name: InsertEntry :exec
INSERT INTO ledger_entries (transaction_id, account_id, fund_id, amount_zat)
VALUES (@transaction_id, @account_id, @fund_id, @amount_zat);

-- Деньги фонда: свободные, резерв исходящих, копилки и блокировки под гарантии.
-- name: AnalyticsFundTotalBefore :one
SELECT COALESCE(SUM(e.amount_zat), 0)::bigint AS total
FROM ledger_entries e
JOIN ledger_transactions t ON t.id = e.transaction_id
JOIN ledger_accounts a ON a.id = e.account_id
WHERE e.fund_id = @fund_id AND t.fund_id = @fund_id AND t.created_at < @before_at
  AND (a.code IN ('fund:available', 'hold:outgoing') OR starts_with(a.code, 'pot:') OR starts_with(a.code, 'hold:guarantee:'));

-- Пополнения это deposit на свободные деньги; расход это settle наружу или disburse на требование по займу.
-- Переводы в копилки и на гарантии, возвраты и списания долга сюда не попадают.
-- name: AnalyticsSeries :many
SELECT date_trunc(@bucket::text, t.created_at, 'UTC')::timestamptz AS period_start,
       COALESCE(SUM(e.amount_zat) FILTER (WHERE t.kind = 'deposit' AND a.code = 'fund:available'), 0)::bigint AS inflow_zat,
       COALESCE(SUM(e.amount_zat) FILTER (WHERE (t.kind = 'settle' AND a.code = 'external')
                                             OR (t.kind = 'disburse' AND starts_with(a.code, 'receivable:loan:'))), 0)::bigint AS outflow_zat,
       COALESCE(SUM(e.amount_zat) FILTER (WHERE a.code = 'fees'), 0)::bigint AS fees_zat,
       COALESCE(SUM(e.amount_zat) FILTER (WHERE a.code IN ('fund:available', 'hold:outgoing')
                                             OR starts_with(a.code, 'pot:') OR starts_with(a.code, 'hold:guarantee:')), 0)::bigint AS delta_zat
FROM ledger_entries e
JOIN ledger_transactions t ON t.id = e.transaction_id
JOIN ledger_accounts a ON a.id = e.account_id
WHERE e.fund_id = @fund_id AND t.fund_id = @fund_id AND t.created_at >= @from_at AND t.created_at < @to_at
GROUP BY 1
ORDER BY 1;
