package csvimport

import "testing"

func TestRawRows(t *testing.T) {
	data := "Account statement\nAccount;1234\n\nPosting Date;Description;Debit;Credit;Balance\n" +
		"05/11/2026;POS CARREFOUR MAADI;1.250,50;;10.000,00\n" +
		"06/11/2026;SALARY;;20.000,00;30.000,00;extra\n"
	recs, delim, err := Read([]byte(data), "")
	if err != nil {
		t.Fatal(err)
	}
	m := Guess(recs, delim)
	rows := ParseRows(recs, &m, "acc", today)

	raw := RawRowOf(recs, &m, rows[0].Line)
	if raw == nil || raw.Line != 4 || len(raw.Cells) != 5 ||
		raw.Cells[0] != (RawCell{"Posting Date", "05/11/2026"}) || raw.Cells[2] != (RawCell{"Debit", "1.250,50"}) || raw.Cells[3].Value != "" {
		t.Fatalf("RawRowOf = %+v", raw)
	}
	// a cell past the header's columns is named by its place
	if raw := FindRawRow(recs, &m, "acc", rows[1].Hash, today); raw == nil || raw.Line != 5 || raw.Cells[5] != (RawCell{"Column 6", "extra"}) {
		t.Fatalf("FindRawRow = %+v", raw)
	}
	if raw := FindRawRow(recs, &m, "other", rows[1].Hash, today); raw != nil {
		t.Fatalf("FindRawRow of another account = %+v, want nil", raw)
	}
	if RawRowOf(recs, &m, 3) != nil || RawRowOf(recs, &m, 6) != nil {
		t.Fatal("RawRowOf out of the data rows, want nil")
	}
}
