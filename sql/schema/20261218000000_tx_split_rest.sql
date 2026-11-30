-- +goose Up
-- +goose StatementBegin
-- An item shared by its units: a rest row puts its person (NULL = the user)
-- among the ones sharing equally the units nobody took (its units unused);
-- none = the user's alone. A person can have both an own units row and a
-- rest row.
ALTER TABLE transaction_item_shares ADD COLUMN rest BOOLEAN NOT NULL DEFAULT FALSE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM transaction_item_shares WHERE rest;
ALTER TABLE transaction_item_shares DROP COLUMN rest;
-- +goose StatementEnd
