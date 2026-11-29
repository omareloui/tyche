-- +goose Up
-- +goose StatementBegin
-- A sub transaction is part of an expense's lines moved out of it (e.g. the
-- electronics of a supermarket receipt), with its own category,
-- counterparty, tags...: analyses count it on its own and the parent net of
-- its subs. It never moves a balance (its parent did) and mirrors the
-- parent's account and dates; deleting the parent deletes its subs.
ALTER TABLE transactions ADD COLUMN parent_id VARCHAR REFERENCES transactions (id) ON DELETE CASCADE;
CREATE INDEX transactions_parent_id ON transactions (parent_id);
-- The parent's line a moved part of a line, or a rated charge's share, came
-- from, so moving it back merges into it (no FK: lines get rewritten).
ALTER TABLE transaction_items ADD COLUMN origin_id VARCHAR;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE transaction_items DROP COLUMN origin_id;
DROP INDEX transactions_parent_id;
ALTER TABLE transactions DROP COLUMN parent_id;
-- +goose StatementEnd
