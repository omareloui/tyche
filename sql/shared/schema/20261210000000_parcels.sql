-- +goose Up
-- +goose StatementBegin
-- The parcels' tracking scraped from the carriers' sites (parceltrack), by
-- carrier and tracking number. No tenant: one check serves every user
-- tracking the number. status is a parceltrack.Status, events the
-- parceltrack.Event list as JSON (newest first). A parcel is checked again
-- while watch_until is ahead (bumped when a user looks at it) and it isn't
-- final; checked_at is the last attempt, error its failure (empty when it
-- worked), found_at the first time the carrier knew the number.
CREATE TABLE parcels (
    carrier VARCHAR NOT NULL,
    number VARCHAR NOT NULL,
    status VARCHAR NOT NULL DEFAULT 'not_found',
    events TEXT NOT NULL DEFAULT '[]',
    last_event_at DATETIME,
    checked_at DATETIME,
    found_at DATETIME,
    error VARCHAR NOT NULL DEFAULT '',
    watch_until DATETIME NOT NULL,
    created_at DATETIME NOT NULL,
    PRIMARY KEY (carrier, number)
) WITHOUT ROWID;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE parcels;
-- +goose StatementEnd
