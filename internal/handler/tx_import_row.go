package handler

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"github.com/omareloui/tyche/internal/csvimport"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/internal/statementocr"
	"github.com/omareloui/tyche/web/views"
)

// GetTxImportRow answers the popup of an imported transaction's "Imported"
// chip: the file's row it was read from (hide=1 blurs its cells, like the
// row's amount). Transactions imported before rows were kept find it again
// in the import's file by their row's hash.
func (h Handler) GetTxImportRow(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	res, err := h.repo.GetTxImportRow(ctx, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Not imported")
	}
	if err != nil {
		return nil, err
	}
	if res.Row == nil && res.Hash != "" && res.Import.Content != nil {
		res.Row = findImportRow(res.Import, res.Hash, h.userToday(ctx))
	}
	return views.TxImportRow(res.Import, res.Row, r.URL.Query().Get("hide") == "1"), nil
}

// findImportRow is the row of the import's file with hash, read with the
// import's mapping (a PDF's rows with their fixed one), nil when none has it.
func findImportRow(imp *csvimport.Import, hash string, today time.Time) *csvimport.RawRow {
	recs, delim, err := csvimport.Read(imp.Content, imp.Mapping.Delimiter)
	if err != nil {
		return nil
	}
	m := imp.Mapping
	if imp.Source == csvimport.SourcePDF {
		preset := statementocr.PresetMapping()
		m = statementocr.PresetMappingFor(preset.Columns(recs))
	}
	m.Delimiter = delim
	return csvimport.FindRawRow(recs, &m, imp.AccountID, hash, today)
}
