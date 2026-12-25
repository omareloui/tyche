-- name: GetSubTransactionsOfMany :many
-- The sub transactions of the parents ids (a JSON array), in the order they
-- were made.
SELECT
    sqlc.embed(t),
    sqlc.embed(a),
    sqlc.embed(c),
    ak.enum AS account_kind_enum,
    cp.name AS counterparty_name,
    cp.icon AS counterparty_icon,
    cp.color AS counterparty_color,
    CAST(COALESCE(cp.is_merchant, FALSE) AS BOOLEAN) AS counterparty_is_merchant,
    ta.id AS to_account_id,
    ta.name AS to_account_name,
    ta.kind_id AS to_account_kind_id,
    tak.enum AS to_account_kind_enum,
    ta.amount AS to_account_amount,
    ta.currency_id AS to_account_currency_id,
    ta.counterparty_id AS to_account_counterparty_id,
    ta.card_number AS to_account_card_number,
    ta.card_limit AS to_account_card_limit,
    ta.name_on_card AS to_account_name_on_card,
    ta.iban AS to_account_iban,
    ta.note AS to_account_note,
    ta.is_archived AS to_account_is_archived,
    ta.exclude_from_balance AS to_account_exclude_from_balance,
    ta.expiration_date AS to_account_expiration_date,
    ta.created_at AS to_account_created_at,
    ta.deleted_at AS to_account_deleted_at,
    tc.string AS to_account_currency_string,
    tc.symbol AS to_account_currency_symbol,
    tc.in_grams AS to_account_currency_in_grams,
    cat.id AS category_id,
    cat.name AS category_name,
    cat.color AS category_color,
    cat.icon AS category_icon,
    cat.budget_amount AS category_budget_amount,
    cat.budget_currency_id AS category_budget_currency_id,
    cat.created_at AS category_created_at,
    g.id AS goal_id,
    g.name AS goal_name,
    g.price AS goal_price,
    g.currency_id AS goal_currency_id,
    g.fulfilled_at AS goal_fulfilled_at,
    gc.string AS goal_currency_string,
    gc.symbol AS goal_currency_symbol,
    gc.in_grams AS goal_currency_in_grams,
    CAST(COALESCE((
        SELECT sm.body FROM sms_messages AS sm WHERE sm.transaction_id = t.id LIMIT 1
    ), '') AS TEXT) AS sms_body,
    CAST(COALESCE((
        SELECT qa.text FROM quick_adds AS qa WHERE qa.id = t.quick_add_id
    ), '') AS TEXT) AS quick_add_text,
    CAST((
        SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
    ) AS FLOAT) AS reimbursed,
    CAST((
        SELECT COUNT(*) FROM transactions AS st WHERE st.parent_id = t.id
    ) AS INTEGER) AS subs_count,
    CAST((
        SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
    ) AS FLOAT) AS subs_total
FROM transactions AS t
LEFT JOIN accounts AS a ON t.account_id = a.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
LEFT JOIN currencies AS c ON a.currency_id = c.id
LEFT JOIN account_kinds AS ak ON a.kind_id = ak.id
LEFT JOIN accounts AS ta ON t.to_account_id = ta.id
LEFT JOIN account_kinds AS tak ON ta.kind_id = tak.id
LEFT JOIN currencies AS tc ON ta.currency_id = tc.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
-- A goal's transactions are the ones in or out of its accounts, and the
-- payments of the loan it was bought with.
LEFT JOIN goals AS g ON g.id IN (a.goal_id, ta.goal_id) OR g.id = t.loan_goal_id
LEFT JOIN currencies AS gc ON g.currency_id = gc.id
WHERE t.parent_id IN (SELECT value FROM json_each(sqlc.arg(ids)))
ORDER BY t.created_at, t.id;

-- name: GetSubsTotal :one
-- What a parent's sub transactions come to.
SELECT CAST(TOTAL(amount) AS FLOAT) FROM transactions WHERE parent_id = sqlc.arg(parent_id);

-- name: GetSubTransactionIDs :many
SELECT id FROM transactions WHERE parent_id = sqlc.arg(parent_id) ORDER BY created_at, id;

-- name: GetParentIDs :many
-- The parents of the ids (a JSON array) that are sub transactions.
SELECT id, CAST(parent_id AS TEXT) AS parent_id FROM transactions
WHERE id IN (SELECT value FROM json_each(sqlc.arg(ids))) AND parent_id IS NOT NULL;

-- name: SyncSubTransactions :exec
-- A parent's subs mirror its account, dates and past data flag.
UPDATE transactions SET
    account_id = sqlc.arg(account_id),
    scheduled_to = sqlc.arg(scheduled_to),
    fulfilled_at = sqlc.arg(fulfilled_at),
    historical = sqlc.arg(historical)
WHERE parent_id = sqlc.arg(parent_id);

-- name: SetSubParent :exec
UPDATE transactions SET parent_id = sqlc.arg(parent_id) WHERE id = sqlc.arg(id);

-- name: RetargetReimbursements :exec
-- The incomes reimbursing from_id reimburse to_id instead.
UPDATE transactions SET reimburses_id = sqlc.arg(to_id) WHERE reimburses_id = sqlc.arg(from_id);

-- name: RetargetWishes :exec
UPDATE wishlist_items SET transaction_id = sqlc.arg(to_id) WHERE transaction_id = sqlc.arg(from_id);
