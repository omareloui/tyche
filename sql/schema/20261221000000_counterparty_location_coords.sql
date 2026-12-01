-- +goose Up
-- +goose StatementBegin
-- A branch's coordinates, read from its maps link; NULL when unknown.
ALTER TABLE counterparty_locations ADD COLUMN lat REAL;
ALTER TABLE counterparty_locations ADD COLUMN lng REAL;
-- geo_url is what the coordinates were looked up from (the maps link, else
-- "addr:" and the address): a location differing from it is looked up
-- (again), an equal one with NULL coordinates couldn't be placed and isn't
-- retried.
ALTER TABLE counterparty_locations ADD COLUMN geo_url VARCHAR NOT NULL DEFAULT '';
-- geo_source is where lat/lng come from: 'link' (read from the maps link),
-- 'geocode' (the address or place name looked up, approximate) or 'manual'
-- (placed by the user); '' when unplaced.
ALTER TABLE counterparty_locations ADD COLUMN geo_source VARCHAR NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE counterparty_locations DROP COLUMN geo_source;
ALTER TABLE counterparty_locations DROP COLUMN geo_url;
ALTER TABLE counterparty_locations DROP COLUMN lng;
ALTER TABLE counterparty_locations DROP COLUMN lat;
-- +goose StatementEnd
