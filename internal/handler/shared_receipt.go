package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"go.uber.org/zap"

	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/receiptocr"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"github.com/omareloui/tyche/web/views/components"
)

// sharedReceiptCandidates is how many transactions the shared receipt's
// picker lists.
const sharedReceiptCandidates = 30

// SharedReceipt reads an image shared to the app (receipts.js posts it)
// and asks what it's for: a new transaction or one already there.
func (h Handler) SharedReceipt(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	scan, err := h.scanReceipt(w, r)
	var se errScan
	if errors.As(err, &se) {
		return views.SharedReceiptDrawer(&views.SharedReceiptData{Error: se.msg}), nil
	}
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	d := &views.SharedReceiptData{
		ReceiptID: scan.receiptID,
		ImageURL:  (&models.Receipt{ID: scan.receiptID, Hash: "new"}).URL(),
		Merchant:  strings.TrimSpace(scan.result.Merchant),
	}
	loc := h.userLocation(ctx)
	if day := scan.result.When(loc); !day.IsZero() {
		d.Day = day.Format("Mon, Jan 2")
	}
	if scan.result.Total != 0 {
		d.Total = h.receiptTotal(ctx, scan.result)
	}
	if d.Cands, err = h.receiptCandidates(ctx, scan.result, ""); err != nil {
		return nil, err
	}
	return views.SharedReceiptDrawer(d), nil
}

