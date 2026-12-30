-- name: CreateTransaction :exec
INSERT INTO transactions (
    id,
    account_id,
    amount,
    kind,
    category_id,
    counterparty_id,
    description,
    note,
    to_account_id,
    to_amount,
    recurrent_id,
    scheduled_to,
    fulfilled_at,
    needs_review,
    return_until,
    warranty_until,
    original_amount,
    original_currency,
    fx_fee,
    historical,
    parent_id
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(account_id),
    ROUND(sqlc.arg(amount), 6),
    sqlc.arg(kind),
    sqlc.arg(category_id),
    sqlc.arg(counterparty_id),
    sqlc.arg(description),
    sqlc.arg(note),
    sqlc.arg(to_account_id),
    IIF(sqlc.narg(to_amount) > 0.0, ROUND(sqlc.narg(to_amount), 6), NULL),
    sqlc.arg(recurrent_id),
    sqlc.arg(scheduled_to),
    sqlc.arg(fulfilled_at),
    sqlc.arg(needs_review),
    IIF(sqlc.arg(kind) = 1, sqlc.narg(return_until), NULL),
    IIF(sqlc.arg(kind) = 1, sqlc.narg(warranty_until), NULL),
    -- Paid in another currency: expenses, incomes and refunds only, the fee
    -- an expense's only.
    IIF(sqlc.arg(kind) = 1 OR sqlc.arg(kind) = 2 OR sqlc.arg(kind) = 5, sqlc.narg(original_amount), NULL),
    IIF(sqlc.arg(kind) = 1 OR sqlc.arg(kind) = 2 OR sqlc.arg(kind) = 5, sqlc.narg(original_currency), NULL),
    IIF(sqlc.arg(kind) = 1, sqlc.narg(fx_fee), NULL),
    sqlc.arg(historical),
    sqlc.narg(parent_id)
);

