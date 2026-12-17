-- name: LockChatAuthor :exec
SELECT pg_advisory_xact_lock(hashtextextended('chat:' || @member_id::text, 0));

-- name: CountChatMessagesSince :one
SELECT count(*)::bigint AS total FROM chat_messages WHERE author_member_id = @author_member_id AND created_at > @since;

-- name: InsertChatMessage :one
INSERT INTO chat_messages (fund_id, author_member_id, body, created_at)
VALUES (@fund_id, @author_member_id, @body, @created_at)
RETURNING id, fund_id, author_member_id, body, created_at;

-- name: ListChatMessages :many
SELECT id, fund_id, author_member_id, body, created_at FROM chat_messages
WHERE fund_id = @fund_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;
