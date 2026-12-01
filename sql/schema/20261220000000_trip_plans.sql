-- +goose Up
-- +goose StatementBegin
-- Trip plans (the trip planner tool): what a trip would cost, line by line,
-- before going. plan holds the rest (models.TripDetails as JSON: origin,
-- travelers, stops, lines, the last estimate). Once planned, a trip makes a
-- tag (tag_id) budgeted at its total, and a goal saving for it (goal_id).
CREATE TABLE trip_plans (
    id VARCHAR UNIQUE NOT NULL PRIMARY KEY,
    name VARCHAR NOT NULL,
    starts_on DATE NOT NULL,
    ends_on DATE NOT NULL,
    currency_id VARCHAR NOT NULL REFERENCES currencies (id),
    tag_id VARCHAR REFERENCES tags (id) ON DELETE SET NULL,
    goal_id VARCHAR REFERENCES goals (id) ON DELETE SET NULL,
    plan JSON NOT NULL DEFAULT '{}',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX trip_plans_tag ON trip_plans (tag_id) WHERE tag_id IS NOT NULL;
CREATE INDEX trip_plans_goal ON trip_plans (goal_id) WHERE goal_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE trip_plans;
-- +goose StatementEnd
