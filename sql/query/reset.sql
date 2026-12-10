-- name: ResetDeleteTransactions :exec
DELETE FROM transactions;

-- The CSV imports go with their transactions (their mappings stay).
-- name: ResetDeleteCSVImports :exec
DELETE FROM csv_imports;

-- The quick adds' texts go with their transactions.
-- name: ResetDeleteQuickAdds :exec
DELETE FROM quick_adds;

-- The console's asked questions go with the transactions they asked about.
-- name: ResetDeleteConsoleQuestions :exec
DELETE FROM console_questions;

-- name: ResetZeroAccountBalances :exec
UPDATE accounts SET amount = 0;

-- name: ResetDeleteRecurrentTxs :exec
DELETE FROM recurrent_txs;

-- name: ResetDeleteSMSMessages :exec
DELETE FROM sms_messages;

-- name: ResetDeleteSMSTemplates :exec
DELETE FROM sms_templates;

-- name: ResetDeleteGoals :exec
DELETE FROM goals;

-- The wishes saved for by the goals are waiting again (their goal_id is
-- cleared by the foreign key).
-- name: ResetWishlistSaving :exec
UPDATE wishlist_items SET status = 0, decided_at = NULL
WHERE status = 3; -- models.WishlistSaving

-- Goals' accounts, deleted goals' ones included. Their transactions are
-- reset too (ResetGoals requires it).
-- name: ResetDeleteGoalAccounts :exec
DELETE FROM accounts
WHERE kind_id IN (SELECT id FROM account_kinds WHERE enum = 6); -- models.AccKindGoal

-- name: ResetDeleteWishlistItems :exec
DELETE FROM wishlist_items;

-- name: ResetDeleteDevices :exec
DELETE FROM devices;

-- category_id has no foreign key, so the references are cleared by hand.
-- name: ResetClearTxCategories :exec
UPDATE transactions SET category_id = NULL;

-- name: ResetClearRecurrentTxCategories :exec
UPDATE recurrent_txs SET category_id = NULL;

-- name: ResetDeleteCategories :exec
DELETE FROM categories;

-- accounts.counterparty_id has no ON DELETE, so it's cleared first.
-- name: ResetClearAccountCounterparties :exec
UPDATE accounts SET counterparty_id = NULL;

-- name: ResetDeleteCounterparties :exec
DELETE FROM counterparties;

-- Gam'yaas go with their accounts (ON DELETE CASCADE).
-- name: ResetDeleteAccounts :exec
DELETE FROM accounts;

-- name: ResetUserSettings :exec
UPDATE user
SET
    monthly_salary = NULL,
    salary_currency_id = NULL,
    work_hours_per_week = 40,
    birth_year = NULL,
    ai_merchants = FALSE,
    ai_quick_add = FALSE,
    sms_balance_sync = FALSE,
    timezone = 'Africa/Cairo',
    default_account_id = NULL,
    default_currency_id = COALESCE(
        (SELECT c.id FROM currencies AS c WHERE c.string = sqlc.arg(default_currency)),
        default_currency_id
    );

-- name: ResetCurrenciesShown :exec
UPDATE currencies
SET is_shown = (string IN (sqlc.slice(shown)));

-- name: ResetSeededAt :exec
UPDATE user SET seeded_at = NULL;

-- name: ResetDeleteItems :exec
-- The items catalog; lines keep their names, unlinked (item_id SET NULL).
DELETE FROM items;

-- name: ResetDeleteItemCategories :exec
DELETE FROM item_categories;

-- The dismissed "Looks recurring" suggestions go with the recurrent
-- transactions.
-- name: ResetDeleteDismissedSubscriptions :exec
DELETE FROM dismissed_subscriptions;

-- name: ResetDeleteSalaryRules :exec
DELETE FROM salary_rules;

-- name: ResetDeleteVisaRules :exec
DELETE FROM visa_rules;

-- name: ResetDeleteTags :exec
-- Their transactions stay, untagged (ON DELETE CASCADE of the links).
DELETE FROM tags;
