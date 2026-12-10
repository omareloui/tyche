-- name: CreateSMSMessage :exec
INSERT INTO sms_messages (
    id,
    sender,
    body,
    received_at,
    hash,
    status,
    error,
    transaction_id,
    device_id,
    template_id
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(sender),
    sqlc.arg(body),
    sqlc.arg(received_at),
    sqlc.arg(hash),
    sqlc.arg(status),
    sqlc.arg(error),
    sqlc.arg(transaction_id),
    sqlc.arg(device_id),
    sqlc.arg(template_id)
);

-- name: GetSMSMessageByHash :one
SELECT
    sqlc.embed(sms_messages)
FROM sms_messages
WHERE hash = sqlc.arg(hash)
LIMIT 1;

-- name: GetSMSMessage :one
SELECT
    sqlc.embed(sms_messages)
FROM sms_messages
WHERE id = sqlc.arg(id)
LIMIT 1;

-- name: GetSMSMessageOfTransaction :one
SELECT
    sqlc.embed(sms_messages)
FROM sms_messages
WHERE transaction_id = sqlc.arg(transaction_id)
ORDER BY received_at
LIMIT 1;

-- name: GetSMSMessagesByStatus :many
SELECT
    sqlc.embed(sms_messages)
FROM sms_messages
WHERE status IN (sqlc.slice(statuses))
ORDER BY received_at DESC;

-- name: UpdateSMSMessageResult :exec
UPDATE sms_messages
SET
    status = sqlc.arg(status),
    error = sqlc.arg(error),
    transaction_id = sqlc.arg(transaction_id),
    template_id = sqlc.arg(template_id)
WHERE id = sqlc.arg(id);

-- name: CountSMSMessagesByStatus :one
SELECT COUNT(*) FROM sms_messages
WHERE status IN (sqlc.slice(statuses));

-- name: ListSMSMessagesByStatus :many
-- The latest sms of the statuses, for the badge's notifications. A plain ?
-- for the limit: sqlc numbers a named arg (?2) without counting the slice's
-- expanded params, binding a status instead.
SELECT id, sender, body FROM sms_messages
WHERE status IN (sqlc.slice(statuses))
ORDER BY received_at DESC
LIMIT ?;

-- name: IgnoreSMSMessagesByStatus :execrows
UPDATE sms_messages
SET status = 'ignored'
WHERE status IN (sqlc.slice(statuses));

-- name: SetSMSTemplateGuess :exec
UPDATE sms_messages
SET template_guess = sqlc.arg(template_guess)
WHERE id = sqlc.arg(id);

-- name: GetSMSBalanceSync :one
SELECT sms_balance_sync FROM user LIMIT 1;

-- name: SetSMSBalanceSync :exec
UPDATE user SET sms_balance_sync = sqlc.arg(sms_balance_sync);

-- HasAccountTxAfter tells an account has money moved after `at`, other than
-- the transaction exclude_id: an sms' balance from before it is stale.
-- name: HasAccountTxAfter :one
SELECT EXISTS (
    SELECT 1 FROM transactions AS t
    WHERE (t.account_id = sqlc.arg(account_id) OR t.to_account_id = sqlc.arg(account_id))
        AND t.id != sqlc.arg(exclude_id)
        AND t.parent_id IS NULL
        AND NOT t.historical
        AND t.fulfilled_at IS NOT NULL
        AND JULIANDAY(t.fulfilled_at) > JULIANDAY(sqlc.arg(at))
);

-- GetBalanceCorrectionAfter is an account's first balance correction after
-- `at`: the bank's balance it set already holds what happened before it.
-- name: GetBalanceCorrectionAfter :one
SELECT t.id, t.amount FROM transactions AS t
WHERE t.account_id = sqlc.arg(account_id)
    AND t.kind = sqlc.arg(kind)
    AND t.description = sqlc.arg(description)
    AND t.parent_id IS NULL
    AND NOT t.historical
    AND t.fulfilled_at IS NOT NULL
    AND JULIANDAY(t.fulfilled_at) > JULIANDAY(sqlc.arg(at))
ORDER BY JULIANDAY(t.fulfilled_at)
LIMIT 1;
