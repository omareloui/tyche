package repository

import (
	"context"
	"path/filepath"
	"testing"
)

// TestCategoryIconsBackfill guesses the icons of the categories made before
// they had one, leaving the ones without a match on the tag.
func TestCategoryIconsBackfill(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join("..", "..", migrationsDir)
	db, err := openDB(filepath.Join(t.TempDir(), "t.sqlite"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	p, err := newMigrationProvider(db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, categoryIconsBackfillVersion-2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO categories (id, name, color, kinds) VALUES
		('g', 'Groceries', 'green', '[1]'), ('v', 'Visa fees', 'red', '[1]'), ('m', 'Misc', 'gray', '[1]')`); err != nil {
		t.Fatal(err)
	}
	if err := migrateTenantDB(ctx, db, dir); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]string{"g": "basket", "v": "passport", "m": ""} {
		var icon string
		if err := db.QueryRow("SELECT icon FROM categories WHERE id = ?", id).Scan(&icon); err != nil {
			t.Fatal(err)
		}
		if icon != want {
			t.Errorf("category %s icon = %q, want %q", id, icon, want)
		}
	}
}
