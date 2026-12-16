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
