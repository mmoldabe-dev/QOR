-- name: CreateUser :one
INSERT INTO users (email, name, password_hash)
VALUES (@email, @name, @password_hash)
RETURNING id, email, name, password_hash;

-- name: GetUserByEmail :one
SELECT id, email, name, password_hash FROM users WHERE lower(email) = lower(@email::text);

-- name: CreateSession :exec
INSERT INTO sessions (user_id, token_hash, expires_at) VALUES (@user_id, @token_hash, @expires_at);

-- name: GetSessionUser :one
SELECT u.id, u.email, u.name
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now();

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= now();

-- name: HitRateLimit :one
INSERT INTO rate_limits (key, hits, window_start) VALUES (@key, 1, now())
ON CONFLICT (key) DO UPDATE SET
    hits = CASE WHEN rate_limits.window_start < now() - make_interval(secs => @window_seconds::float8)
                THEN 1 ELSE rate_limits.hits + 1 END,
    window_start = CASE WHEN rate_limits.window_start < now() - make_interval(secs => @window_seconds::float8)
                        THEN now() ELSE rate_limits.window_start END
RETURNING hits;

-- name: ResetRateLimit :exec
DELETE FROM rate_limits WHERE key = @key;
