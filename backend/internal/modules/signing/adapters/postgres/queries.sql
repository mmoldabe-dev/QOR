-- name: InsertSession :one
-- Срок считается часами БД: решения о сроке принимаются только по ним.
INSERT INTO signing_sessions (fund_id, proposal_id, proposal_version, attempt, status, recipient, amount_zat, max_fee_zat, deadline, created_at, updated_at)
VALUES (@fund_id, @proposal_id, @proposal_version, @attempt, @status, @recipient, @amount_zat, @max_fee_zat,
        clock_timestamp() + make_interval(secs => @ttl_seconds::float8), @now, @now)
RETURNING id;

-- name: DBNow :one
SELECT clock_timestamp()::timestamptz AS now;

-- name: InsertSigner :exec
INSERT INTO signing_signers (session_id, member_id, commitment, commitment_at)
VALUES (@session_id, @member_id, sqlc.narg(commitment), sqlc.narg(commitment_at));

-- name: GetSession :one
SELECT * FROM signing_sessions WHERE id = @id;

-- name: GetSessionFund :one
SELECT fund_id FROM signing_sessions WHERE id = @id;

-- name: ListSigners :many
SELECT member_id, commitment, share FROM signing_signers WHERE session_id = @session_id ORDER BY member_id;

-- Commitment и доля принимаются один раз: повторная запись затрагивает 0 строк.
-- name: SetCommitment :execrows
UPDATE signing_signers SET commitment = @commitment, commitment_at = @at::timestamptz
WHERE session_id = @session_id AND member_id = @member_id AND commitment IS NULL;

-- name: SetShare :execrows
UPDATE signing_signers SET share = @share, share_at = @at::timestamptz
WHERE session_id = @session_id AND member_id = @member_id AND share IS NULL;

-- Commitment нельзя переносить между сессиями: повторное использование nonces раскрывает ключ.
-- name: CommitmentUsedElsewhere :one
SELECT EXISTS (
    SELECT 1 FROM signing_signers
    WHERE member_id = @member_id AND session_id <> @session_id AND commitment_digest = sha256(@commitment::bytea)
) AS used;

-- name: CountMissing :one
SELECT count(*) FILTER (WHERE commitment IS NULL)::int AS commitments, count(*) FILTER (WHERE share IS NULL)::int AS shares
FROM signing_signers WHERE session_id = @session_id;

-- Любое продвижение сессии снимает счётчик сбоев и отметку о ручном разборе.
-- name: MoveSession :execrows
UPDATE signing_sessions SET status = @to_status, failure_reason = sqlc.narg(failure_reason), updated_at = @now,
    retire_from = NULL, fail_count = 0, next_attempt_at = @now, attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status = ANY(@from_statuses::text[]);

-- Срок вышел: сессия закрывается для подписей сразу, отмена пакета и замена идут следом.
-- name: ExpireSession :execrows
UPDATE signing_sessions SET status = 'expired', failure_reason = 'deadline', retire_from = status, updated_at = @now,
    fail_count = 0, next_attempt_at = @now, attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status IN ('collecting_commitments', 'preparing_package', 'collecting_shares')
  AND deadline <= clock_timestamp();

-- name: FinishRetire :execrows
UPDATE signing_sessions SET retire_from = NULL, updated_at = @now,
    fail_count = 0, next_attempt_at = @now, attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status = 'expired' AND retire_from IS NOT NULL;

-- name: StorePackage :execrows
UPDATE signing_sessions SET
    status = 'collecting_shares', package_id = @package_id, package = @package, verification_payload = @verification_payload,
    fee_zat = @fee_zat, expiry_height = @expiry_height, updated_at = @now,
    fail_count = 0, next_attempt_at = @now, attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status = 'preparing_package';

-- name: StoreBroadcast :execrows
UPDATE signing_sessions SET status = 'broadcast', txid = @txid::text, broadcast_at = @now::timestamptz, updated_at = @now::timestamptz,
    fail_count = 0, next_attempt_at = @now::timestamptz, attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status = 'broadcasting';

-- name: SetOutcome :execrows
UPDATE signing_sessions SET outcome = @outcome::text, outcome_at = @now::timestamptz, updated_at = @now::timestamptz,
    attention_at = NULL, attention_reason = NULL
WHERE id = @id AND status = 'broadcast' AND outcome IS NULL;

