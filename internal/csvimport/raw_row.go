package csvimport

import (
	"strconv"
	"strings"
	"time"
)

// RawRow is a file's row as read, kept on the transaction imported from it.
type RawRow struct {
	// Line is the row's (Row.Line).
	Line  int       `json:"line"`
	Cells []RawCell `json:"cells"`
}

// RawCell is a row's cell: its column's name (the header's, else "Column
// N") and its value as written.
type RawCell struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// RawRowOf is the record of the data row at line (Row.Line), nil when
// there's none.
func RawRowOf(recs [][]string, m *Mapping, line int) *RawRow {
	first := m.SkipRows + 1
	if m.HasHeader {
		first++
	}
	data := m.DataRows(recs)
	i := line - first
	if i < 0 || i >= len(data) {
		return nil
	}
	header := m.Header(recs)
	row := &RawRow{Line: line, Cells: make([]RawCell, len(data[i]))}
	for c, v := range data[i] {
		name := ""
		if c < len(header) {
			name = strings.TrimSpace(header[c])
		}
		if name == "" {
			name = "Column " + strconv.Itoa(c+1)
		}
		row.Cells[c] = RawCell{Name: name, Value: strings.TrimSpace(v)}
	}
	return row
}

// FindRawRow reads the records again with m for the row of hash
// (Row.Hash), for the transactions imported before their row was kept; nil
// when no row has it (the mapping changed since).
func FindRawRow(recs [][]string, m *Mapping, accountID, hash string, today time.Time) *RawRow {
	for _, r := range ParseRows(recs, m, accountID, today) {
		if r.Hash == hash {
			return RawRowOf(recs, m, r.Line)
		}
	}
	return nil
}
