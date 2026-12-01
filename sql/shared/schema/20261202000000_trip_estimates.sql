-- +goose Up
-- +goose StatementBegin
-- Gemini's trip estimates (tripguess), by the trip (places, days, travelers,
-- style) and the month, so asking again is free. No tenant: only the trip's
-- places and the prices.
CREATE TABLE trip_estimates_cache (
    key VARCHAR PRIMARY KEY,
    estimate TEXT NOT NULL,
    model VARCHAR NOT NULL,
    created_at DATETIME NOT NULL
) WITHOUT ROWID;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE trip_estimates_cache;
-- +goose StatementEnd
