-- name: InsertPot :one
INSERT INTO pots (fund_id, name, target_zat, created_by_member_id)
VALUES (@fund_id, @name, sqlc.narg(target_zat), @created_by_member_id)
RETURNING *;

-- name: GetPot :one
SELECT * FROM pots WHERE id = @id;

-- name: ListPots :many
SELECT * FROM pots
WHERE fund_id = @fund_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: UpdatePot :one
UPDATE pots SET name = COALESCE(sqlc.narg(name), name), target_zat = COALESCE(sqlc.narg(target_zat), target_zat)
WHERE id = @id
RETURNING *;

-- name: ClosePot :one
UPDATE pots SET status = 'closed', closed_at = now() WHERE id = @id
RETURNING *;

-- Копилки, которые ещё не закрыты: закрытию фонда мешает любая.
-- name: HasOpenPots :one
SELECT EXISTS (SELECT 1 FROM pots WHERE fund_id = @fund_id AND status <> 'closed') AS open;
