-- name: WatchParcel :exec
-- Starts tracking the parcel, or keeps watching it until watch_until.
INSERT INTO parcels (carrier, number, watch_until, created_at)
VALUES (sqlc.arg(carrier), sqlc.arg(number), sqlc.arg(watch_until), sqlc.arg(created_at))
ON CONFLICT (carrier, number) DO UPDATE SET watch_until = MAX(parcels.watch_until, excluded.watch_until);

-- name: GetParcel :one
SELECT * FROM parcels WHERE carrier = sqlc.arg(carrier) AND number = sqlc.arg(number);

-- name: GetParcelsOfNumbers :many
-- The parcels with any of the numbers (the caller keeps its carriers').
SELECT * FROM parcels WHERE number IN (sqlc.slice(numbers));

-- name: SaveParcelCheck :exec
-- A check that worked: the tracking as the carrier shows it now.
UPDATE parcels SET
    status = sqlc.arg(status),
    events = sqlc.arg(events),
    last_event_at = sqlc.narg(last_event_at),
    checked_at = sqlc.arg(checked_at),
    found_at = COALESCE(found_at, sqlc.narg(found_at)),
    error = ''
WHERE carrier = sqlc.arg(carrier) AND number = sqlc.arg(number);

-- name: SaveParcelFailure :exec
-- A check that failed: the tracking stays as it was.
UPDATE parcels SET checked_at = sqlc.arg(checked_at), error = sqlc.arg(error)
WHERE carrier = sqlc.arg(carrier) AND number = sqlc.arg(number);

-- name: ListParcelsToCheck :many
-- The watched parcels that aren't final (parceltrack.Status.Final), never checked
-- or checked by checked_before, oldest check first. The caller drops the
-- ones not due yet by their own status.
SELECT * FROM parcels
WHERE watch_until > sqlc.arg(now)
    AND status NOT IN ('delivered', 'returned')
    AND (checked_at IS NULL OR checked_at <= sqlc.arg(checked_before))
ORDER BY checked_at IS NOT NULL, checked_at
LIMIT sqlc.arg(lim);
