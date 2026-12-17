-- Адрес выплаты участника: повторная запись заменяет прежний адрес.
-- name: UpsertPayoutAddress :exec
INSERT INTO member_payout_addresses (member_id, fund_id, address)
VALUES (@member_id, @fund_id, @address)
ON CONFLICT (member_id) DO UPDATE SET address = EXCLUDED.address, updated_at = now();

-- name: GetPayoutAddress :one
SELECT address FROM member_payout_addresses WHERE member_id = @member_id;

-- name: ListPayoutAddresses :many
SELECT member_id, address FROM member_payout_addresses WHERE fund_id = @fund_id;

-- Отметка о неудавшемся плановом закрытии. Строка возвращается, только если отметка новая или дата окончания
-- изменилась: в остальных случаях аудит уже записан.
-- name: NoteClosingBlocked :one
INSERT INTO fund_closing_blocks (fund_id, ends_at, blockers)
VALUES (@fund_id, @ends_at, @blockers::text[])
ON CONFLICT (fund_id) DO UPDATE SET ends_at = EXCLUDED.ends_at, blockers = EXCLUDED.blockers, noted_at = now()
WHERE fund_closing_blocks.ends_at <> EXCLUDED.ends_at
RETURNING fund_id;

-- Отметка уже есть для этой даты окончания: аудит записан, блокировка фонда для повтора не нужна.
-- name: IsClosingBlockNoted :one
SELECT EXISTS (SELECT 1 FROM fund_closing_blocks WHERE fund_id = @fund_id AND ends_at = @ends_at) AS noted;

-- name: MarkScheduledClosing :exec
INSERT INTO scheduled_closings (fund_id) VALUES (@fund_id) ON CONFLICT (fund_id) DO NOTHING;

-- name: ForgetScheduledClosing :exec
DELETE FROM scheduled_closings WHERE fund_id = @fund_id;

-- name: ListScheduledClosings :many
SELECT fund_id FROM scheduled_closings WHERE fund_id > @after_id ORDER BY fund_id LIMIT @page_size;
