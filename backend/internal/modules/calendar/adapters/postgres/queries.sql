-- Лимит событий участника считается под этой блокировкой: два параллельных создания не обойдут его.
-- name: LockMemberCalendar :exec
SELECT pg_advisory_xact_lock(hashtextextended('calendar:' || @member_id::text, 0));

-- Прошедшие события в лимит не входят: иначе он исчерпался бы навсегда.
-- name: CountMemberEvents :one
SELECT count(*)::int FROM calendar_events
WHERE created_by_member_id = @member_id AND deleted_at IS NULL AND starts_at >= now();

-- name: InsertEvent :one
INSERT INTO calendar_events (fund_id, title, starts_at, remind_at, visibility, created_by_member_id)
VALUES (@fund_id, @title, @starts_at, sqlc.narg(remind_at), @visibility, @created_by_member_id)
RETURNING *;

-- name: GetEvent :one
SELECT * FROM calendar_events WHERE id = @id AND deleted_at IS NULL;

-- name: DeleteEvent :execrows
UPDATE calendar_events SET deleted_at = now() WHERE id = @id AND deleted_at IS NULL;

-- События фонда и личные события самого участника, начало которых в [from_at, to_at).
-- name: ListEvents :many
SELECT * FROM calendar_events
WHERE fund_id = @fund_id AND deleted_at IS NULL
  AND starts_at >= @from_at AND starts_at < @to_at
  AND (visibility = 'fund' OR created_by_member_id = @member_id)
ORDER BY starts_at, id;

-- Занимает пачку наступивших напоминаний и сразу помечает их отправленными. SKIP LOCKED
-- даёт параллельным воркерам непересекающиеся пачки; откат транзакции вернёт пометку.
-- name: ClaimDueReminders :many
WITH due AS MATERIALIZED (
    SELECT d.id FROM calendar_events d
    WHERE d.remind_at IS NOT NULL AND d.reminded_at IS NULL AND d.deleted_at IS NULL AND d.remind_at <= now()
    ORDER BY d.remind_at, d.id
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
UPDATE calendar_events e SET reminded_at = now()
FROM due
WHERE e.id = due.id
RETURNING e.id, e.fund_id, e.title, e.starts_at, e.visibility, e.created_by_member_id;
