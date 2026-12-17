-- name: InsertProposal :one
INSERT INTO proposals (fund_id, author_member_id, kind, amount_zat, max_fee_zat, recipient, purpose, expires_at,
                       pot_id, direction, source_pot_id, borrower_member_id, payee_member_id, loan_id, due_at)
VALUES (@fund_id, @author_member_id, @kind, @amount_zat, @max_fee_zat, @recipient, @purpose, @expires_at,
        sqlc.narg(pot_id), sqlc.narg(direction), sqlc.narg(source_pot_id), sqlc.narg(borrower_member_id), sqlc.narg(payee_member_id),
        sqlc.narg(loan_id), sqlc.narg(due_at))
RETURNING id;

-- Незавершённое голосование о списании долга по займу.
-- name: HasOpenLoanWriteoff :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE fund_id = @fund_id AND kind = 'loan_writeoff' AND loan_id = @loan_id AND status = 'voting'
) AS open;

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

-- Подтверждённые расходы, возмещения и займы по получателям за [from, to); время по последнему изменению статуса.
-- name: TopRecipientsBetween :many
SELECT recipient, SUM(amount_zat)::bigint AS total_zat, count(*)::int AS cnt
FROM proposals
WHERE fund_id = @fund_id AND status = 'confirmed' AND kind IN ('spend', 'reimbursement', 'loan')
  AND updated_at >= @from_at AND updated_at < @to_at
GROUP BY recipient
ORDER BY total_zat DESC, cnt DESC, recipient ASC
LIMIT @max_rows;

-- Сроки голосования открытых заявок фонда в [from_at, to_at) для календаря.
-- name: ListOpenDeadlines :many
SELECT id, purpose, expires_at FROM proposals
WHERE fund_id = @fund_id AND status IN ('voting', 'insufficient_funds')
  AND expires_at >= @from_at AND expires_at < @to_at
ORDER BY expires_at, id;

-- Выходы заявки kind=closing, в порядке индекса.
-- name: InsertProposalOutput :exec
INSERT INTO proposal_outputs (proposal_id, fund_id, idx, member_id, address, amount_zat)
VALUES (@proposal_id, @fund_id, @idx, @member_id, @address, @amount_zat);

-- name: ListProposalOutputs :many
SELECT proposal_id, member_id, address, amount_zat FROM proposal_outputs
WHERE proposal_id = ANY(@proposal_ids::uuid[])
ORDER BY proposal_id, idx;

-- Выплата при закрытии, которая ещё не завершилась: на голосовании, в ожидании денег или в подписи.
-- name: HasOpenClosingProposal :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE fund_id = @fund_id AND kind = 'closing'
      AND status IN ('voting', 'insufficient_funds', 'approved', 'signing', 'broadcast')
) AS open;

-- Заявки в полёте: деньги уже зарезервированы, подпись или отправка не завершены. Выплата при закрытии
-- не считается: для неё есть свой признак.
-- name: HasInFlightProposals :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE fund_id = @fund_id AND kind <> 'closing' AND status IN ('approved', 'signing', 'broadcast')
) AS in_flight;

-- Заявки, которые закрытие отменяет: голосование ещё идёт или заявка ждёт денег.
-- name: ListOpenProposalIDs :many
SELECT id FROM proposals
WHERE fund_id = @fund_id AND status IN ('voting', 'insufficient_funds')
ORDER BY created_at, id;

-- Заём в полёте: после подтверждения сетью он станет активным, поэтому закрытие фонда его ждёт.
-- name: HasInFlightLoanProposals :one
SELECT EXISTS (
    SELECT 1 FROM proposals
    WHERE fund_id = @fund_id AND kind = 'loan' AND status IN ('approved', 'signing', 'broadcast')
) AS in_flight;
