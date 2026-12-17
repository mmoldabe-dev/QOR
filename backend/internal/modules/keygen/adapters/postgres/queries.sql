-- name: InsertSession :one
INSERT INTO keygen_sessions (fund_id, threshold, created_by, expires_at)
VALUES (@fund_id, @threshold, @created_by, @expires_at)
RETURNING id;

-- Идентификатор участника это его позиция в списке, начиная с 1.
-- name: InsertParticipants :exec
INSERT INTO keygen_participants (session_id, member_id, frost_identifier)
SELECT @session_id, m.member_id, m.position::int
FROM unnest(@member_ids::uuid[]) WITH ORDINALITY AS m(member_id, position);

-- name: GetSessionFund :one
SELECT fund_id FROM keygen_sessions WHERE id = @id;

-- name: GetSession :one
SELECT id, fund_id, status, threshold, created_by, expires_at, created_at FROM keygen_sessions WHERE id = @id;

-- name: GetLiveSessionByFund :one
SELECT id, fund_id, status, threshold, created_by, expires_at, created_at
FROM keygen_sessions
WHERE fund_id = @fund_id AND status IN ('round1', 'round2', 'finalizing', 'registering_wallet');

-- name: ListParticipants :many
SELECT member_id, frost_identifier, round1_package, transport_public_key,
       (round1_at IS NOT NULL)::boolean AS round1_submitted,
       (round2_at IS NOT NULL)::boolean AS round2_submitted,
       (finalized_at IS NOT NULL)::boolean AS finalized
FROM keygen_participants
WHERE session_id = @session_id
ORDER BY frost_identifier;

-- name: ListReceivedPackages :many
SELECT p.sender_member_id, p.recipient_member_id, p.encrypted_package
FROM keygen_round2_packages p
JOIN keygen_participants s ON s.session_id = p.session_id AND s.member_id = p.sender_member_id
WHERE p.session_id = @session_id AND p.recipient_member_id = @recipient_member_id
ORDER BY s.frost_identifier;

-- name: SubmitRound1 :execrows
UPDATE keygen_participants
SET round1_package = @round1_package, transport_public_key = @transport_public_key, round1_at = now()
WHERE session_id = @session_id AND member_id = @member_id AND round1_at IS NULL;

-- name: MarkRound2 :execrows
UPDATE keygen_participants SET round2_at = now()
WHERE session_id = @session_id AND member_id = @member_id AND round2_at IS NULL;

-- name: InsertRound2Packages :exec
INSERT INTO keygen_round2_packages (session_id, sender_member_id, recipient_member_id, encrypted_package)
SELECT @session_id, @sender_member_id, r.recipient, k.package
FROM unnest(@recipients::uuid[]) WITH ORDINALITY AS r(recipient, position)
JOIN unnest(@packages::bytea[]) WITH ORDINALITY AS k(package, position) USING (position);

-- name: SubmitFinalize :execrows
UPDATE keygen_participants
SET group_public_package = @group_public_package, finalized_at = now()
WHERE session_id = @session_id AND member_id = @member_id AND finalized_at IS NULL;

-- name: GetAgreedGroupPackage :one
SELECT group_public_package FROM keygen_participants
WHERE session_id = @session_id AND group_public_package IS NOT NULL
LIMIT 1;

-- Переход допустим только из ожидаемого статуса: гонка двух переходов даёт один.
-- name: SetSessionStatus :execrows
UPDATE keygen_sessions
SET status = @status, group_public_package = COALESCE(sqlc.narg(group_public_package), group_public_package), updated_at = now()
WHERE id = @id AND status = @from_status;

-- name: GetSessionGroupPackage :one
SELECT group_public_package FROM keygen_sessions WHERE id = @id;

-- name: ListDueSessions :many
SELECT id, fund_id FROM keygen_sessions
WHERE status IN ('round1', 'round2', 'finalizing') AND expires_at <= @now
ORDER BY expires_at
LIMIT @page_size;

-- name: ListRegisteringSessions :many
SELECT id, fund_id FROM keygen_sessions WHERE status = 'registering_wallet' ORDER BY created_at LIMIT @page_size;

-- name: IsLiveParticipant :one
SELECT EXISTS (
    SELECT 1
    FROM keygen_participants p JOIN keygen_sessions s ON s.id = p.session_id
    WHERE p.member_id = @member_id AND s.status IN ('round1', 'round2', 'finalizing', 'registering_wallet')
);
