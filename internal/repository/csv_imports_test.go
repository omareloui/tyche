package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/csvimport"
	"github.com/omareloui/tyche/internal/queries"
)

// TestPurgeKeepsLatestPDFRead checks the daily purge of pending imports
// keeps the latest read of each PDF (the cache reading it again reuses)
// unless another import holds its rows, and still drops pending CSVs.
func TestPurgeKeepsLatestPDFRead(t *testing.T) {
	ctx := context.Background()
	db, q := splitTestDB(t)
	old := "2026-01-01 10:00:00"
	for _, stmt := range []string{
		"PRAGMA foreign_keys = OFF",
		// a CSV never imported
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, created_at) VALUES ('01A', 'acc', 'a.csv', x'00', '{}', 1, '" + old + "')",
		// a PDF read twice, never imported: the latest kept
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, source_kind, source_hash, created_at) VALUES ('01B', 'acc', 'b.pdf', x'00', '{}', 1, 'pdf', 'hb', '" + old + "')",
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, source_kind, source_hash, created_at) VALUES ('01C', 'acc', 'b.pdf', x'00', '{}', 1, 'pdf', 'hb', '" + old + "')",
		// a PDF imported, read again later: the imported one holds its rows
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, source_kind, source_hash, status, created_at) VALUES ('01D', 'acc', 'd.pdf', x'00', '{}', 1, 'pdf', 'hd', 'imported', '" + old + "')",
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count, source_kind, source_hash, created_at) VALUES ('01E', 'acc', 'd.pdf', x'00', '{}', 1, 'pdf', 'hd', '" + old + "')",
		"PRAGMA foreign_keys = ON",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	purgePendingCSVImports(ctx, q, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))

	rows, err := db.Query("SELECT id FROM csv_imports ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if want := []string{"01C", "01D"}; !slices.Equal(ids, want) {
		t.Errorf("left %v, want %v", ids, want)
	}
}

// TestTxImportRow checks a transaction keeps the row it was imported from,
// read back with its import.
func TestTxImportRow(t *testing.T) {
	ctx := context.Background()
	db, q := splitTestDB(t)
	for _, stmt := range []string{
		"PRAGMA foreign_keys = OFF",
		"INSERT INTO csv_imports (id, account_id, file_name, content, mapping, row_count) VALUES ('01A', 'acc', 'a.csv', x'00', CAST('{}' AS BLOB), 1)",
		"INSERT INTO transactions (id, account_id, amount, kind, scheduled_to) VALUES ('t1', 'acc', 10, 1, CURRENT_TIMESTAMP)",
		"PRAGMA foreign_keys = ON",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	raw := &csvimport.RawRow{Line: 4, Cells: []csvimport.RawCell{{Name: "Date", Value: "05/11/2026"}}}
	if err := q.SetTransactionImport(ctx, queries.SetTransactionImportParams{
		ID: "t1", ImportID: sql.NullString{String: "01A", Valid: true}, ImportHash: sql.NullString{String: "h", Valid: true}, ImportRow: rawRowJSON(raw),
	}); err != nil {
		t.Fatal(err)
	}
	row, err := q.GetTransactionImportRow(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	var got csvimport.RawRow
	if err := json.Unmarshal([]byte(row.ImportRow.String), &got); err != nil {
		t.Fatal(err)
	}
	if got.Line != 4 || len(got.Cells) != 1 || got.Cells[0] != raw.Cells[0] || row.FileName != "a.csv" || row.ImportHash != "h" {
		t.Errorf("got %+v / %+v", got, row)
	}
	if raw, err := q.GetTransactionImportRowJSON(ctx, "t1"); err != nil || !raw.Valid {
		t.Errorf("GetTransactionImportRowJSON = %v, %v", raw, err)
	}
}
