-- +goose Up
-- +goose StatementBegin
-- Gemini's market numbers for the big purchase tools (marketguess), by the
-- country, its currency and the month, so asking again is free. No tenant:
-- only public prices and rates.
CREATE TABLE market_defaults_cache (
    key VARCHAR PRIMARY KEY,
    country VARCHAR NOT NULL,
    currency VARCHAR NOT NULL,
    defaults TEXT NOT NULL,
    model VARCHAR NOT NULL,
    created_at DATETIME NOT NULL
) WITHOUT ROWID;
CREATE INDEX market_defaults_cache_country ON market_defaults_cache (country, currency, created_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE market_defaults_cache;
-- +goose StatementEnd
