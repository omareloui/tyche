-- +goose Up
-- rating is an item's 1 to 5 stars at a merchant (apart from the
-- merchant's own rating), NULL when unrated.
ALTER TABLE counterparty_items ADD COLUMN rating INTEGER CHECK (rating BETWEEN 1 AND 5);
-- note is free text (Markdown) about an item.
ALTER TABLE items ADD COLUMN note TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE items DROP COLUMN note;
ALTER TABLE counterparty_items DROP COLUMN rating;
