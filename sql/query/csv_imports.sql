-- name: CreateCSVImport :exec
INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, source_kind, source_hash, warning)
VALUES (
    sqlc.arg(id), sqlc.arg(account_id), sqlc.arg(file_name), sqlc.arg(content), sqlc.arg(mapping), sqlc.arg(row_count),
    sqlc.arg(source_kind), sqlc.narg(source_hash), sqlc.arg(warning)
);

-- name: GetCSVImportBySourceHash :one
-- The latest import of the same PDF still holding its rows.
SELECT * FROM csv_imports
WHERE source_hash = sqlc.arg(source_hash) AND content IS NOT NULL
ORDER BY created_at DESC
LIMIT 1;

-- name: GetAccountFirstTrackedDay :one
-- The day of the account's first fulfilled transaction moving its balance
-- (past data aside), '' when there's none.
SELECT CAST(COALESCE(MIN(SUBSTR(t.scheduled_to, 1, 10)), '') AS TEXT) AS day
FROM transactions AS t
WHERE t.parent_id IS NULL AND (t.account_id = sqlc.arg(account_id) OR t.to_account_id = sqlc.arg(account_id))
    AND t.fulfilled_at IS NOT NULL
    AND NOT t.historical;

-- name: GetCSVImport :one
SELECT * FROM csv_imports WHERE id = sqlc.arg(id);

-- name: ListCSVImports :many
-- Every file uploaded (imported or not yet), the latest first, the
-- account's name for the list; lim -1 for all.
SELECT
    i.id,
    i.account_id,
    i.file_name,
    i.status,
    i.row_count,
    i.imported_count,
    i.created_at,
    i.imported_at,
    i.source_kind,
    CAST(i.content IS NOT NULL AS BOOLEAN) AS kept,
    a.name AS account_name
FROM csv_imports AS i
JOIN accounts AS a ON i.account_id = a.id
ORDER BY COALESCE(i.imported_at, i.created_at) DESC
LIMIT sqlc.arg(lim);

-- name: UpdateCSVImportMapping :exec
UPDATE csv_imports SET mapping = sqlc.arg(mapping) WHERE id = sqlc.arg(id);

-- name: MarkCSVImportImported :exec
UPDATE csv_imports
SET status = 'imported',
    -- the file is kept: the import is opened again to import more of its
    -- rows (and a PDF's read again reuses them)
    mapping = sqlc.arg(mapping),
    imported_count = imported_count + sqlc.arg(imported_count),
    imported_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg(id);

-- name: PurgePendingCSVImports :execrows
-- The files uploaded but not imported before `before`, but the latest read
-- of each PDF: its rows are what reading the same PDF again reuses, without
-- another AI call (one imported, or a newer one, holds them already).
DELETE FROM csv_imports
WHERE csv_imports.status = 'pending' AND csv_imports.created_at < sqlc.arg(before)
    AND NOT (
        csv_imports.source_kind = 'pdf' AND csv_imports.source_hash IS NOT NULL AND csv_imports.content IS NOT NULL
        AND NOT EXISTS (
            SELECT 1 FROM csv_imports AS other
            WHERE other.source_hash = csv_imports.source_hash
                AND other.content IS NOT NULL
                AND other.id != csv_imports.id
                AND (other.status = 'imported' OR other.id > csv_imports.id)
        )
    );

-- name: ImportHashExists :one
-- Whether a transaction of the account has the row's hash (imported before).
SELECT EXISTS (
    SELECT 1 FROM transactions
    WHERE import_hash = sqlc.arg(import_hash) AND account_id = sqlc.arg(account_id)
) AS found;

-- name: SetTransactionImport :exec
UPDATE transactions
SET import_id = sqlc.arg(import_id), import_hash = sqlc.arg(import_hash), import_row = sqlc.narg(import_row)
WHERE id = sqlc.arg(id);

-- name: GetTransactionImportRowJSON :one
SELECT import_row FROM transactions WHERE id = sqlc.arg(id);

-- name: GetTransactionImportRow :one
-- The import a transaction came from and its row (NULL when imported
-- before rows were kept), with the import's file to find it again.
SELECT
    t.import_row,
    CAST(COALESCE(t.import_hash, '') AS TEXT) AS import_hash,
    i.id AS import_id,
    i.account_id,
    i.file_name,
    i.source_kind,
    i.mapping,
    i.content
FROM transactions AS t
JOIN csv_imports AS i ON i.id = t.import_id
WHERE t.id = sqlc.arg(id);

-- name: GetCSVMapping :one
SELECT mapping FROM csv_mappings
WHERE account_id = sqlc.arg(account_id) AND header_sig = sqlc.arg(header_sig);

-- name: SaveCSVMapping :exec
INSERT INTO csv_mappings (id, account_id, header_sig, mapping)
VALUES (sqlc.arg(id), sqlc.arg(account_id), sqlc.arg(header_sig), sqlc.arg(mapping))
ON CONFLICT (account_id, header_sig) DO UPDATE
SET mapping = excluded.mapping, updated_at = CURRENT_TIMESTAMP;

-- name: GetCSVDupCandidates :many
-- The fulfilled transactions moving account_id between since and until, as
-- what a CSV row may already be: its side (1 out, 2 in) and the amount it
-- moved the account by.
SELECT
    t.id,
    t.fulfilled_at,
    t.scheduled_to,
    CAST(COALESCE(t.import_hash, '') AS TEXT) AS import_hash,
    CAST(CASE
        WHEN t.to_account_id = sqlc.arg(account_id) THEN 2
        WHEN t.kind IN (2, 5) THEN 2 -- income, refund
        WHEN t.kind = 6 AND t.amount > 0 THEN 2 -- adjustment
        ELSE 1
    END AS INTEGER) AS side,
    CAST(ABS(IIF(t.to_account_id = sqlc.arg(account_id), COALESCE(t.to_amount, t.amount), t.amount)) AS FLOAT) AS moved,
    -- paid in another currency, or the received side of a transfer across
    -- currencies: its amount converted, the bank's may differ a little
    CAST(COALESCE(t.original_currency, '') != ''
        OR (t.to_account_id = sqlc.arg(account_id) AND t.to_amount IS NOT NULL AND t.to_amount != t.amount) AS BOOLEAN) AS paid_foreign,
    -- shown in the row's status popup
    CAST(COALESCE(t.description, '') AS TEXT) AS description,
    CAST(COALESCE(cp.name, '') AS TEXT) AS counterparty_name,
    CAST(COALESCE(c.name, '') AS TEXT) AS category_name,
    -- what updating it would change
    CAST(COALESCE(t.fx_fee, 0) AS FLOAT) AS fx_fee,
    CAST(COALESCE(t.original_currency, '') AS TEXT) AS original_currency,
    -- a row can update it (the import's checks): an expense, income or
    -- refund of the account itself
    CAST(t.account_id = sqlc.arg(account_id) AND t.kind IN (1, 2, 5) AS BOOLEAN) AS updatable,
    t.kind
FROM transactions AS t
LEFT JOIN counterparties AS cp ON cp.id = t.counterparty_id
LEFT JOIN categories AS c ON c.id = t.category_id
WHERE t.parent_id IS NULL AND (t.account_id = sqlc.arg(account_id) OR t.to_account_id = sqlc.arg(account_id))
    AND t.fulfilled_at IS NOT NULL
    AND t.scheduled_to >= sqlc.arg(since)
    AND t.scheduled_to < sqlc.arg(until)
ORDER BY t.scheduled_to;
