-- +goose Up
-- +goose StatementBegin
-- The zakat calculator's settings, a single row (id 1): the nisab's metal
-- (models.ZakatNisabBasis), the Hijri day zakat falls due each year
-- (hawl_month, hawl_day; 0 = not set), the category zakat paid is recorded
-- in, and prefs (models.ZakatPrefs as JSON: the rulings followed, the lines
-- left out or typed over, extra amounts).
CREATE TABLE zakat_settings (
    id INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
    nisab_basis VARCHAR NOT NULL DEFAULT 'silver',
    hawl_month INT NOT NULL DEFAULT 0,
    hawl_day INT NOT NULL DEFAULT 0,
    category_id VARCHAR REFERENCES categories (id) ON DELETE SET NULL,
    prefs JSON NOT NULL DEFAULT '{}',
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
-- A year's zakat locked on its due day (due_on, the Hijri year hijri_year):
-- the wealth, nisab and zakat due then in currency_id, and the lines as
-- counted (models.ZakatLine as JSON). Payments are the category's expenses,
-- spread over the years oldest first.
CREATE TABLE zakat_years (
    id VARCHAR UNIQUE NOT NULL PRIMARY KEY,
    hijri_year INT UNIQUE NOT NULL,
    due_on DATE NOT NULL,
    currency_id VARCHAR NOT NULL REFERENCES currencies (id),
    wealth FLOAT NOT NULL,
    nisab FLOAT NOT NULL,
    due FLOAT NOT NULL,
    lines JSON NOT NULL DEFAULT '[]',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE zakat_years;
DROP TABLE zakat_settings;
-- +goose StatementEnd
