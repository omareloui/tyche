-- +goose Up
-- +goose StatementBegin
-- sms_balance_sync sets an account's balance to the available balance (or
-- limit) its bank sms states, with a balance correction.
ALTER TABLE user ADD COLUMN sms_balance_sync BOOLEAN NOT NULL DEFAULT FALSE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE user DROP COLUMN sms_balance_sync;
-- +goose StatementEnd
