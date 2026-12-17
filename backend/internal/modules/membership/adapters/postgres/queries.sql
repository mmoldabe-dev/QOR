-- name: AddMember :one
INSERT INTO fund_members (fund_id, user_id, role) VALUES (@fund_id, @user_id, @role)
RETURNING id, fund_id, user_id, role, frost_identifier, joined_at;

-- name: GetActiveMemberByUser :one
SELECT m.id, m.fund_id, m.user_id, m.role, m.frost_identifier, m.joined_at, u.name
FROM fund_members m JOIN users u ON u.id = m.user_id
WHERE m.fund_id = @fund_id AND m.user_id = @user_id AND m.left_at IS NULL;

-- name: GetActiveMember :one
SELECT m.id, m.fund_id, m.user_id, m.role, m.frost_identifier, m.joined_at, u.name
FROM fund_members m JOIN users u ON u.id = m.user_id
WHERE m.fund_id = @fund_id AND m.id = @id AND m.left_at IS NULL;

-- name: ListMembers :many
SELECT m.id, m.fund_id, m.user_id, m.role, m.frost_identifier, m.joined_at, u.name
FROM fund_members m JOIN users u ON u.id = m.user_id
WHERE m.fund_id = @fund_id AND m.left_at IS NULL
  AND (sqlc.narg(after_joined_at)::timestamptz IS NULL
       OR (m.joined_at, m.id) > (sqlc.narg(after_joined_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY m.joined_at, m.id
LIMIT @page_size;

-- name: UpdateMemberRole :one
UPDATE fund_members SET role = @role WHERE id = @id AND left_at IS NULL
RETURNING id, fund_id, user_id, role, frost_identifier, joined_at;

-- name: ListActiveMembershipsOfUser :many
SELECT fund_id, id AS member_id FROM fund_members WHERE user_id = @user_id AND left_at IS NULL;

-- name: CreateInvite :one
INSERT INTO invites (fund_id, role, token_hash, created_by, expires_at)
VALUES (@fund_id, @role, @token_hash, @created_by, @expires_at)
RETURNING id, fund_id, role, created_at, expires_at;

-- name: GetInviteByTokenHash :one
SELECT id, fund_id, role, created_by, created_at, expires_at, used_by FROM invites WHERE token_hash = @token_hash FOR UPDATE;

-- name: MarkInviteUsed :exec
UPDATE invites SET used_by = @used_by, used_at = now() WHERE id = @id;

-- name: LockInviteKey :exec
SELECT pg_advisory_xact_lock(hashtextextended(@resource::text, 0));

-- name: CountSigners :one
SELECT count(*)::int FROM fund_members WHERE fund_id = @fund_id AND left_at IS NULL AND frost_identifier IS NOT NULL;

-- name: ListActiveMembersByIDs :many
SELECT m.id, m.fund_id, m.user_id, m.role, m.frost_identifier, m.joined_at, u.name
FROM fund_members m JOIN users u ON u.id = m.user_id
WHERE m.fund_id = @fund_id AND m.id = ANY(@ids::uuid[]) AND m.left_at IS NULL;

-- Идентификатор выдаётся один раз: повторная выдача не затирает ключ участника.
-- name: SetMemberFrostIdentifier :execrows
UPDATE fund_members SET frost_identifier = @frost_identifier
WHERE id = @id AND fund_id = @fund_id AND left_at IS NULL AND frost_identifier IS NULL;