// SharedReceiptCandidates is the shared receipt's picker's list again,
// matching the search.
func (h Handler) SharedReceiptCandidates(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	rec, res, err := h.storedReceipt(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	cands, err := h.receiptCandidates(r.Context(), res, strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil {
		return nil, err
	}
	return views.SharedReceiptCandidates(rec.ID, cands), nil
}

// AttachReceiptToTx makes a shared receipt, already read, the transaction's:
// its lines replaced with the receipt's, its image linked. Answers nothing
// in place: the drawer closes, the list is re-rendered out of band and the
// transaction's details open (tx-open, transactions.js).
func (h Handler) AttachReceiptToTx(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	tx, err := h.editableTx(r)
	if err != nil {
		return nil, err
	}
	if tx.IsSub() || tx.HasSubs() {
		return nil, resperr.New(http.StatusUnprocessableEntity, models.ErrSubRescan.Error())
	}
	rec, res, err := h.storedReceipt(ctx, r.FormValue("receipt_id"))
	if err != nil {
		return nil, err
	}
	if rec.TransactionID.Valid && rec.TransactionID.String != tx.ID {
		return nil, resperr.New(http.StatusConflict, "This receipt went to another transaction already.")
	}
	items, warning, err := h.applyReceiptToTx(ctx, tx, res, rec.ID)
	if err != nil {
		if msg := subRefusal(err); msg != "" {
			return nil, resperr.New(http.StatusUnprocessableEntity, msg)
		}
		return nil, err
	}
	lines := []string{"Receipt added: " + txItemsCountNotice(len(items)) + "."}
	if warning != "" {
		lines = append(lines, warning)
	}
	// Before the list is written: headers go first.
	setHXTriggerJSON(w, map[string]any{
		drawerSavedEvent:      true,
		components.ToastEvent: map[string]any{"lines": lines},
		"tx-open":             tx.ID,
	})
	w.Header().Set("HX-Reswap", "none")
	if err := h.txListChangedOOB(w, r, []*models.Transaction{tx}, tx.ID); err != nil {
		return nil, err
	}
	logger.FromCtx(ctx).Info("attached a shared receipt", zap.String("receipt_id", rec.ID), zap.String("tx_id", tx.ID), zap.Int("items", len(items)))
	return templ.NopComponent, nil
}

// storedReceipt is a receipt read before, with what it read.
func (h Handler) storedReceipt(ctx context.Context, id string) (*storedReceiptRow, *receiptocr.Result, error) {
	if id == "" {
		return nil, nil, errs.ErrInvalidID
	}
	rec, err := h.repo.GetReceipt(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, resperr.New(http.StatusNotFound, "Receipt not found, share it again.")
	}
	if err != nil {
		return nil, nil, err
	}
	var res receiptocr.Result
	if rec.OcrJson == "" || json.Unmarshal([]byte(rec.OcrJson), &res) != nil {
		return nil, nil, resperr.New(http.StatusUnprocessableEntity, "This receipt wasn't read, share it again.")
	}
	return &storedReceiptRow{ID: rec.ID, TransactionID: rec.TransactionID}, &res, nil
}

type storedReceiptRow struct {
	ID            string
	TransactionID sql.NullString
}

// userLocation is the user's time zone, UTC when unknown.
func (h Handler) userLocation(ctx context.Context) *time.Location {
	loc, err := h.repo.GetTimezone(ctx)
	if err != nil || loc == nil {
		return time.UTC
	}
	return loc
}

// receiptTotal is the receipt's total as printed, in its currency when
// known, else the user's.
func (h Handler) receiptTotal(ctx context.Context, res *receiptocr.Result) string {
	cur := &getClaims(ctx).DefaultCurrency
	if code := strings.ToUpper(strings.TrimSpace(res.Currency)); code != "" && !strings.EqualFold(code, cur.String) {
		c, err := h.repo.GetCurrencyByString(ctx, code)
		if err != nil {
			return code + " " + formatItemAmount(res.Total)
		}
		cur = c
	}
	return cur.Format(res.Total)
}

// receiptCandidates are the expenses the receipt can go to (around its day,
// or matching q), the likely ones first (models.ReceiptLikely), then the
// ones without a receipt yet, each group closest to its day first.
func (h Handler) receiptCandidates(ctx context.Context, res *receiptocr.Result, q string) ([]views.SharedReceiptCandidate, error) {
	when := res.When(h.userLocation(ctx))
	day := h.userToday(ctx)
	if !when.IsZero() {
		day = time.Date(when.Year(), when.Month(), when.Day(), 0, 0, 0, 0, time.UTC)
	}
	txs, err := h.repo.GetReceiptTxCandidates(ctx, q, day, sharedReceiptCandidates)
	if err != nil {
		return nil, err
	}
	m := models.ReceiptMatch{Code: strings.ToUpper(strings.TrimSpace(res.Currency)), Printed: res.Total, Merchant: res.Merchant}
	if !when.IsZero() {
		m.Day = day
	}
	totals := h.receiptTotalsIn(ctx, res, day)
	cands := make([]views.SharedReceiptCandidate, len(txs))
	for i := range txs {
		m.Total = totals(&txs[i].Account.Currency)
		cands[i] = views.SharedReceiptCandidate{Tx: txs[i], Likely: models.ReceiptLikely(&txs[i], m)}
	}
	gap := func(t time.Time) float64 { return math.Abs(t.Sub(day).Hours()) }
	slices.SortStableFunc(cands, func(a, b views.SharedReceiptCandidate) int {
		if a.Likely != b.Likely {
			if a.Likely {
				return -1
			}
			return 1
		}
		if ar, br := a.Tx.Receipt != nil, b.Tx.Receipt != nil; ar != br {
			if br {
				return -1
			}
			return 1
		}
		if q != "" {
			return b.Tx.ScheduledTo.Compare(a.Tx.ScheduledTo)
		}
		ga, gb := gap(a.Tx.ScheduledTo), gap(b.Tx.ScheduledTo)
		switch {
		case ga < gb:
			return -1
		case ga > gb:
			return 1
		}
		return 0
	})
	return cands, nil
}

// receiptTotalsIn is the receipt's total in an account's currency: as is in
// its own (or when the receipt doesn't tell), else at day's rate, 0 without
// one. Memoized per currency.
func (h Handler) receiptTotalsIn(ctx context.Context, res *receiptocr.Result, day time.Time) func(*models.Currency) float64 {
	code := strings.ToUpper(strings.TrimSpace(res.Currency))
	memo := map[string]float64{}
	var printed *models.Currency
	looked := false
	return func(acc *models.Currency) float64 {
		if code == "" || strings.EqualFold(code, acc.String) {
			return res.Total
		}
		if v, ok := memo[acc.String]; ok {
			return v
		}
		if !looked {
			looked = true
			if c, err := h.repo.GetCurrencyByString(ctx, code); err == nil {
				printed = c
			}
		}
		v := 0.0
		if printed != nil {
			v, _ = h.estimateTxAmount(ctx, res.Total, printed, acc, day)
		}
		memo[acc.String] = v
		return v
	}
}
