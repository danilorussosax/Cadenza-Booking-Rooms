-- Contatori del rate limiting (rate_limit_buckets), come
-- backend/lib/pgRateLimitStore.js della 1.x: finestra fissa, un UPSERT
-- atomico per richiesta, orologio del database condiviso da tutti i processi.

-- name: RateLimitIncrement :one
-- Conta un colpo; a finestra scaduta riparte da 1 con una finestra nuova.
INSERT INTO rate_limit_buckets (key, hits, "resetAt")
VALUES (sqlc.arg(key), 1, clock_timestamp() + sqlc.arg(window_ms)::float8 * interval '1 millisecond')
ON CONFLICT (key) DO UPDATE SET
  hits = CASE WHEN rate_limit_buckets."resetAt" <= clock_timestamp() THEN 1 ELSE rate_limit_buckets.hits + 1 END,
  "resetAt" = CASE WHEN rate_limit_buckets."resetAt" <= clock_timestamp()
    THEN clock_timestamp() + sqlc.arg(window_ms)::float8 * interval '1 millisecond' ELSE rate_limit_buckets."resetAt" END
RETURNING hits, "resetAt";

-- name: RateLimitDecrement :exec
UPDATE rate_limit_buckets SET hits = GREATEST(hits - 1, 0) WHERE key = sqlc.arg(key);

-- name: RateLimitReset :exec
DELETE FROM rate_limit_buckets WHERE key = sqlc.arg(key);
