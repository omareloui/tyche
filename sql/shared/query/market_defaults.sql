-- name: GetLatestMarketDefaults :one
SELECT defaults, model, created_at FROM market_defaults_cache
WHERE country = sqlc.arg(country) AND currency = sqlc.arg(currency)
ORDER BY created_at DESC
LIMIT 1;

-- name: SetMarketDefaults :exec
INSERT INTO market_defaults_cache (key, country, currency, defaults, model, created_at)
VALUES (sqlc.arg(key), sqlc.arg(country), sqlc.arg(currency), sqlc.arg(defaults), sqlc.arg(model), sqlc.arg(created_at))
ON CONFLICT (key) DO UPDATE SET defaults = excluded.defaults, model = excluded.model, created_at = excluded.created_at;