-- name: TouchChecked :exec
UPDATE signing_sessions SET checked_at = clock_timestamp() WHERE id = @id;

-- name: FindSessionByTxid :one
SELECT id FROM signing_sessions WHERE fund_id = @fund_id AND txid = @txid::text;

-- Очередь идёт по времени следующей попытки: сессии с сбоями уходят в конец и не вытесняют здоровые.
-- name: ListPreparing :many
SELECT id, fund_id FROM signing_sessions
WHERE status = 'preparing_package' AND deadline > clock_timestamp() AND next_attempt_at <= clock_timestamp()
ORDER BY next_attempt_at, id
LIMIT @page_size;

-- name: ListBroadcasting :many
SELECT id, fund_id FROM signing_sessions
WHERE status = 'broadcasting' AND next_attempt_at <= clock_timestamp()
ORDER BY next_attempt_at, id
LIMIT @page_size;

-- Просроченные сессии и те, у которых отмена пакета начата, но не доведена.
-- name: ListExpired :many
SELECT id, fund_id FROM signing_sessions
WHERE next_attempt_at <= clock_timestamp()
  AND ((status IN ('collecting_commitments', 'preparing_package', 'collecting_shares') AND deadline <= clock_timestamp())
       OR retire_from IS NOT NULL)
ORDER BY next_attempt_at, id
LIMIT @page_size;

-- name: ListUnsettled :many
SELECT id, fund_id FROM signing_sessions
WHERE status = 'broadcast' AND outcome IS NULL AND next_attempt_at <= clock_timestamp()
  AND broadcast_at <= clock_timestamp() - make_interval(secs => @after_seconds::float8)
  AND (checked_at IS NULL OR checked_at <= clock_timestamp() - make_interval(secs => @after_seconds::float8))
ORDER BY next_attempt_at, id
LIMIT @page_size;

-- Сбой обработки: растущая пауза до следующей попытки. Отметка о ручном разборе ставится при
-- окончательной ошибке сразу, иначе после порога повторов.
-- name: LockAttention :one
SELECT attention_at FROM signing_sessions WHERE id = @id FOR UPDATE;

-- name: RecordFailure :one
UPDATE signing_sessions SET
    fail_count = fail_count + 1,
    next_attempt_at = clock_timestamp() + make_interval(secs => CASE WHEN sqlc.arg(escalate)::boolean THEN sqlc.arg(max_backoff_seconds)::float8
        ELSE LEAST(sqlc.arg(max_backoff_seconds)::float8, sqlc.arg(base_backoff_seconds)::float8 * power(2, fail_count)) END),
    attention_at = CASE WHEN attention_at IS NULL AND (sqlc.arg(escalate)::boolean OR fail_count + 1 >= sqlc.arg(threshold)::int)
        THEN clock_timestamp() ELSE attention_at END,
    attention_reason = CASE WHEN attention_at IS NULL AND (sqlc.arg(escalate)::boolean OR fail_count + 1 >= sqlc.arg(threshold)::int)
        THEN sqlc.arg(reason)::text ELSE attention_reason END,
    updated_at = clock_timestamp()
WHERE id = sqlc.arg(id)
RETURNING fail_count, attention_at;

-- name: CountStuck :one
SELECT count(*)::int FROM signing_sessions WHERE attention_at IS NOT NULL;

-- Последняя сессия каждой заявки: её видит интерфейс. Идентификатор сессии нужен только подписанту.
-- name: LatestSessions :many
SELECT DISTINCT ON (s.proposal_id) s.proposal_id, s.id, s.status, s.deadline, s.txid,
       EXISTS (SELECT 1 FROM signing_signers g WHERE g.session_id = s.id AND g.member_id = @member_id) AS is_signer
FROM signing_sessions s
WHERE s.proposal_id = ANY(@proposal_ids::uuid[])
ORDER BY s.proposal_id, s.attempt DESC;

-- Выходы сессии подписи с несколькими получателями.
-- name: InsertSessionOutput :exec
INSERT INTO signing_session_outputs (session_id, idx, member_id, address, amount_zat)
VALUES (@session_id, @idx, @member_id, @address, @amount_zat);

-- name: ListSessionOutputs :many
SELECT member_id, address, amount_zat FROM signing_session_outputs WHERE session_id = @session_id ORDER BY idx;
