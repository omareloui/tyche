-- name: GetTripEstimate :one
SELECT estimate, model, created_at FROM trip_estimates_cache WHERE key = sqlc.arg(key);

-- name: SetTripEstimate :exec
INSERT INTO trip_estimates_cache (key, estimate, model, created_at)
VALUES (sqlc.arg(key), sqlc.arg(estimate), sqlc.arg(model), sqlc.arg(created_at))
ON CONFLICT (key) DO UPDATE SET estimate = excluded.estimate, model = excluded.model, created_at = excluded.created_at;
