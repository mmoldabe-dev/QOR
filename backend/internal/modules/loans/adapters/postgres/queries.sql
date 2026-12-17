-- Заём по заявке один: повтор подтверждения ничего не вставляет и не возвращает строк.
-- name: InsertLoan :one
INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat, due_at)
VALUES (@fund_id, @proposal_id, @borrower_member_id, @principal_zat, sqlc.narg(due_at))
ON CONFLICT (proposal_id) DO NOTHING
RETURNING id;

-- name: GetLoan :one
SELECT * FROM loans WHERE id = @id;

-- name: ListLoans :many
SELECT * FROM loans
WHERE fund_id = @fund_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: ListLoanIDsByProposals :many
SELECT proposal_id, id FROM loans WHERE proposal_id = ANY(@proposal_ids::uuid[]);

-- Статус и остаток меняются одним оператором: CHECK таблицы не даёт им разойтись.
-- name: AddRepaid :one
UPDATE loans
SET repaid_zat = repaid_zat + @amount_zat,
    status = CASE WHEN repaid_zat + @amount_zat = principal_zat THEN 'repaid' ELSE status END
WHERE id = @id AND status = 'active'
RETURNING *;

-- Списывается весь остаток: сумма и статус меняются вместе, повторно активный заём не списать.
-- name: WriteOffLoan :one
UPDATE loans
SET written_off_zat = principal_zat - repaid_zat, status = 'written_off', writeoff_proposal_id = @proposal_id
WHERE id = @id AND status = 'active'
RETURNING *;

-- name: InsertRepayment :one
INSERT INTO loan_repayments (loan_id, fund_id, txid, output_index, amount_zat, recorded_by_member_id)
VALUES (@loan_id, @fund_id, @txid, @output_index, @amount_zat, @recorded_by_member_id)
RETURNING *;

-- name: SumAttributedToDeposit :one
SELECT COALESCE(SUM(amount_zat), 0)::bigint AS total FROM loan_repayments
WHERE fund_id = @fund_id AND txid = @txid AND output_index = @output_index;

-- name: ListRepayments :many
SELECT * FROM loan_repayments
WHERE loan_id = @loan_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- Активные займы фонда со сроком возврата в [from, to).
-- name: ListDueLoans :many
SELECT id, borrower_member_id, due_at, (principal_zat - repaid_zat - written_off_zat)::bigint AS outstanding_zat
FROM loans
WHERE fund_id = @fund_id AND status = 'active' AND due_at >= @from_at AND due_at < @to_at
ORDER BY due_at, id;

-- name: InsertGuarantee :one
INSERT INTO loan_guarantees (loan_id, fund_id, guarantor_member_id, amount_zat)
VALUES (@loan_id, @fund_id, @guarantor_member_id, @amount_zat)
RETURNING *;

-- name: ListGuarantees :many
SELECT * FROM loan_guarantees
WHERE loan_id = @loan_id
  AND (sqlc.narg(after_created_at)::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- Активные гарантии займа в порядке выдачи: в нём они покрывают потерю.
-- name: ListActiveGuarantees :many
SELECT * FROM loan_guarantees WHERE loan_id = @loan_id AND status = 'active' ORDER BY created_at, id;

-- name: SumActiveGuarantees :one
SELECT COALESCE(SUM(amount_zat), 0)::bigint AS total FROM loan_guarantees WHERE loan_id = @loan_id AND status = 'active';

-- name: SumPledgedByMember :one
SELECT COALESCE(SUM(amount_zat), 0)::bigint AS total FROM loan_guarantees
WHERE fund_id = @fund_id AND guarantor_member_id = @member_id AND status = 'active';

-- name: CloseGuarantee :execrows
UPDATE loan_guarantees SET status = @status, covered_zat = @covered_zat, closed_at = now()
WHERE id = @id AND status = 'active';

-- Составляющие чистого вклада: выданные заёмщикам суммы, покрытие, оплаченное гарантами, и покрытие,
-- полученное заёмщиками по их займам.
-- name: SumBorrowedByMember :many
SELECT borrower_member_id AS member_id, SUM(principal_zat)::bigint AS total
FROM loans WHERE fund_id = @fund_id
GROUP BY borrower_member_id;

-- name: SumCoverPaidByMember :many
SELECT guarantor_member_id AS member_id, SUM(covered_zat)::bigint AS total
FROM loan_guarantees WHERE fund_id = @fund_id AND covered_zat > 0
GROUP BY guarantor_member_id;

-- name: SumCoverReceivedByMember :many
SELECT l.borrower_member_id AS member_id, SUM(g.covered_zat)::bigint AS total
FROM loan_guarantees g JOIN loans l ON l.id = g.loan_id
WHERE g.fund_id = @fund_id AND g.covered_zat > 0
GROUP BY l.borrower_member_id;

-- Закрытию фонда мешает любой активный заём: остаток долга положителен ровно у активных (CHECK таблицы).
-- name: HasActiveLoans :one
SELECT EXISTS (SELECT 1 FROM loans WHERE fund_id = @fund_id AND status = 'active') AS active;

-- name: HasActiveGuarantees :one
SELECT EXISTS (SELECT 1 FROM loan_guarantees WHERE fund_id = @fund_id AND status = 'active') AS active;
