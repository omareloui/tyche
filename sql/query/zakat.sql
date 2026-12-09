-- name: GetZakatSettings :one
SELECT * FROM zakat_settings WHERE id = 1;

-- name: SaveZakatSettings :exec
INSERT INTO zakat_settings (id, nisab_basis, hawl_month, hawl_day, category_id, prefs)
VALUES (1, sqlc.arg(nisab_basis), sqlc.arg(hawl_month), sqlc.arg(hawl_day), sqlc.narg(category_id), sqlc.arg(prefs))
ON CONFLICT (id) DO UPDATE SET
    nisab_basis = excluded.nisab_basis,
    hawl_month = excluded.hawl_month,
    hawl_day = excluded.hawl_day,
    category_id = excluded.category_id,
    prefs = excluded.prefs,
    updated_at = CURRENT_TIMESTAMP;

-- name: GetZakatYears :many
-- The locked years, oldest first.
SELECT sqlc.embed(y), sqlc.embed(cur)
FROM zakat_years AS y
JOIN currencies AS cur ON cur.id = y.currency_id
ORDER BY y.due_on;

-- name: CreateZakatYear :exec
INSERT INTO zakat_years (id, hijri_year, due_on, currency_id, wealth, nisab, due, lines)
VALUES (
    sqlc.arg(id), sqlc.arg(hijri_year), sqlc.arg(due_on), sqlc.arg(currency_id),
    sqlc.arg(wealth), sqlc.arg(nisab), sqlc.arg(due), sqlc.arg(lines)
);

-- name: DeleteZakatYear :exec
DELETE FROM zakat_years WHERE id = sqlc.arg(id);

-- name: GetZakatPaid :many
-- Zakat paid per account currency: the category's fulfilled expenses (net of
-- their reimbursements and sub transactions) dated from from_date on.
SELECT
    sqlc.embed(cur),
    CAST(TOTAL(
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        )
    ) AS FLOAT) AS total
FROM transactions AS t
JOIN accounts AS a ON a.id = t.account_id
JOIN currencies AS cur ON cur.id = a.currency_id
WHERE
    t.kind = 1
    AND t.category_id = sqlc.arg(category_id)
    AND t.fulfilled_at IS NOT NULL
    AND t.parent_id IS NULL
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
GROUP BY cur.id;

-- name: GetZakatReceivables :many
-- Money others owe the user per account currency: the paybacks still pending
-- (scheduled incomes reimbursing an expense).
SELECT sqlc.embed(cur), CAST(TOTAL(t.amount) AS FLOAT) AS total, COUNT(*) AS n
FROM transactions AS t
JOIN accounts AS a ON a.id = t.account_id
JOIN currencies AS cur ON cur.id = a.currency_id
WHERE
    t.reimburses_id IS NOT NULL
    AND t.fulfilled_at IS NULL
    AND t.parent_id IS NULL
    AND a.deleted_at IS NULL
GROUP BY cur.id;

-- name: GetZakatLoanDue :many
-- The loan payments (of goals bought with a loan) not paid yet and scheduled
-- before to_date, per account currency.
SELECT sqlc.embed(cur), CAST(TOTAL(t.amount) AS FLOAT) AS total, COUNT(*) AS n
FROM transactions AS t
JOIN accounts AS a ON a.id = t.account_id
JOIN currencies AS cur ON cur.id = a.currency_id
WHERE
    t.loan_goal_id IS NOT NULL
    AND t.fulfilled_at IS NULL
    AND t.parent_id IS NULL
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY cur.id;
