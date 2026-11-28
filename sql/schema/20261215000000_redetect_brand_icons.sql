-- +goose Up
-- +goose StatementBegin
-- New brand icons (web/brand-icons): merchants found without one get
-- detected again, GetCounterparties backfilling the NULL icons (their color
-- kept when still none matches).
UPDATE counterparties SET icon = NULL WHERE is_merchant AND icon = '';
-- +goose StatementEnd

-- +goose Down
SELECT 1;
