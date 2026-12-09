-- name: GetShipments :many
-- The shipments, newest first, with their transaction's day (fulfilled, else
-- scheduled), description and merchant;
-- archived ones only when archived is set (1: archived only, 0: live only).
SELECT
    sqlc.embed(s),
    t.fulfilled_at AS tx_fulfilled_at,
    t.scheduled_to AS tx_scheduled_to,
    t.description AS tx_description,
    cp.id AS cp_id,
    cp.name AS cp_name,
    cp.icon AS cp_icon,
    cp.color AS cp_color
FROM shipments AS s
LEFT JOIN transactions AS t ON t.id = s.transaction_id
LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
WHERE (sqlc.narg(archived) IS NULL OR (s.archived_at IS NOT NULL) = sqlc.narg(archived))
    AND (sqlc.narg(id) IS NULL OR s.id = sqlc.narg(id))
    AND (sqlc.narg(transaction_id) IS NULL OR s.transaction_id = sqlc.narg(transaction_id))
ORDER BY s.created_at DESC, s.id DESC;

-- name: GetShipmentByNumber :one
SELECT * FROM shipments WHERE carrier = sqlc.arg(carrier) AND number = sqlc.arg(number);

-- name: CreateShipment :exec
INSERT INTO shipments (id, carrier, number, label, transaction_id)
VALUES (sqlc.arg(id), sqlc.arg(carrier), sqlc.arg(number), sqlc.arg(label), sqlc.narg(transaction_id));

-- name: UpdateShipment :exec
UPDATE shipments SET label = sqlc.arg(label), transaction_id = sqlc.narg(transaction_id)
WHERE id = sqlc.arg(id);

-- name: SetShipmentTx :execrows
UPDATE shipments SET transaction_id = sqlc.narg(transaction_id) WHERE id = sqlc.arg(id);

-- name: UnlinkShipmentFromTx :execrows
UPDATE shipments SET transaction_id = NULL
WHERE id = sqlc.arg(id) AND transaction_id = sqlc.arg(transaction_id);

-- name: SetShipmentArchived :exec
UPDATE shipments SET archived_at = sqlc.narg(archived_at) WHERE id = sqlc.arg(id);

-- name: DeleteShipment :exec
DELETE FROM shipments WHERE id = sqlc.arg(id);

-- name: GetShipmentsOfTxs :many
-- The shipments of the transactions, newest first.
SELECT * FROM shipments
WHERE transaction_id IN (sqlc.slice(ids))
ORDER BY created_at DESC, id DESC;
