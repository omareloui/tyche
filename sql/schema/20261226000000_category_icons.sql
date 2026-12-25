-- +goose Up
-- +goose StatementBegin
-- icon is a slug of models.CategoryIcons, '' for none (the tag). Existing
-- categories get one guessed from their name by migration_category_icons.go.
ALTER TABLE categories ADD COLUMN icon VARCHAR NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE categories DROP COLUMN icon;
-- +goose StatementEnd
