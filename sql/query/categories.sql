-- name: GetCategories :many
SELECT
    sqlc.embed(c),
    cur.id AS budget_currency_id,
    cur.string AS budget_currency_string,
    cur.symbol AS budget_currency_symbol,
    cur.in_grams AS budget_currency_in_grams
FROM categories AS c
LEFT JOIN currencies AS cur ON cur.id = c.budget_currency_id
ORDER BY c.created_at;

-- name: GetCategory :one
SELECT
    sqlc.embed(c),
    cur.id AS budget_currency_id,
    cur.string AS budget_currency_string,
    cur.symbol AS budget_currency_symbol,
    cur.in_grams AS budget_currency_in_grams
FROM categories AS c
LEFT JOIN currencies AS cur ON cur.id = c.budget_currency_id
WHERE c.id = sqlc.arg(id);

-- name: CreateCategory :exec
INSERT INTO categories (
    id,
    name,
    color,
    icon,
    kinds,
    budget_amount,
    budget_currency_id
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(name),
    sqlc.arg(color),
    sqlc.arg(icon),
    sqlc.arg(kinds),
    sqlc.arg(budget_amount),
    sqlc.arg(budget_currency_id)
);

-- name: UpdateCategory :exec
UPDATE categories
SET
    name = sqlc.arg(name),
    color = sqlc.arg(color),
    icon = sqlc.arg(icon),
    kinds = sqlc.arg(kinds),
    budget_amount = sqlc.arg(budget_amount),
    budget_currency_id = sqlc.arg(budget_currency_id)
WHERE id = sqlc.arg(id);

-- name: DeleteCategory :exec
DELETE FROM categories
WHERE id = sqlc.arg(id);

-- name: GetCategoryFlow :many
-- A category's fulfilled money since from_date, following the analysis rule
-- (expenses net of their reimbursements and sub transactions, refunds
-- subtracting, no reimbursements nor transfer pair legs; bought for someone
-- net of what they pay back), per day (scheduled_to's), counterparty and account currency.
SELECT
    CAST(SUBSTR(t.scheduled_to, 1, 10) AS TEXT) AS day,
    CAST(IFNULL(cp.id, '') AS TEXT) AS counterparty_id,
    CAST(IFNULL(cp.name, '') AS TEXT) AS counterparty_name,
    cp.icon AS counterparty_icon,
    cp.color AS counterparty_color,
    CAST(COALESCE(cp.is_merchant, FALSE) AS BOOLEAN) AS counterparty_is_merchant,
    sqlc.embed(cur),
    CAST(TOTAL(CASE t.kind
        WHEN 1 THEN t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        )
        WHEN 5 THEN -t.amount
        ELSE 0
    END) AS FLOAT) AS spent,
    CAST(TOTAL(IIF(t.kind = 2, t.amount, 0)) AS FLOAT) AS earned,
    CAST(COUNT(*) AS INTEGER) AS count
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
WHERE
    t.category_id = sqlc.arg(category_id)
    AND t.kind IN (1, 2, 5)
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
GROUP BY day, cp.id, cur.id
ORDER BY day;
