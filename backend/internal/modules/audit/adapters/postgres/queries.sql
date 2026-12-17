-- name: LockChain :exec
SELECT pg_advisory_xact_lock(hashtextextended(@chain_key::text, 0));

-- name: GetChainHead :one
SELECT seq, hash FROM audit_log WHERE chain_key = @chain_key ORDER BY seq DESC LIMIT 1;

-- name: InsertAuditEntry :exec
INSERT INTO audit_log (chain_key, seq, fund_id, actor_user_id, action, payload, created_at, prev_hash, hash)
VALUES (@chain_key, @seq, sqlc.narg(fund_id), sqlc.narg(actor_user_id), @action, @payload, @created_at, @prev_hash, @hash);

-- name: ListChainFrom :many
SELECT seq, fund_id, actor_user_id, action, payload, created_at, prev_hash, hash
FROM audit_log WHERE chain_key = @chain_key AND seq > @after_seq ORDER BY seq LIMIT @page_size;
