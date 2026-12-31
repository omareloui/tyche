package handler

import (
	"net/http"

	"github.com/a-h/templ"
	"go.uber.org/zap"

	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/web/views"
)

// txListChangedOOB renders, out of band, the parts of the transactions list
// a change to ids made stale (before: their snapshots from before it, nil
// for new ones), the whole list when the parts won't do, nothing off the
// transactions page.
func (h Handler) txListChangedOOB(w http.ResponseWriter, r *http.Request, before []*models.Transaction, ids ...string) error {
	if !onTxPage(r) {
		return nil
	}
	c, err := h.txListChanged(r, before, ids)
	if err != nil {
		return err
	}
	if err := renderToBody(w, r, c); err != nil {
		logger.FromCtx(r.Context()).Error("rendering transactions list units", zap.Error(err))
		return err
	}
	return nil
}

// txSnapshots are the transactions ids as they are, with their relatives
// (GetTransaction), to give txListChangedOOB as they were before a change
// to them; none off the transactions page, where the list isn't answered.
func (h Handler) txSnapshots(r *http.Request, ids ...string) ([]*models.Transaction, error) {
	if !onTxPage(r) {
		return nil, nil
	}
	txs := make([]*models.Transaction, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		tx, err := h.repo.GetTransaction(r.Context(), id)
		if err != nil {
			return nil, err
		}
		txs = append(txs, tx)
	}
	return txs, nil
}

// txListChangedAnswer is txListChangedOOB as the whole answer of an action
// on a row: nothing swapped in place (HX-Reswap none), all out of band. As
// it sets a header, call it before writing anything (e.g. balances OOB).
func (h Handler) txListChangedAnswer(w http.ResponseWriter, r *http.Request, before []*models.Transaction, ids ...string) (templ.Component, error) {
	w.Header().Set("HX-Reswap", "none")
	if !onTxPage(r) {
		return templ.NopComponent, nil
	}
	return h.txListChanged(r, before, ids)
}

// txListWholeAnswer is the whole loaded list out of band as the answer of
// an action, for changes the units can't follow (txListChangedAnswer).
func (h Handler) txListWholeAnswer(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	w.Header().Set("HX-Reswap", "none")
	if !onTxPage(r) {
		return templ.NopComponent, nil
	}
	list, err := h.loadedTxListData(r)
	if err != nil {
		return nil, err
	}
	return views.TransactionsListOOB(*list), nil
}

// txListChanged is the list's units for a change to ids, else the whole
// loaded list, out of band.
func (h Handler) txListChanged(r *http.Request, before []*models.Transaction, ids []string) (templ.Component, error) {
	l := logger.FromCtx(r.Context())
	list, err := h.loadedTxListData(r)
	if err != nil {
		return nil, err
	}
	if c, n := views.TxListUnits(r.Context(), *list, ids, before); n > 0 {
		l.Debug("rendered transactions list units", zap.Int("units", n))
		return c, nil
	}
	l.Debug("rendered transactions list units", zap.Bool("whole_list", true))
	return views.TransactionsListOOB(*list), nil
}

// TransactionsLoadedList answers the list as the page has it loaded (its
// filters, back to X-Tx-Until): what the page fetches when it can't place
// the units of a change (transactions.js).
func (h Handler) TransactionsLoadedList(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	return h.transactionsList(r)
}
