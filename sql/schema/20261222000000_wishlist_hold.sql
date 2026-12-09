-- +goose Up
-- +goose StatementBegin
-- A waiting wish put on hold until a day (hold_until) or until a goal's
-- milestone (hold_goal_id, hold_goal_event: 1 saved, 2 done; models.WishHoldEvent),
-- reminded of once over when hold_remind.
ALTER TABLE wishlist_items ADD COLUMN hold_until DATE;
ALTER TABLE wishlist_items ADD COLUMN hold_goal_id VARCHAR REFERENCES goals (id) ON DELETE SET NULL;
ALTER TABLE wishlist_items ADD COLUMN hold_goal_event INT NOT NULL DEFAULT 0;
ALTER TABLE wishlist_items ADD COLUMN hold_remind BOOLEAN NOT NULL DEFAULT 0;
CREATE INDEX wishlist_items_hold_goal ON wishlist_items (hold_goal_id) WHERE hold_goal_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX wishlist_items_hold_goal;
ALTER TABLE wishlist_items DROP COLUMN hold_remind;
ALTER TABLE wishlist_items DROP COLUMN hold_goal_event;
ALTER TABLE wishlist_items DROP COLUMN hold_goal_id;
ALTER TABLE wishlist_items DROP COLUMN hold_until;
-- +goose StatementEnd
