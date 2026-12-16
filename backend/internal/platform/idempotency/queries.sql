-- name: LockKey :exec
SELECT pg_advisory_xact_lock(hashtextextended(@resource::text, 0));

-- name: GetKey :one
SELECT request_hash, status_code, response_body FROM idempotency_keys
WHERE user_id = @user_id AND operation = @operation AND key = @key;

-- name: SaveKey :exec
INSERT INTO idempotency_keys (user_id, operation, key, request_hash, status_code, response_body)
VALUES (@user_id, @operation, @key, @request_hash, @status_code, @response_body);
