-- +goose Up
-- +goose StatementBegin
-- import_row is the file's row a transaction was imported from, as read
-- (JSON csvimport.RawRow: its line and its cells by column), shown on
-- hovering its "Imported" chip.
ALTER TABLE transactions ADD COLUMN import_row TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE transactions DROP COLUMN import_row;
-- +goose StatementEnd
