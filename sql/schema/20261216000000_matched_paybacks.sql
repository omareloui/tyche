-- +goose Up
-- +goose StatementBegin
-- matched_payback is, on an income matched to the paybacks scheduled for an
-- expense (bought for someone, a split bill's shares), what it took of them
-- (JSON models.MatchedPayback), so unlinking it schedules them again.
ALTER TABLE transactions ADD COLUMN matched_payback TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE transactions DROP COLUMN matched_payback;
-- +goose StatementEnd
