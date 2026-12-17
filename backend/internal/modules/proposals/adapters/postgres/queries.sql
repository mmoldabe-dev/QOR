-- name: InsertProposal :one
INSERT INTO proposals (fund_id, author_member_id, kind, amount_zat, max_fee_zat, recipient, purpose, expires_at,
                       pot_id, direction, source_pot_id, borrower_member_id, payee_member_id)
VALUES (@fund_id, @author_member_id, @kind, @amount_zat, @max_fee_zat, @recipient, @purpose, @expires_at,
        sqlc.narg(pot_id), sqlc.narg(direction), sqlc.narg(source_pot_id), sqlc.narg(borrower_member_id), sqlc.narg(payee_member_id))
RETURNING id;

-- Незавершённые заявки, которые ссылаются на копилку: перенос в неё или резерв из неё.
-- name: HasOpenProposalsForPot :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE fund_id = @fund_id AND (pot_id = @pot_id OR source_pot_id = @pot_id)
      AND status IN ('voting', 'insufficient_funds', 'approved', 'signing', 'broadcast')
) AS open;

-- Заявка с подсчётом голосов текущей версии и голосом запрашивающего участника.
-- name: GetProposal :one
SELECT sqlc.embed(p), t.approvals::int AS approvals, t.rejections::int AS rejections, my.decision AS my_decision
FROM proposals p
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE v.decision = 'approve') AS approvals,
           count(*) FILTER (WHERE v.decision = 'reject') AS rejections
    FROM proposal_votes v WHERE v.proposal_id = p.id AND v.proposal_version = p.version
) t
LEFT JOIN proposal_votes my ON my.proposal_id = p.id AND my.proposal_version = p.version AND my.member_id = sqlc.narg(member_id)
WHERE p.id = @id;

-- name: ListProposals :many
SELECT sqlc.embed(p), t.approvals::int AS approvals, t.rejections::int AS rejections, my.decision AS my_decision
FROM proposals p
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE v.decision = 'approve') AS approvals,
           count(*) FILTER (WHERE v.decision = 'reject') AS rejections
    FROM proposal_votes v WHERE v.proposal_id = p.id AND v.proposal_version = p.version
) t
LEFT JOIN proposal_votes my ON my.proposal_id = p.id AND my.proposal_version = p.version AND my.member_id = sqlc.narg(member_id)
WHERE p.fund_id = @fund_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (p.created_at, p.id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY p.created_at DESC, p.id DESC
LIMIT @page_size;

-- name: SetProposalStatus :exec
UPDATE proposals SET status = @status, updated_at = now() WHERE id = @id;

-- Изменение условий: новая версия, голосование начинается заново.
-- name: UpdateProposalTerms :exec
UPDATE proposals SET
    version = version + 1, status = 'voting',
    amount_zat = @amount_zat, max_fee_zat = @max_fee_zat, recipient = @recipient, purpose = @purpose,
    updated_at = now()
WHERE id = @id;

-- name: InsertVote :exec
INSERT INTO proposal_votes (proposal_id, proposal_version, member_id, decision, commitment)
VALUES (@proposal_id, @proposal_version, @member_id, @decision, sqlc.narg(commitment));

-- name: ListDueProposals :many
SELECT id, fund_id FROM proposals
WHERE status IN ('voting', 'insufficient_funds') AND expires_at <= now()
ORDER BY expires_at, id
LIMIT @page_size;

-- name: ListFundsWithInsufficient :many
SELECT DISTINCT fund_id FROM proposals WHERE status = 'insufficient_funds' AND expires_at > now();

-- name: ListInsufficientProposals :many
SELECT id FROM proposals
WHERE fund_id = @fund_id AND status = 'insufficient_funds' AND expires_at > now()
ORDER BY created_at, id;

-- name: GetProposalFund :one
SELECT fund_id FROM proposals WHERE id = @id;

-- Голоса за текущей версии: из них складывается набор подписантов сессии подписи.
-- name: ListApprovals :many
SELECT member_id, commitment FROM proposal_votes
WHERE proposal_id = @proposal_id AND proposal_version = @proposal_version AND decision = 'approve'
ORDER BY created_at, id;

-- Повторное использование commitment участником в любом голосе, любой заявки и версии.
-- name: CommitmentVoted :one
SELECT EXISTS (
    SELECT 1 FROM proposal_votes WHERE member_id = @member_id AND commitment_digest = sha256(@commitment::bytea)
) AS used;
