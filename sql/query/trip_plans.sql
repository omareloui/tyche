-- name: GetTripPlans :many
-- Every trip plan, by their first day (the repository puts the past ones
-- last).
SELECT * FROM trip_plans ORDER BY starts_on DESC;

-- name: GetTripPlan :one
SELECT * FROM trip_plans WHERE id = sqlc.arg(id);

-- name: GetTripPlanByTag :one
-- The latest plan of the tag.
SELECT * FROM trip_plans WHERE tag_id = sqlc.arg(tag_id) ORDER BY updated_at DESC LIMIT 1;

-- name: CreateTripPlan :exec
INSERT INTO trip_plans (id, name, starts_on, ends_on, currency_id, tag_id, goal_id, plan)
VALUES (
    sqlc.arg(id), sqlc.arg(name), sqlc.arg(starts_on), sqlc.arg(ends_on), sqlc.arg(currency_id),
    sqlc.narg(tag_id), sqlc.narg(goal_id), sqlc.arg(plan)
);

-- name: UpdateTripPlan :exec
UPDATE trip_plans SET
    name = sqlc.arg(name),
    starts_on = sqlc.arg(starts_on),
    ends_on = sqlc.arg(ends_on),
    currency_id = sqlc.arg(currency_id),
    tag_id = sqlc.narg(tag_id),
    goal_id = sqlc.narg(goal_id),
    plan = sqlc.arg(plan),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id);

-- name: DeleteTripPlan :exec
DELETE FROM trip_plans WHERE id = sqlc.arg(id);
