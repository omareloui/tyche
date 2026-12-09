-- name: GetWishlistItems :many
SELECT
    sqlc.embed(w),
    sqlc.embed(c)
FROM wishlist_items AS w
LEFT JOIN currencies AS c ON c.id = w.currency_id
ORDER BY w.created_at DESC;

-- name: GetWishlistItem :one
SELECT
    sqlc.embed(w),
    sqlc.embed(c)
FROM wishlist_items AS w
LEFT JOIN currencies AS c ON c.id = w.currency_id
WHERE w.id = sqlc.arg(id);

-- name: CreateWishlistItem :exec
INSERT INTO wishlist_items (
    id,
    name,
    price,
    currency_id,
    installments,
    installment_amount,
    installment_plan,
    url,
    note,
    cooling_days,
    created_at
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(name),
    sqlc.arg(price),
    sqlc.arg(currency_id),
    sqlc.arg(installments),
    sqlc.arg(installment_amount),
    sqlc.arg(installment_plan),
    sqlc.arg(url),
    sqlc.arg(note),
    sqlc.arg(cooling_days),
    sqlc.arg(created_at)
);

-- name: UpdateWishlistItem :exec
UPDATE wishlist_items
SET
    name = sqlc.arg(name),
    price = sqlc.arg(price),
    currency_id = sqlc.arg(currency_id),
    installments = sqlc.arg(installments),
    installment_amount = sqlc.arg(installment_amount),
    installment_plan = sqlc.arg(installment_plan),
    url = sqlc.arg(url),
    note = sqlc.arg(note),
    cooling_days = sqlc.arg(cooling_days)
WHERE id = sqlc.arg(id);

-- name: GetWishlistItemByGoal :one
SELECT
    sqlc.embed(w),
    sqlc.embed(c)
FROM wishlist_items AS w
LEFT JOIN currencies AS c ON c.id = w.currency_id
WHERE w.goal_id = sqlc.arg(goal_id);

-- Back to waiting, it's no longer saved for.
-- name: SetWishlistItemStatus :exec
UPDATE wishlist_items
SET
    status = sqlc.arg(status),
    transaction_id = sqlc.arg(transaction_id),
    decided_at = CASE WHEN sqlc.arg(status) = 0 THEN NULL ELSE DATETIME('now') END,
    goal_id = CASE WHEN sqlc.arg(status) = 0 THEN NULL ELSE goal_id END,
    -- Deciding it (or putting it back) ends its hold.
    hold_until = NULL,
    hold_goal_id = NULL,
    hold_goal_event = 0,
    hold_remind = 0
WHERE id = sqlc.arg(id);

-- name: LinkWishlistItemToGoal :exec
UPDATE wishlist_items
SET
    status = 3, -- models.WishlistSaving
    goal_id = sqlc.arg(goal_id),
    transaction_id = NULL,
    hold_until = NULL,
    hold_goal_id = NULL,
    hold_goal_event = 0,
    hold_remind = 0,
    decided_at = DATETIME('now')
WHERE id = sqlc.arg(id);

-- Decides the wish the goal saves for, if any, as the goal is bought (with
-- the transaction), bought undone or deleted.
-- name: SetWishlistItemStatusByGoal :exec
UPDATE wishlist_items
SET
    status = sqlc.arg(status),
    transaction_id = sqlc.arg(transaction_id),
    decided_at = DATETIME('now')
WHERE goal_id = sqlc.arg(goal_id);

-- name: DeleteWishlistItem :exec
DELETE FROM wishlist_items
WHERE id = sqlc.arg(id);

-- The wishes bought in the transactions.
-- name: GetWishlistItemsOfTxs :many
SELECT
    sqlc.embed(w),
    sqlc.embed(c)
FROM wishlist_items AS w
LEFT JOIN currencies AS c ON c.id = w.currency_id
WHERE w.transaction_id IN (sqlc.slice(ids))
ORDER BY w.decided_at, w.created_at;

-- A waiting wish bought in an existing transaction.
-- name: LinkWishlistItemToTx :execrows
UPDATE wishlist_items
SET
    status = 1, -- models.WishlistBought
    transaction_id = sqlc.arg(transaction_id),
    goal_id = NULL,
    hold_until = NULL,
    hold_goal_id = NULL,
    hold_goal_event = 0,
    hold_remind = 0,
    decided_at = DATETIME('now')
WHERE id = sqlc.arg(id) AND status = 0;

-- A wish bought in the transaction back to waiting.
-- name: UnlinkWishlistItemFromTx :execrows
UPDATE wishlist_items
SET
    status = 0, -- models.WishlistWaiting
    transaction_id = NULL,
    decided_at = NULL
WHERE id = sqlc.arg(id) AND transaction_id = sqlc.arg(transaction_id);

-- name: SetWishlistItemNote :exec
UPDATE wishlist_items
SET note = sqlc.arg(note)
WHERE id = sqlc.arg(id);

-- name: SetWishlistItemHold :exec
UPDATE wishlist_items
SET
    hold_until = sqlc.narg(hold_until),
    hold_goal_id = sqlc.narg(hold_goal_id),
    hold_goal_event = sqlc.arg(hold_goal_event),
    hold_remind = sqlc.arg(hold_remind)
WHERE id = sqlc.arg(id) AND status = 0;

-- name: ClearWishlistItemHold :exec
UPDATE wishlist_items
SET
    hold_until = NULL,
    hold_goal_id = NULL,
    hold_goal_event = 0,
    hold_remind = 0
WHERE id = sqlc.arg(id);

-- The waiting wishes on hold to remind of once it's over.
-- name: ListHeldWishesToRemind :many
SELECT
    sqlc.embed(w),
    sqlc.embed(c)
FROM wishlist_items AS w
LEFT JOIN currencies AS c ON c.id = w.currency_id
WHERE w.status = 0
    AND w.hold_remind
    AND (w.hold_until IS NOT NULL OR w.hold_goal_event > 0)
ORDER BY w.created_at;
