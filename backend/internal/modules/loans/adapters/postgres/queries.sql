-- Заём по заявке один: повтор подтверждения ничего не вставляет и не возвращает строк.
-- name: InsertLoan :one
INSERT INTO loans (fund_id, proposal_id, borrower_member_id, principal_zat)
VALUES (@fund_id, @proposal_id, @borrower_member_id, @principal_zat)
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
WHERE id = @id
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