-- name: GetTransactions :many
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
-- Top-level transactions only: reimbursements come nested under their
-- expense (GetReimbursementsOfMany) and the incoming leg of a transfer pair
-- under its outgoing one (GetTransferPairsOfMany). Every filter is optional
-- (NULL = any); a transfer pair counts as a transfer.
WHERE
    t.reimburses_id IS NULL
    AND NOT (t.transfer_pair_id IS NOT NULL AND t.kind = 2)
    -- Sub transactions come nested under their parent (GetSubTransactionsOfMany)
    -- unless the filter can tell them apart (models.TxFilter.NestsSubs).
    AND (t.parent_id IS NULL OR NOT CAST(sqlc.arg(nest_subs) AS BOOLEAN))
    -- A debt for something bought for the user comes nested under its expense
    -- (GetBoughtByOfMany), unless filtering by an account its expense isn't in.
    AND (t.bought_for_id IS NULL OR (sqlc.narg(account_id) IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM transactions AS bt WHERE bt.id = t.bought_for_id AND bt.account_id = sqlc.narg(account_id)
    )))
    AND (sqlc.narg(q) IS NULL
        OR INSTR(LOWER(t.description), sqlc.narg(q)) > 0
        OR INSTR(LOWER(t.note), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cp.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cp.aliases), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cat.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(a.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(ta.name), sqlc.narg(q)) > 0
        OR EXISTS (
            SELECT 1 FROM transactions AS rt
            LEFT JOIN counterparties AS rcp ON rt.counterparty_id = rcp.id
            WHERE rt.reimburses_id = t.id
                AND (INSTR(LOWER(rt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(rt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(rcp.name), sqlc.narg(q)) > 0)
        )
        OR EXISTS (
            SELECT 1 FROM transactions AS pt
            JOIN accounts AS pa ON pt.account_id = pa.id
            WHERE pt.id = t.transfer_pair_id
                AND (INSTR(LOWER(pt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(pt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(pa.name), sqlc.narg(q)) > 0)
        )
        OR EXISTS (
            SELECT 1 FROM transactions AS bt
            JOIN accounts AS ba ON bt.account_id = ba.id
            WHERE bt.bought_for_id = t.id
                AND (INSTR(LOWER(bt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(bt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(ba.name), sqlc.narg(q)) > 0)
        ))
    AND (sqlc.narg(kind) IS NULL
        OR (t.transfer_pair_id IS NULL AND t.kind = sqlc.narg(kind))
        OR (t.transfer_pair_id IS NOT NULL AND sqlc.narg(kind) = 3))
    AND (sqlc.narg(account_id) IS NULL OR t.account_id = sqlc.narg(account_id) OR t.to_account_id = sqlc.narg(account_id)
        OR EXISTS (
            SELECT 1 FROM transactions AS pt WHERE pt.id = t.transfer_pair_id AND pt.account_id = sqlc.narg(account_id)
        ))
    AND (sqlc.narg(category_id) IS NULL OR t.category_id = sqlc.narg(category_id)
        OR (sqlc.narg(category_id) = 'none' AND t.category_id IS NULL))
    AND (sqlc.narg(counterparty_id) IS NULL OR t.counterparty_id = sqlc.narg(counterparty_id)
        OR (sqlc.narg(counterparty_id) = 'none' AND t.counterparty_id IS NULL))
    AND (sqlc.narg(item_id) IS NULL OR EXISTS (
        SELECT 1 FROM transaction_items AS fti WHERE fti.transaction_id = t.id AND fti.item_id = sqlc.narg(item_id)
    ))
    AND (sqlc.narg(import_id) IS NULL OR t.import_id = sqlc.narg(import_id))
    AND (sqlc.narg(tag_id) IS NULL OR EXISTS (
        SELECT 1 FROM transaction_tags AS ftt WHERE ftt.transaction_id = t.id AND ftt.tag_id = sqlc.narg(tag_id)
    ))
    AND (sqlc.narg(goal_id) IS NULL OR t.loan_goal_id = sqlc.narg(goal_id) OR EXISTS (
        SELECT 1 FROM accounts AS fa WHERE fa.goal_id = sqlc.narg(goal_id) AND fa.id IN (t.account_id, t.to_account_id)
    ))
    AND (sqlc.narg(fulfilled) IS NULL OR (t.fulfilled_at IS NOT NULL) = sqlc.narg(fulfilled))
    AND (sqlc.narg(needs_review) IS NULL OR (t.needs_review OR EXISTS (
        SELECT 1 FROM transactions AS rt WHERE rt.reimburses_id = t.id AND rt.needs_review
    ) OR EXISTS (
        SELECT 1 FROM transactions AS pt WHERE pt.id = t.transfer_pair_id AND pt.needs_review
    ) OR EXISTS (
        SELECT 1 FROM transactions AS bt WHERE bt.bought_for_id = t.id AND bt.needs_review
    )) = sqlc.narg(needs_review))
    AND (sqlc.narg(from_sms) IS NULL OR EXISTS (
        SELECT 1 FROM sms_messages AS sm WHERE sm.transaction_id = t.id
    ) = sqlc.narg(from_sms))
    AND (sqlc.narg(from_import) IS NULL OR (t.import_id IS NOT NULL) = sqlc.narg(from_import))
    AND (sqlc.narg(from_quick) IS NULL OR (t.quick_add_id IS NOT NULL) = sqlc.narg(from_quick))
    AND (sqlc.narg(has_receipt) IS NULL OR EXISTS (
        SELECT 1 FROM receipts AS rc WHERE rc.transaction_id = t.id
    ) = sqlc.narg(has_receipt))
    AND (sqlc.narg(for_others) IS NULL OR t.for_others = sqlc.narg(for_others))
    -- Paybacks: 'with' has any transaction paying it back, done or not;
    -- 'pending' has an unfulfilled transaction paying it back (a
    -- reimbursement asked for: a split's share, bought for someone) or
    -- bought for it; 'paid' was paid back with none of them pending.
    AND (sqlc.narg(payback) IS NULL
        OR (sqlc.narg(payback) = 'with' AND EXISTS (
            SELECT 1 FROM transactions AS pbt WHERE pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id
        ))
        OR (sqlc.narg(payback) = 'pending' AND EXISTS (
            SELECT 1 FROM transactions AS pbt
            WHERE (pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id) AND pbt.fulfilled_at IS NULL
        ))
        OR (sqlc.narg(payback) = 'paid' AND EXISTS (
            SELECT 1 FROM transactions AS pbt WHERE pbt.reimburses_id = t.id
        ) AND NOT EXISTS (
            SELECT 1 FROM transactions AS pbt
            WHERE (pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id) AND pbt.fulfilled_at IS NULL
        )))
    AND (sqlc.narg(has_note) IS NULL OR (t.note != '') = sqlc.narg(has_note))
    -- Paid in another currency than its account's.
    AND (sqlc.narg(foreign) IS NULL OR EXISTS (
        SELECT 1 FROM accounts AS fa JOIN currencies AS fc ON fc.id = fa.currency_id
        WHERE fa.id = t.account_id AND UPPER(fc.string) != UPPER(t.original_currency)
    ) = sqlc.narg(foreign))
    AND (sqlc.narg(window) IS NULL
        OR (sqlc.narg(window) = 'return_open' AND t.kind = 1 AND t.returned_at IS NULL AND t.return_until >= sqlc.narg(window_today))
        OR (sqlc.narg(window) = 'warranty_active' AND t.kind = 1 AND (t.warranty_until >= sqlc.narg(window_today) OR EXISTS (
            SELECT 1 FROM transaction_items AS wti
            WHERE wti.transaction_id = t.id AND wti.kind = 0 AND wti.warranty_until >= sqlc.narg(window_today)
        ))))
    AND (sqlc.narg(from_date) IS NULL OR t.scheduled_to >= sqlc.narg(from_date))
    AND (sqlc.narg(to_date) IS NULL OR t.scheduled_to < sqlc.narg(to_date))
    AND (sqlc.narg(min_amount) IS NULL OR t.amount >= sqlc.narg(min_amount))
    AND (sqlc.narg(max_amount) IS NULL OR t.amount <= sqlc.narg(max_amount))
    -- The time of day shown (local_minute: in the user's zone, -1 without
    -- one), both bounds inclusive, wrapping past midnight when from > to.
    AND (sqlc.narg(time_from) IS NULL OR (
        sqlc.narg(time_from) <= sqlc.narg(time_to)
            AND local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) BETWEEN sqlc.narg(time_from) AND sqlc.narg(time_to)
        OR sqlc.narg(time_from) > sqlc.narg(time_to)
            AND (local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) >= sqlc.narg(time_from)
                OR local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) BETWEEN 0 AND sqlc.narg(time_to))
    ))
    -- Not a filter of the list, for the details' other occurrences.
    AND (sqlc.narg(recurrent_tx_id) IS NULL OR t.recurrent_id = sqlc.narg(recurrent_tx_id))
    AND (sqlc.narg(before) IS NULL OR t.scheduled_to < sqlc.narg(before))
    AND (sqlc.narg(after) IS NULL OR t.scheduled_to >= sqlc.narg(after))
-- By day (scheduled_to's date, as the list groups them), then by the time
-- shown (fulfilled_at, scheduled_to for the scheduled ones): a day picked in
-- a form is stored at midnight UTC, and julianday compares the times stored
-- in different zones.
ORDER BY SUBSTR(t.scheduled_to, 1, 10) DESC,
    JULIANDAY(COALESCE(t.fulfilled_at, t.scheduled_to)) DESC,
    t.created_at DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: GetTransactionsSummary :many
-- What the transactions list's filter matches as a whole, per account
-- currency and fulfilled or not: how many rows the list shows, what they
-- earn and spend following the analysis rule (expenses net of their
-- reimbursements, so bought for someone counts net of what they pay back,
-- refunds netted against spending, transfer pairs left out).
-- Keep the WHERE in sync with GetTransactions'.
SELECT
    sqlc.embed(c),
    CAST(t.fulfilled_at IS NOT NULL AS BOOLEAN) AS fulfilled,
    -- The rows the list shows (nested sub transactions aren't), while the
    -- sums are of every row: a sub counts on its own, its parent net of it.
    CAST(TOTAL(IIF(t.parent_id IS NULL OR NOT CAST(sqlc.arg(nest_subs) AS BOOLEAN), 1, 0)) AS INTEGER) AS count,
    CAST(TOTAL(IIF(t.kind = 2 AND t.transfer_pair_id IS NULL, t.amount, 0)) AS FLOAT) AS income,
    CAST(TOTAL(CASE WHEN t.transfer_pair_id IS NOT NULL THEN 0 ELSE CASE t.kind
        WHEN 1 THEN t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        )
        WHEN 5 THEN -t.amount
        ELSE 0
    END END) AS FLOAT) AS expenses
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS c ON a.currency_id = c.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
LEFT JOIN accounts AS ta ON t.to_account_id = ta.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
WHERE
    t.reimburses_id IS NULL
    AND NOT (t.transfer_pair_id IS NOT NULL AND t.kind = 2)
    -- A debt for something bought for the user comes nested under its expense
    -- (GetBoughtByOfMany), unless filtering by an account its expense isn't in.
    AND (t.bought_for_id IS NULL OR (sqlc.narg(account_id) IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM transactions AS bt WHERE bt.id = t.bought_for_id AND bt.account_id = sqlc.narg(account_id)
    )))
    AND (sqlc.narg(q) IS NULL
        OR INSTR(LOWER(t.description), sqlc.narg(q)) > 0
        OR INSTR(LOWER(t.note), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cp.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cp.aliases), sqlc.narg(q)) > 0
        OR INSTR(LOWER(cat.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(a.name), sqlc.narg(q)) > 0
        OR INSTR(LOWER(ta.name), sqlc.narg(q)) > 0
        OR EXISTS (
            SELECT 1 FROM transactions AS rt
            LEFT JOIN counterparties AS rcp ON rt.counterparty_id = rcp.id
            WHERE rt.reimburses_id = t.id
                AND (INSTR(LOWER(rt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(rt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(rcp.name), sqlc.narg(q)) > 0)
        )
        OR EXISTS (
            SELECT 1 FROM transactions AS pt
            JOIN accounts AS pa ON pt.account_id = pa.id
            WHERE pt.id = t.transfer_pair_id
                AND (INSTR(LOWER(pt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(pt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(pa.name), sqlc.narg(q)) > 0)
        )
        OR EXISTS (
            SELECT 1 FROM transactions AS bt
            JOIN accounts AS ba ON bt.account_id = ba.id
            WHERE bt.bought_for_id = t.id
                AND (INSTR(LOWER(bt.description), sqlc.narg(q)) > 0 OR INSTR(LOWER(bt.note), sqlc.narg(q)) > 0 OR INSTR(LOWER(ba.name), sqlc.narg(q)) > 0)
        ))
    AND (sqlc.narg(kind) IS NULL
        OR (t.transfer_pair_id IS NULL AND t.kind = sqlc.narg(kind))
        OR (t.transfer_pair_id IS NOT NULL AND sqlc.narg(kind) = 3))
    AND (sqlc.narg(account_id) IS NULL OR t.account_id = sqlc.narg(account_id) OR t.to_account_id = sqlc.narg(account_id)
        OR EXISTS (
            SELECT 1 FROM transactions AS pt WHERE pt.id = t.transfer_pair_id AND pt.account_id = sqlc.narg(account_id)
        ))
    AND (sqlc.narg(category_id) IS NULL OR t.category_id = sqlc.narg(category_id)
        OR (sqlc.narg(category_id) = 'none' AND t.category_id IS NULL))
    AND (sqlc.narg(counterparty_id) IS NULL OR t.counterparty_id = sqlc.narg(counterparty_id)
        OR (sqlc.narg(counterparty_id) = 'none' AND t.counterparty_id IS NULL))
    AND (sqlc.narg(item_id) IS NULL OR EXISTS (
        SELECT 1 FROM transaction_items AS fti WHERE fti.transaction_id = t.id AND fti.item_id = sqlc.narg(item_id)
    ))
    AND (sqlc.narg(import_id) IS NULL OR t.import_id = sqlc.narg(import_id))
    AND (sqlc.narg(tag_id) IS NULL OR EXISTS (
        SELECT 1 FROM transaction_tags AS ftt WHERE ftt.transaction_id = t.id AND ftt.tag_id = sqlc.narg(tag_id)
    ))
    AND (sqlc.narg(goal_id) IS NULL OR t.loan_goal_id = sqlc.narg(goal_id) OR EXISTS (
        SELECT 1 FROM accounts AS fa WHERE fa.goal_id = sqlc.narg(goal_id) AND fa.id IN (t.account_id, t.to_account_id)
    ))
    AND (sqlc.narg(fulfilled) IS NULL OR (t.fulfilled_at IS NOT NULL) = sqlc.narg(fulfilled))
    AND (sqlc.narg(needs_review) IS NULL OR (t.needs_review OR EXISTS (
        SELECT 1 FROM transactions AS rt WHERE rt.reimburses_id = t.id AND rt.needs_review
    ) OR EXISTS (
        SELECT 1 FROM transactions AS pt WHERE pt.id = t.transfer_pair_id AND pt.needs_review
    ) OR EXISTS (
        SELECT 1 FROM transactions AS bt WHERE bt.bought_for_id = t.id AND bt.needs_review
    )) = sqlc.narg(needs_review))
    AND (sqlc.narg(from_sms) IS NULL OR EXISTS (
        SELECT 1 FROM sms_messages AS sm WHERE sm.transaction_id = t.id
    ) = sqlc.narg(from_sms))
    AND (sqlc.narg(from_import) IS NULL OR (t.import_id IS NOT NULL) = sqlc.narg(from_import))
    AND (sqlc.narg(from_quick) IS NULL OR (t.quick_add_id IS NOT NULL) = sqlc.narg(from_quick))
    AND (sqlc.narg(has_receipt) IS NULL OR EXISTS (
        SELECT 1 FROM receipts AS rc WHERE rc.transaction_id = t.id
    ) = sqlc.narg(has_receipt))
    AND (sqlc.narg(for_others) IS NULL OR t.for_others = sqlc.narg(for_others))
    -- Paybacks: 'with' has any transaction paying it back, done or not;
    -- 'pending' has an unfulfilled transaction paying it back (a
    -- reimbursement asked for: a split's share, bought for someone) or
    -- bought for it; 'paid' was paid back with none of them pending.
    AND (sqlc.narg(payback) IS NULL
        OR (sqlc.narg(payback) = 'with' AND EXISTS (
            SELECT 1 FROM transactions AS pbt WHERE pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id
        ))
        OR (sqlc.narg(payback) = 'pending' AND EXISTS (
            SELECT 1 FROM transactions AS pbt
            WHERE (pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id) AND pbt.fulfilled_at IS NULL
        ))
        OR (sqlc.narg(payback) = 'paid' AND EXISTS (
            SELECT 1 FROM transactions AS pbt WHERE pbt.reimburses_id = t.id
        ) AND NOT EXISTS (
            SELECT 1 FROM transactions AS pbt
            WHERE (pbt.reimburses_id = t.id OR pbt.bought_for_id = t.id) AND pbt.fulfilled_at IS NULL
        )))
    AND (sqlc.narg(has_note) IS NULL OR (t.note != '') = sqlc.narg(has_note))
    -- Paid in another currency than its account's.
    AND (sqlc.narg(foreign) IS NULL OR EXISTS (
        SELECT 1 FROM accounts AS fa JOIN currencies AS fc ON fc.id = fa.currency_id
        WHERE fa.id = t.account_id AND UPPER(fc.string) != UPPER(t.original_currency)
    ) = sqlc.narg(foreign))
    AND (sqlc.narg(window) IS NULL
        OR (sqlc.narg(window) = 'return_open' AND t.kind = 1 AND t.returned_at IS NULL AND t.return_until >= sqlc.narg(window_today))
        OR (sqlc.narg(window) = 'warranty_active' AND t.kind = 1 AND (t.warranty_until >= sqlc.narg(window_today) OR EXISTS (
            SELECT 1 FROM transaction_items AS wti
            WHERE wti.transaction_id = t.id AND wti.kind = 0 AND wti.warranty_until >= sqlc.narg(window_today)
        ))))
    AND (sqlc.narg(from_date) IS NULL OR t.scheduled_to >= sqlc.narg(from_date))
    AND (sqlc.narg(to_date) IS NULL OR t.scheduled_to < sqlc.narg(to_date))
    AND (sqlc.narg(min_amount) IS NULL OR t.amount >= sqlc.narg(min_amount))
    AND (sqlc.narg(max_amount) IS NULL OR t.amount <= sqlc.narg(max_amount))
    -- The time of day shown (local_minute: in the user's zone, -1 without
    -- one), both bounds inclusive, wrapping past midnight when from > to.
    AND (sqlc.narg(time_from) IS NULL OR (
        sqlc.narg(time_from) <= sqlc.narg(time_to)
            AND local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) BETWEEN sqlc.narg(time_from) AND sqlc.narg(time_to)
        OR sqlc.narg(time_from) > sqlc.narg(time_to)
            AND (local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) >= sqlc.narg(time_from)
                OR local_minute(COALESCE(t.fulfilled_at, t.scheduled_to), sqlc.narg(time_tz)) BETWEEN 0 AND sqlc.narg(time_to))
    ))
GROUP BY c.id, fulfilled;

-- name: CountTransactionsNeedingReview :one
SELECT COUNT(*) FROM transactions WHERE needs_review;

-- name: CountOverdueTransactions :one
-- The scheduled transactions due before today, counted like the
-- transactions list's upcoming ones (top-level only).
SELECT COUNT(*) FROM transactions AS t
WHERE t.fulfilled_at IS NULL
    AND t.scheduled_to < sqlc.arg(today)
    AND t.reimburses_id IS NULL
    AND NOT (t.transfer_pair_id IS NOT NULL AND t.kind = 2);

-- name: ListBadgeTransactions :many
-- The transactions to review (needs_review) or overdue (the ones
-- CountOverdueTransactions counts), for the badge's notifications.
SELECT
    t.id,
    t.kind,
    t.amount,
    t.description,
    t.scheduled_to,
    t.needs_review,
    a.name AS account_name,
    c.symbol AS currency_symbol,
    c.in_grams AS currency_in_grams,
    cp.name AS counterparty_name,
    cat.name AS category_name
FROM transactions AS t
JOIN accounts AS a ON a.id = t.account_id
JOIN currencies AS c ON c.id = a.currency_id
LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
LEFT JOIN categories AS cat ON cat.id = t.category_id
WHERE CASE WHEN CAST(sqlc.arg(review) AS BOOLEAN) THEN t.needs_review ELSE
    t.fulfilled_at IS NULL
    AND t.scheduled_to < sqlc.arg(today)
    AND t.reimburses_id IS NULL
    AND NOT (t.transfer_pair_id IS NOT NULL AND t.kind = 2)
END
ORDER BY t.scheduled_to DESC, t.id DESC
LIMIT sqlc.arg(max);

-- name: GetTransaction :one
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
WHERE t.id = sqlc.arg(id) LIMIT 1;

-- name: UpdateTransaction :exec
UPDATE transactions
SET
    account_id = sqlc.arg(account_id),
    amount = ROUND(sqlc.arg(amount), 6),
    kind = sqlc.arg(kind),
    category_id = sqlc.arg(category_id),
    counterparty_id = sqlc.arg(counterparty_id),
    description = sqlc.arg(description),
    note = sqlc.arg(note),
    to_account_id = sqlc.narg(to_account_id),
    to_amount = ROUND(sqlc.narg(to_amount), 6),
    scheduled_to = sqlc.arg(scheduled_to),
    -- Return / warranty windows are an expense's only; its returned day is
    -- set from its details alone.
    return_until = IIF(sqlc.arg(kind) = 1, sqlc.narg(return_until), NULL),
    warranty_until = IIF(sqlc.arg(kind) = 1, sqlc.narg(warranty_until), NULL),
    returned_at = IIF(sqlc.arg(kind) = 1, returned_at, NULL),
    -- Bought for others is an expense's only, set from its own actions.
    for_others = IIF(sqlc.arg(kind) = 1, for_others, FALSE),
    for_person_id = IIF(sqlc.arg(kind) = 1, for_person_id, NULL),
    original_amount = IIF(sqlc.arg(kind) = 1 OR sqlc.arg(kind) = 2 OR sqlc.arg(kind) = 5, sqlc.narg(original_amount), NULL),
    original_currency = IIF(sqlc.arg(kind) = 1 OR sqlc.arg(kind) = 2 OR sqlc.arg(kind) = 5, sqlc.narg(original_currency), NULL),
    fx_fee = IIF(sqlc.arg(kind) = 1, sqlc.narg(fx_fee), NULL),
    needs_review = FALSE,
    -- An occurrence edited on its own keeps its edit when its recurrent
    -- transaction is edited.
    recurrent_overridden = recurrent_id IS NOT NULL
WHERE id = sqlc.arg(id);

-- name: FulfillTransaction :exec
UPDATE transactions
SET
    fulfilled_at = DATETIME('now')
WHERE id = sqlc.arg(id);

-- name: SetTransactionHistorical :exec
UPDATE transactions
SET
    historical = sqlc.arg(historical)
WHERE id = sqlc.arg(id);

-- name: SetTransactionFulfilledAt :exec
-- A fulfilled transaction moved to another time of day by its edit form.
UPDATE transactions
SET fulfilled_at = sqlc.arg(fulfilled_at)
WHERE id = sqlc.arg(id) AND fulfilled_at IS NOT NULL;

-- name: SetTransactionTime :exec
-- The details' time pick: its day at the picked time, fulfilled then when
-- fulfilled; reviewed, as the other picks.
UPDATE transactions
SET
    scheduled_to = sqlc.arg(scheduled_to),
    fulfilled_at = IIF(fulfilled_at IS NULL, NULL, sqlc.arg(scheduled_to)),
    needs_review = FALSE,
    recurrent_overridden = recurrent_id IS NOT NULL
WHERE id = sqlc.arg(id);

-- name: DeleteTransaction :exec
DELETE FROM transactions
WHERE id = sqlc.arg(id);

-- name: MarkTransactionReviewed :exec
UPDATE transactions
SET
    needs_review = FALSE
WHERE id = sqlc.arg(id);

-- name: MarkTransactionNeedsReview :exec
UPDATE transactions
SET
    needs_review = TRUE
WHERE id = sqlc.arg(id);

-- name: MarkAllTransactionsReviewed :many
UPDATE transactions
SET
    needs_review = FALSE
WHERE needs_review = TRUE
RETURNING id;

-- name: ReviewTransactionCategory :exec
UPDATE transactions
SET
    category_id = sqlc.narg(category_id),
    needs_review = FALSE
WHERE id = sqlc.arg(id);

-- name: GetMerchantSpending :many
-- Sums fulfilled expenses (kind 1, net of their reimbursements) net of refunds
-- (kind 5) and incomes (kind 2, treated as refunds from merchants) per merchant and
-- account currency fulfilled and dated (scheduled_to, like the transactions
-- list) between from_date and to_date (exclusive);
-- currencies are merged in Go using live fx rates.
SELECT
    cp.id AS counterparty_id,
    cp.name AS counterparty_name,
    cp.icon AS counterparty_icon,
    cp.color AS counterparty_color,
    CAST(COALESCE(cp.is_merchant, FALSE) AS BOOLEAN) AS counterparty_is_merchant,
    sqlc.embed(cur),
    TOTAL(IIF(
        t.kind = 1,
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        ),
        -t.amount
    )) AS total
FROM transactions AS t
JOIN counterparties AS cp ON t.counterparty_id = cp.id
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 2, 5)
    -- Reimbursements are netted from their expense.
    AND t.reimburses_id IS NULL
    -- Transfer pairs move money between own accounts.
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND cp.is_merchant IS TRUE
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY cp.id, cur.id
ORDER BY total DESC;

-- name: GetMerchantSpendingDays :many
-- The days (YYYY-MM-DD) with merchant expenses, latest first, for the months
-- to navigate to.
SELECT DISTINCT CAST(SUBSTR(t.scheduled_to, 1, 10) AS TEXT) AS day
FROM transactions AS t
JOIN counterparties AS cp ON t.counterparty_id = cp.id
WHERE
    t.kind = 1
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND cp.is_merchant IS TRUE
ORDER BY day DESC;

-- name: GetMerchantDailySpending :many
-- GetMerchantSpending per day (scheduled_to's) too, with the merchants'
-- labels, for the counterparties summary.
SELECT
    CAST(SUBSTR(t.scheduled_to, 1, 10) AS TEXT) AS day,
    cp.id AS counterparty_id,
    cp.name AS counterparty_name,
    cp.icon AS counterparty_icon,
    cp.color AS counterparty_color,
    cp.labels AS counterparty_labels,
    sqlc.embed(cur),
    CAST(TOTAL(IIF(
        t.kind = 1,
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        ),
        -t.amount
    )) AS FLOAT) AS total
FROM transactions AS t
JOIN counterparties AS cp ON t.counterparty_id = cp.id
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 2, 5)
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND cp.is_merchant IS TRUE
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY day, cp.id, cur.id
ORDER BY day;

-- name: SetTransactionReimburses :exec
UPDATE transactions
SET
    reimburses_id = sqlc.narg(reimburses_id)
WHERE id = sqlc.arg(id);

-- name: ClearReimbursementsOf :exec
UPDATE transactions
SET
    reimburses_id = NULL
WHERE reimburses_id = sqlc.arg(id);

-- name: GetReimbursedTotal :one
SELECT CAST(TOTAL(amount) AS FLOAT) AS total
FROM transactions
WHERE reimburses_id = sqlc.arg(id) AND id != sqlc.arg(exclude_id);

-- name: GetFulfilledReimbursedTotal :one
-- What the incomes already received paid back of the expense id, the
-- scheduled ones (paybacks still pending) aside.
SELECT CAST(TOTAL(amount) AS FLOAT) AS total
FROM transactions
WHERE
    reimburses_id = sqlc.arg(id)
    AND id != sqlc.arg(exclude_id)
    AND fulfilled_at IS NOT NULL;

-- name: GetPendingPaybacksOf :many
-- The paybacks still pending of the expense id (scheduled incomes
-- reimbursing it), oldest first.
SELECT id, amount, counterparty_id, description, scheduled_to
FROM transactions
WHERE reimburses_id = sqlc.arg(id) AND fulfilled_at IS NULL
ORDER BY scheduled_to, created_at;

-- name: GetPendingPaybacks :many
-- Every payback still pending into an account in the currency of the
-- account account_id, with the day of the expense it pays back.
SELECT
    t.id,
    t.amount,
    t.counterparty_id,
    t.reimburses_id AS expense_id,
    e.scheduled_to AS expense_scheduled_to
FROM transactions AS t
JOIN transactions AS e ON e.id = t.reimburses_id
JOIN accounts AS a ON t.account_id = a.id
JOIN accounts AS ea ON e.account_id = ea.id
WHERE
    t.fulfilled_at IS NULL
    AND a.currency_id = (SELECT ia.currency_id FROM accounts AS ia WHERE ia.id = sqlc.arg(account_id))
    AND ea.deleted_at IS NULL;

-- name: SetTransactionAmount :exec
UPDATE transactions
SET amount = ROUND(sqlc.arg(amount), 6)
WHERE id = sqlc.arg(id);

-- name: SetTransactionCounterpartyID :exec
UPDATE transactions
SET counterparty_id = sqlc.narg(counterparty_id)
WHERE id = sqlc.arg(id);

-- name: SetTransactionMatchedPayback :exec
UPDATE transactions
SET matched_payback = sqlc.narg(matched_payback)
WHERE id = sqlc.arg(id);

-- name: GetReimbursableExpenses :many
-- Expenses in the given currency scheduled in [since, until), newest first,
-- that still have at least min_left left to be reimbursed (by the incomes
-- received: pending paybacks are what it may replace), not out of a goal's
-- account (its purchase) nor a deleted one.
SELECT
    t.id,
    -- What's the expense's own: its sub transactions are reimbursed apart.
    CAST(t.amount - (
        SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
    ) AS FLOAT) AS amount,
    t.description,
    t.scheduled_to,
    a.name AS account_name,
    cur.symbol AS currency_symbol,
    cur.in_grams AS currency_in_grams,
    cp.name AS counterparty_name,
    cat.name AS category_name,
    cat.color AS category_color,
    cat.icon AS category_icon,
    CAST((
        SELECT TOTAL(rt.amount) FROM transactions AS rt
        WHERE rt.reimburses_id = t.id AND rt.fulfilled_at IS NOT NULL
    ) AS FLOAT) AS reimbursed,
    CAST((
        SELECT TOTAL(rt.amount) FROM transactions AS rt
        WHERE rt.reimburses_id = t.id AND rt.fulfilled_at IS NULL
    ) AS FLOAT) AS pending,
    CAST(COALESCE((
        SELECT pcp.name FROM transactions AS rt
        JOIN counterparties AS pcp ON pcp.id = rt.counterparty_id
        WHERE rt.reimburses_id = t.id AND rt.fulfilled_at IS NULL
        ORDER BY rt.scheduled_to LIMIT 1
    ), '') AS TEXT) AS pending_person,
    CAST(COALESCE((
        SELECT rt.counterparty_id FROM transactions AS rt
        WHERE rt.reimburses_id = t.id AND rt.fulfilled_at IS NULL
        ORDER BY rt.scheduled_to LIMIT 1
    ), '') AS TEXT) AS pending_person_id
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
WHERE
    t.kind = 1
    AND a.kind_id NOT IN (SELECT id FROM account_kinds WHERE enum = 6) -- models.AccKindGoal
    AND a.deleted_at IS NULL
    AND t.transfer_pair_id IS NULL
    AND a.currency_id = sqlc.arg(currency_id)
    AND t.scheduled_to >= sqlc.arg(since)
    AND t.scheduled_to < sqlc.arg(until)
    -- Paybacks still pending don't count: the income can take their place.
    AND t.amount - (
        SELECT TOTAL(rt.amount) FROM transactions AS rt
        WHERE rt.reimburses_id = t.id AND rt.fulfilled_at IS NOT NULL
    ) - (
        SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
    ) >= CAST(sqlc.arg(min_left) AS FLOAT)
ORDER BY t.scheduled_to DESC, t.created_at DESC
LIMIT 50;

-- name: GetReimbursementsOf :many
SELECT
    sqlc.embed(t),
    sqlc.embed(a),
    sqlc.embed(c),
    cp.name AS counterparty_name,
    cp.icon AS counterparty_icon,
    cp.color AS counterparty_color,
    CAST(COALESCE(cp.is_merchant, FALSE) AS BOOLEAN) AS counterparty_is_merchant,
    cat.name AS category_name
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS c ON a.currency_id = c.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
WHERE t.reimburses_id = sqlc.arg(id)
ORDER BY t.scheduled_to, t.created_at;

-- name: GetReimbursementsOfMany :many
-- The reimbursements of the expenses ids (a JSON array), oldest first.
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
WHERE t.reimburses_id IN (SELECT value FROM json_each(sqlc.arg(ids)))
ORDER BY t.scheduled_to DESC, t.created_at DESC;

-- name: GetTransferPairsOfMany :many
-- The incoming legs paired with the outgoing ones of ids (a JSON array).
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
WHERE t.transfer_pair_id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: SetTransactionBoughtFor :exec
UPDATE transactions
SET
    bought_for_id = sqlc.narg(bought_for_id)
WHERE id = sqlc.arg(id);

-- name: SetTransactionForOthers :exec
-- Marks the expense as bought for someone (for_person_id, NULL = unnamed):
-- it counts in the analyses net of what they pay back. Off clears the person
-- too.
UPDATE transactions
SET
    for_others = sqlc.arg(for_others),
    for_person_id = IIF(sqlc.arg(for_others), sqlc.narg(for_person_id), NULL)
WHERE id = sqlc.arg(id);

-- name: GetCounterpartyNamesOf :many
-- The names of the counterparties ids.
SELECT id, name FROM counterparties
WHERE id IN (sqlc.slice(ids));

-- name: ClearBoughtForOf :exec
UPDATE transactions
SET
    bought_for_id = NULL
WHERE bought_for_id = sqlc.arg(id);

-- name: GetBoughtForTotal :one
-- What the debts of the expense id (but exclude_id) brought into its account.
SELECT CAST(TOTAL(to_amount) AS FLOAT) AS total
FROM transactions
WHERE bought_for_id = sqlc.arg(id) AND id != sqlc.arg(exclude_id);

-- name: GetBoughtByOfMany :many
-- The debts of the expenses ids (a JSON array), oldest first.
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
WHERE t.bought_for_id IN (SELECT value FROM json_each(sqlc.arg(ids)))
ORDER BY t.scheduled_to, t.created_at;

-- name: GetPaybackCandidates :many
-- Incomes received (fulfilled) into a live account in currency_id, scheduled
-- in [since, until), paying nothing back yet nor a transfer's leg, that may
-- be the payment of a payback pending, newest first.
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
WHERE
    t.kind = 2
    AND t.fulfilled_at IS NOT NULL
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    AND ak.enum != 6 -- models.AccKindGoal
    AND a.deleted_at IS NULL
    AND a.currency_id = sqlc.arg(currency_id)
    AND t.scheduled_to >= sqlc.arg(since)
    AND t.scheduled_to < sqlc.arg(until)
ORDER BY t.scheduled_to DESC, t.created_at DESC
LIMIT 50;

-- name: GetBoughtByCandidates :many
-- Debts borrowed (out of a Debt account, kind 4) into an account in
-- currency_id, scheduled in [since, until), not for something yet, that an
-- expense can be bought with, newest first.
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
WHERE
    t.kind = 4
    AND t.bought_for_id IS NULL
    AND ak.enum = 4 -- models.AccKindDebt
    AND tak.enum != 4
    AND a.deleted_at IS NULL
    AND ta.deleted_at IS NULL
    AND ta.currency_id = sqlc.arg(currency_id)
    AND t.scheduled_to >= sqlc.arg(since)
    AND t.scheduled_to < sqlc.arg(until)
ORDER BY t.scheduled_to DESC, t.created_at DESC
LIMIT 50;

-- name: GetBoughtForCandidates :many
-- Expenses in currency_id scheduled in [since, until) with at least min_left
-- of them not bought by someone yet, not a goal's, a deleted account's, a
-- transfer's leg nor a loan's payment, newest first.
SELECT
    t.id,
    t.amount,
    t.description,
    t.scheduled_to,
    a.name AS account_name,
    cur.symbol AS currency_symbol,
    cur.in_grams AS currency_in_grams,
    cp.name AS counterparty_name,
    cat.name AS category_name,
    cat.color AS category_color,
    cat.icon AS category_icon,
    CAST((
        SELECT TOTAL(bt.to_amount) FROM transactions AS bt WHERE bt.bought_for_id = t.id
    ) AS FLOAT) AS bought_by
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
WHERE
    -- Sub transactions move no money (see sub_transactions.sql).
    t.parent_id IS NULL
    AND t.kind = 1
    AND a.kind_id NOT IN (SELECT id FROM account_kinds WHERE enum = 6) -- models.AccKindGoal
    AND a.deleted_at IS NULL
    AND t.transfer_pair_id IS NULL
    AND t.loan_goal_id IS NULL
    AND a.currency_id = sqlc.arg(currency_id)
    AND t.scheduled_to >= sqlc.arg(since)
    AND t.scheduled_to < sqlc.arg(until)
    AND t.amount - (
        SELECT TOTAL(bt.to_amount) FROM transactions AS bt WHERE bt.bought_for_id = t.id
    ) >= CAST(sqlc.arg(min_left) AS FLOAT)
ORDER BY t.scheduled_to DESC, t.created_at DESC
LIMIT 50;

-- name: GetTransferPairCandidates :many
-- Unpaired transactions of kind (1 expense, 2 income) out of account_id,
-- fulfilled between since and until, that could be the other leg of a
-- transfer: not a goal's nor a deleted account's, not reimbursing nor
-- reimbursed. With sms_only (auto pairing), only SMS (or CSV imported) ones and
-- no merchant.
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
WHERE
    -- Sub transactions move no money (see sub_transactions.sql).
    t.parent_id IS NULL
    AND NOT EXISTS (SELECT 1 FROM transactions AS st WHERE st.parent_id = t.id)
    AND t.kind = sqlc.arg(kind)
    AND t.account_id != sqlc.arg(account_id)
    AND t.id != sqlc.arg(id)
    AND t.transfer_pair_id IS NULL
    AND t.reimburses_id IS NULL
    AND ak.enum != 6 -- models.AccKindGoal
    AND a.deleted_at IS NULL
    AND t.fulfilled_at IS NOT NULL
    AND JULIANDAY(t.fulfilled_at) BETWEEN JULIANDAY(sqlc.arg(since)) AND JULIANDAY(sqlc.arg(until))
    AND NOT EXISTS (SELECT 1 FROM transactions AS rt WHERE rt.reimburses_id = t.id)
    AND (CAST(sqlc.arg(sms_only) AS BOOLEAN) = FALSE OR (
        cp.is_merchant IS NOT TRUE
        AND (t.import_id IS NOT NULL OR EXISTS (SELECT 1 FROM sms_messages AS sm WHERE sm.transaction_id = t.id))
    ))
ORDER BY t.fulfilled_at;

-- name: GetUnpairedSMSTransactions :many
-- Ids of the SMS expenses and incomes that could still be a transfer leg,
-- oldest first.
SELECT t.id
FROM transactions AS t
LEFT JOIN counterparties AS cp ON t.counterparty_id = cp.id
WHERE
    -- Sub transactions move no money (see sub_transactions.sql).
    t.parent_id IS NULL
    AND NOT EXISTS (SELECT 1 FROM transactions AS st WHERE st.parent_id = t.id)
    AND t.kind IN (1, 2)
    AND t.transfer_pair_id IS NULL
    AND t.reimburses_id IS NULL
    AND t.fulfilled_at IS NOT NULL
    AND cp.is_merchant IS NOT TRUE
    AND EXISTS (SELECT 1 FROM sms_messages AS sm WHERE sm.transaction_id = t.id)
ORDER BY t.fulfilled_at;

-- name: SetTransferPair :exec
-- Pairs a and b, each pointing at the other.
UPDATE transactions
SET
    transfer_pair_id = IIF(id = sqlc.arg(a), CAST(sqlc.arg(b) AS TEXT), sqlc.arg(a))
WHERE id IN (sqlc.arg(a), sqlc.arg(b));

-- name: ClearTransferPair :exec
-- Unpairs id and its other leg.
UPDATE transactions
SET
    transfer_pair_id = NULL
WHERE id = sqlc.arg(id) OR transfer_pair_id = sqlc.arg(id);

-- name: GetDailyFlow :many
-- Fulfilled income (kind 2) and spending (kind 1 net of its reimbursements,
-- minus refunds, kind 5) per day and account currency since from_date,
-- following the analysis rule. Days are scheduled_to's, as the transactions
-- list groups them; currencies are merged in Go using live fx rates.
SELECT
    CAST(SUBSTR(t.scheduled_to, 1, 10) AS TEXT) AS day,
    sqlc.embed(cur),
    CAST(TOTAL(IIF(t.kind = 2, t.amount, 0)) AS FLOAT) AS income,
    CAST(TOTAL(CASE t.kind
        WHEN 1 THEN t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        )
        WHEN 5 THEN -t.amount
        ELSE 0
    END) AS FLOAT) AS expenses
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 2, 5)
    -- Reimbursements are netted from their expense.
    AND t.reimburses_id IS NULL
    -- Transfer pairs move money between own accounts.
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
GROUP BY day, cur.id
ORDER BY day;

-- name: GetSpendingTimes :many
-- Fulfilled spending (expenses net of their reimbursements, refunds
-- negative) one row per transaction between from_date and to_date
-- (exclusive), with its time as stored (in the zone it was written in) and
-- its category (empty for none), for the spending heatmap. Follows the analysis rule; goals' purchases and loan
-- payments are left out.
SELECT
    t.scheduled_to,
    CAST(IFNULL(t.category_id, '') AS TEXT) AS category_id,
    sqlc.embed(cur),
    CAST(IIF(
        t.kind = 1,
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        ),
        -t.amount
    ) AS FLOAT) AS amount,
    -- A sub transaction is part of a charge (its parent), not one.
    CAST(t.parent_id IS NOT NULL AS BOOLEAN) AS is_sub
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 5)
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.loan_goal_id IS NULL
    AND a.goal_id IS NULL
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date);

