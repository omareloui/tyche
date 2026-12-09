-- +goose Up
-- +goose StatementBegin
-- Parcels the user tracks: a carrier (parceltrack's scraper key) and its
-- tracking number, a label, and the transaction they were bought in. Their
-- tracking lives in the shared database's parcels.
CREATE TABLE shipments (
    id VARCHAR UNIQUE NOT NULL PRIMARY KEY,
    carrier VARCHAR NOT NULL,
    number VARCHAR NOT NULL,
    label VARCHAR NOT NULL DEFAULT '',
    transaction_id VARCHAR REFERENCES transactions (id) ON DELETE SET NULL,
    archived_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (carrier, number)
);
CREATE INDEX shipments_transaction ON shipments (transaction_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE shipments;
-- +goose StatementEnd
