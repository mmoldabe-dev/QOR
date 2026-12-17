-- name: InsertEvent :exec
INSERT INTO outbox (fund_id, type, data, member_ids) VALUES (@fund_id, @type, @data, sqlc.narg(member_ids));

-- name: ClaimEvents :many
SELECT id, event_id, fund_id, type, data, member_ids, occurred_at
FROM outbox WHERE published_at IS NULL ORDER BY id LIMIT @batch_size FOR UPDATE SKIP LOCKED;

-- name: MarkEventsPublished :exec
UPDATE outbox SET published_at = now() WHERE id = ANY(@ids::bigint[]);
