package repository

// One-off: guesses the icons of the categories made before they had one
// (20261226000000_category_icons.sql). Delete this file once every tenant DB
// has been opened since it shipped: goose leaves its recorded version alone,
// and a DB it never ran on only keeps its categories on the tag icon.

import (
	"context"
	"database/sql"

	"github.com/omareloui/tyche/internal/models"
	"github.com/pressly/goose/v3"
)

const categoryIconsBackfillVersion = 20261226000001

func init() {
	tenantGoMigrations = append(tenantGoMigrations,
		goose.NewGoMigration(categoryIconsBackfillVersion, &goose.GoFunc{RunTx: backfillCategoryIcons}, nil))
}

// backfillCategoryIcons sets models.GuessCategoryIcon on the categories
// without an icon. Raw SQL only, so later query changes never touch it.
func backfillCategoryIcons(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM categories WHERE icon = ''`)
	if err != nil {
		return err
	}
	icons := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return err
		}
		if icon := models.GuessCategoryIcon(name); icon != "" {
			icons[id] = icon
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for id, icon := range icons {
		if _, err := tx.ExecContext(ctx, `UPDATE categories SET icon = ? WHERE id = ?`, icon, id); err != nil {
			return err
		}
	}
	return nil
}
