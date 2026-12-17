-- name: CreateFund :one
INSERT INTO funds (name, type, threshold, ends_at, created_by)
VALUES (@name, @type, @threshold, sqlc.narg(ends_at), @created_by)
RETURNING id, name, type, status, threshold, ends_at, created_at;

-- name: LockFund :one
SELECT id, status FROM funds WHERE id = @id FOR UPDATE;

-- name: GetFund :one
SELECT id, name, type, status, threshold, ends_at, created_at FROM funds WHERE id = @id;

-- name: UpdateFund :one
UPDATE funds SET
    name = COALESCE(sqlc.narg(name), name),
    ends_at = CASE WHEN @set_ends_at::boolean THEN sqlc.narg(ends_at) ELSE ends_at END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, type, status, threshold, ends_at, created_at;

-- name: ListFundsForUser :many
SELECT f.id, f.name, f.type, f.status, f.threshold, f.ends_at, f.created_at, m.role AS my_role
FROM funds f
JOIN fund_members m ON m.fund_id = f.id AND m.user_id = @user_id AND m.left_at IS NULL
WHERE (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (f.created_at, f.id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY f.created_at DESC, f.id DESC
LIMIT @page_size;

-- name: ActivateFund :execrows
UPDATE funds SET status = 'active', updated_at = now() WHERE id = @id AND status = 'keygen';

-- Закрытие допустимо только для временного активного фонда; условие в самом UPDATE держит переход единственным.
-- name: BeginClosingFund :execrows
UPDATE funds SET status = 'closing', updated_at = now() WHERE id = @id AND status = 'active' AND type = 'temporary';

-- name: MarkFundClosed :execrows
UPDATE funds SET status = 'closed', updated_at = now() WHERE id = @id AND status = 'closing';

-- Временные активные фонды, у которых наступил ends_at. Страницы идут по id: фонды, которым закрытие
-- мешает, не вытесняют остальные.
-- name: ListEndedFunds :many
SELECT id FROM funds
WHERE type = 'temporary' AND status = 'active' AND ends_at <= @now::timestamptz AND id > @after_id
ORDER BY id
LIMIT @page_size;