-- name: GetCategorySpending :many
-- Fulfilled spending (expenses net of their reimbursements, minus refunds)
-- per category (empty for none) and account currency between from_date and
-- to_date (exclusive).
SELECT
    CAST(IFNULL(t.category_id, '') AS TEXT) AS category_id,
    sqlc.embed(cur),
    CAST(TOTAL(IIF(
        t.kind = 1,
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        ),
        -t.amount
    )) AS FLOAT) AS total
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 5)
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY t.category_id, cur.id;

-- name: GetDailyCategorySpending :many
-- GetCategorySpending per day (scheduled_to's) too, for the budget summary's
-- burn-up chart.
SELECT
    CAST(SUBSTR(t.scheduled_to, 1, 10) AS TEXT) AS day,
    CAST(IFNULL(t.category_id, '') AS TEXT) AS category_id,
    sqlc.embed(cur),
    CAST(TOTAL(IIF(
        t.kind = 1,
        t.amount - (
            SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
        ) - (
            SELECT TOTAL(st.amount) FROM transactions AS st WHERE st.parent_id = t.id
        ),
        -t.amount
    )) AS FLOAT) AS total
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind IN (1, 5)
    AND t.reimburses_id IS NULL
    AND t.transfer_pair_id IS NULL
    -- Bought for someone counts but what they pay back (a gift whole).
    AND (NOT t.for_others OR t.amount > (SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id))
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY day, t.category_id, cur.id
ORDER BY day;

-- name: GetScheduledCategorySpending :many
-- The unfulfilled expenses per day (scheduled_to's, overdue ones counted on
-- from_date), category and currency before to_date: what's already planned
-- out of the budgets, for the accounts summary's forecast.
SELECT
    CAST(MAX(SUBSTR(t.scheduled_to, 1, 10), SUBSTR(sqlc.arg(from_date), 1, 10)) AS TEXT) AS day,
    CAST(IFNULL(t.category_id, '') AS TEXT) AS category_id,
    sqlc.embed(cur),
    -- Net of the incomes reimbursing them: bought for someone who pays it
    -- back takes nothing of the budget, a gift takes it whole.
    CAST(TOTAL(t.amount - (
        SELECT TOTAL(rt.amount) FROM transactions AS rt WHERE rt.reimburses_id = t.id
    )) AS FLOAT) AS total
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind = 1
    AND t.fulfilled_at IS NULL
    AND t.category_id IS NOT NULL
    AND t.scheduled_to < sqlc.arg(to_date)
GROUP BY day, t.category_id, cur.id
ORDER BY day;

-- name: GetScheduledIncomes :many
-- The unfulfilled incomes scheduled from from_date to to_date (exclusive),
-- for the accounts summary's forecast to tell a salary already scheduled.
SELECT
    t.amount,
    sqlc.embed(cur)
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
WHERE
    t.kind = 2
    AND t.fulfilled_at IS NULL
    AND t.scheduled_to >= sqlc.arg(from_date)
    AND t.scheduled_to < sqlc.arg(to_date);

-- name: GetFirstFulfilledTransactionDate :one
SELECT CAST(IFNULL(MIN(SUBSTR(scheduled_to, 1, 10)), '') AS TEXT)
FROM transactions
WHERE fulfilled_at IS NOT NULL;

-- name: GetUnbudgetedScheduledOutflows :many
-- The unfulfilled money scheduled to leave the balance before to_date (the
-- overdue included) that no budget covers, per currency, for the
-- dashboard's safe to spend: expenses of a category without a budget (or
-- none, or bought for someone who pays it back), but a goal's loan payments
-- (its plan asks them), and transfers /
-- debts to an account out of the balance (a gam'yaa, a goal, lent money).
SELECT
    sqlc.embed(cur),
    CAST(TOTAL(t.amount) AS FLOAT) AS total
FROM transactions AS t
JOIN accounts AS a ON t.account_id = a.id
JOIN currencies AS cur ON a.currency_id = cur.id
LEFT JOIN categories AS cat ON t.category_id = cat.id
LEFT JOIN accounts AS ta ON t.to_account_id = ta.id
WHERE
    t.fulfilled_at IS NULL
    AND t.scheduled_to < sqlc.arg(to_date)
    AND a.is_archived IS FALSE
    AND a.exclude_from_balance IS FALSE
    AND a.deleted_at IS NULL
    AND (
        (
            t.kind = 1
            AND t.loan_goal_id IS NULL
            -- Bought for someone who pays it back is out of the budgets
            -- whatever its category (a gift goes through its category's).
            AND ((t.for_others AND EXISTS (
                SELECT 1 FROM transactions AS rt WHERE rt.reimburses_id = t.id
            )) OR cat.id IS NULL OR cat.budget_currency_id IS NULL OR IFNULL(cat.budget_amount, 0) <= 0)
        )
        OR (
            t.kind IN (3, 4)
            AND (
                ta.id IS NULL
                OR ta.is_archived IS TRUE
                OR ta.exclude_from_balance IS TRUE
                OR ta.deleted_at IS NOT NULL
            )
        )
    )
GROUP BY cur.id;

-- name: SetTransactionDescription :exec
-- Sets its description alone (its details' title edited in place); an
-- occurrence keeps it when its recurrent tx is edited, like the note.
UPDATE transactions
SET
    description = sqlc.arg(description),
    recurrent_overridden = recurrent_overridden OR recurrent_id IS NOT NULL
WHERE id = sqlc.arg(id);

-- name: SetTransactionNote :exec
-- Sets its note alone (its details' quick edit); an occurrence keeps it when
-- its recurrent tx is edited, like any edit of its own.
UPDATE transactions
SET
    note = sqlc.arg(note),
    recurrent_overridden = recurrent_overridden OR recurrent_id IS NOT NULL
WHERE id = sqlc.arg(id);

-- name: SetTransactionWindows :exec
-- Sets an expense's return / warranty windows and returned day alone (its
-- details' section).
UPDATE transactions
SET
    return_until = sqlc.narg(return_until),
    warranty_until = sqlc.narg(warranty_until),
    returned_at = sqlc.narg(returned_at)
WHERE id = sqlc.arg(id) AND kind = 1;

-- name: ListWindowsEnding :many
-- What the badge reminds of, the soonest first: the expenses whose return
-- window ends from today through return_by (not returned), whose warranty
-- ends from today through warranty_by, and their item lines' own warranties
-- ending then. what = 'return' | 'warranty', line_id set for a line's.
SELECT * FROM (
    SELECT
        'return' AS what, t.id AS transaction_id, CAST('' AS TEXT) AS line_id,
        CAST(SUBSTR(t.return_until, 1, 10) AS TEXT) AS ends_on, t.amount, t.description,
        CAST('' AS TEXT) AS line_name, c.symbol AS currency_symbol,
        c.in_grams AS currency_in_grams, cp.name AS counterparty_name
    FROM transactions AS t
    JOIN accounts AS a ON a.id = t.account_id
    JOIN currencies AS c ON c.id = a.currency_id
    LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
    WHERE t.kind = 1 AND a.deleted_at IS NULL AND t.returned_at IS NULL
        AND t.return_until >= sqlc.arg(today) AND t.return_until <= sqlc.arg(return_by)
    UNION ALL
    SELECT
        'warranty', t.id, '', CAST(SUBSTR(t.warranty_until, 1, 10) AS TEXT), t.amount, t.description,
        '', c.symbol, c.in_grams, cp.name
    FROM transactions AS t
    JOIN accounts AS a ON a.id = t.account_id
    JOIN currencies AS c ON c.id = a.currency_id
    LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
    WHERE t.kind = 1 AND a.deleted_at IS NULL AND t.returned_at IS NULL
        AND t.warranty_until >= sqlc.arg(today) AND t.warranty_until <= sqlc.arg(warranty_by)
    UNION ALL
    SELECT
        'warranty', t.id, ti.id, CAST(SUBSTR(ti.warranty_until, 1, 10) AS TEXT), ti.total, t.description,
        ti.name, c.symbol, c.in_grams, cp.name
    FROM transaction_items AS ti
    JOIN transactions AS t ON t.id = ti.transaction_id
    JOIN accounts AS a ON a.id = t.account_id
    JOIN currencies AS c ON c.id = a.currency_id
    LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
    WHERE ti.kind = 0 AND t.kind = 1 AND a.deleted_at IS NULL AND t.returned_at IS NULL
        AND ti.warranty_until >= sqlc.arg(today) AND ti.warranty_until <= sqlc.arg(warranty_by)
)
ORDER BY ends_on, transaction_id, line_id;

-- name: GetReturnRefundCandidate :one
-- A refund at the same counterparty, on another transaction, dated from
-- the expense's day through its return window, of at least half its amount:
-- it was likely returned.
SELECT r.id FROM transactions AS r
WHERE r.kind = 5
    AND r.counterparty_id = sqlc.arg(counterparty_id)
    AND r.account_id = sqlc.arg(account_id)
    AND r.scheduled_to >= sqlc.arg(from_day)
    AND r.scheduled_to < sqlc.arg(until)
    AND r.amount >= sqlc.arg(min_amount)
ORDER BY r.scheduled_to
LIMIT 1;

-- name: GetPaybackExpensesOfPerson :many
-- The expenses the person pays back (part of): the ones an income of theirs
-- reimburses, scheduled or paid, of live accounts; pending tells one of
-- their paybacks of it is still scheduled. Newest first.
SELECT
    e.id,
    CAST(MAX(pbt.fulfilled_at IS NULL) AS INTEGER) AS pending
FROM transactions AS pbt
JOIN transactions AS e ON e.id = pbt.reimburses_id
JOIN accounts AS ea ON ea.id = e.account_id
WHERE
    pbt.counterparty_id = sqlc.arg(person_id)
    AND ea.deleted_at IS NULL
GROUP BY e.id
ORDER BY e.scheduled_to DESC, e.created_at DESC;
