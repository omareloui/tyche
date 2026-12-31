package views

import (
	"context"
	"slices"
	"time"

	"github.com/a-h/templ"

	"github.com/omareloui/tyche/internal/models"
)

// txUpcomingGroupsID is the upcoming groups' wrapper, always in a list that
// isn't empty: what the newest month comes after.
const txUpcomingGroupsID = "tx-upcoming-groups"

func txMonthID(from time.Time) string     { return "tx-month-" + from.Format(time.DateOnly) }
func txMonthHeadID(from time.Time) string { return "tx-month-head-" + from.Format(time.DateOnly) }
func txDayID(day time.Time) string        { return "tx-day-" + day.Format(time.DateOnly) }

// txUnit marks an element as an out of band unit of the list. after is the
// id of the element it goes right after when the page doesn't have it yet:
// the one above it, the list being newest first (the newer day of its
// month, or its month's header; the newer month, or the upcoming groups).
// transactions.js applies the units.
func txUnit(after string) templ.Attributes {
	a := templ.Attributes{"data-tx-unit": true, "hx-swap-oob": "true"}
	if after != "" {
		a["data-tx-after"] = after
	}
	return a
}

// txUntilAttrs make the list's depth (txUntil) sent out of band a unit,
// which transactions.js patches in without the swap's attributes (htmx
// leaves hx-swap-oob on what it swaps in).
func txUntilAttrs(oob bool) templ.Attributes {
	if !oob {
		return nil
	}
	return txUnit("")
}

// TxListUnits are the parts of the loaded list made stale by a change to
// the transactions ids (before: their snapshots from before it, nil for new
// ones), out of band: the review banner's slot, the summary's when
// filtered, the upcoming groups when touched, then for each month touched
// its header and touched days (the whole month when all its rows are
// touched), a gone marker for a month or day left empty. units is how many,
// 0 when only the whole list will do: it's empty, every row is touched, or
// the units would hold most of its rows (e.g. a bulk edit of all of them).
func TxListUnits(ctx context.Context, d TxListData, ids []string, before []*models.Transaction) (c templ.Component, units int) {
	if d.Page == nil {
		return nil, 0
	}
	l := buildTxList(ctx, d.Page, d.Def)
	if l.Empty {
		return nil, 0
	}

	touched := map[string]bool{}
	add := func(id string) {
		if id != "" {
			touched[id] = true
		}
	}
	for _, id := range ids {
		add(id)
	}
	// The touched ones as they were and their relatives nested in them,
	// which the change may have moved, dropped or made rows of their own
	// (it got deleted).
	var was []*models.Transaction
	for _, b := range before {
		if b == nil {
			continue
		}
		was = append(was, b)
		if b.TransferPair != nil {
			was = append(was, b.TransferPair)
		}
		for _, rs := range [][]models.Transaction{b.Reimbursements, b.BoughtBy, b.Subs} {
			for i := range rs {
				was = append(was, &rs[i])
			}
		}
	}
	for _, b := range was {
		add(b.ID)
		add(b.ParentID)
		add(b.ReimbursesID)
		add(b.TransferPairID)
		add(b.BoughtForID)
	}
	// A row shows (or nests) its relatives: linked when any of them is
	// touched.
	linked := func(tx *models.Transaction) bool {
		if touched[tx.ID] || touched[tx.ParentID] || touched[tx.ReimbursesID] || touched[tx.TransferPairID] || touched[tx.BoughtForID] {
			return true
		}
		if tx.TransferPair != nil && touched[tx.TransferPair.ID] {
			return true
		}
		for _, rs := range [][]models.Transaction{tx.Reimbursements, tx.BoughtBy, tx.Subs} {
			for i := range rs {
				if touched[rs[i].ID] {
					return true
				}
			}
		}
		return false
	}
	// A goal's rows show its progress, which any of them moves: touched
	// when one of the goal's is (as it was, or is now).
	goals := map[string]bool{}
	addGoal := func(tx *models.Transaction) {
		for _, t := range []*models.Transaction{tx, tx.TransferPair} {
			if t != nil && t.Goal != nil {
				goals[t.Goal.ID] = true
			}
		}
	}
	for _, b := range was {
		addGoal(b)
	}
	for _, g := range []*txUpcomingGroup{&l.ThisMonth, &l.Later} {
		for i := range g.Txs {
			if linked(&g.Txs[i]) {
				addGoal(&g.Txs[i])
			}
		}
	}
	for _, m := range l.Months {
		for _, dd := range m.Days {
			for i := range dd.Txs {
				if linked(&dd.Txs[i]) {
					addGoal(&dd.Txs[i])
				}
			}
		}
	}
	rowTouched := func(tx *models.Transaction) bool {
		if linked(tx) {
			return true
		}
		for _, t := range []*models.Transaction{tx, tx.TransferPair} {
			if t != nil && t.Goal != nil && goals[t.Goal.ID] {
				return true
			}
		}
		return false
	}

	rows, hit := 0, 0
	upcoming := false
	for _, g := range []*txUpcomingGroup{&l.ThisMonth, &l.Later} {
		for i := range g.Txs {
			rows++
			if rowTouched(&g.Txs[i]) {
				hit++
				upcoming = true
			}
		}
	}
	days := map[time.Time]bool{}
	monthAll := map[time.Time]bool{}
	for _, m := range l.Months {
		all := true
		for _, dd := range m.Days {
			for i := range dd.Txs {
				rows++
				if rowTouched(&dd.Txs[i]) {
					hit++
					days[dd.Day] = true
				} else {
					all = false
				}
			}
		}
		monthAll[m.Period.From] = all
	}
	// Everything touched: the list was empty or tiny, its empty state may
	// flip.
	if hit == rows {
		return nil, 0
	}
	// Where the touched ones were, to drop them from there.
	for _, b := range was {
		if b.FulfilledAt.IsZero() {
			upcoming = true
		} else {
			days[dateOf(b.ScheduledTo)] = true
		}
	}

	// The units re-send whole days (and the upcoming groups): past half the
	// list, the whole of it is about as big.
	unitRows := 0
	if upcoming {
		unitRows += len(l.ThisMonth.Txs) + len(l.Later.Txs)
	}
	for _, m := range l.Months {
		for _, dd := range m.Days {
			if days[dd.Day] {
				unitRows += len(dd.Txs)
			}
		}
	}
	if unitRows*2 > rows {
		return nil, 0
	}

	var cs []templ.Component
	cs = append(cs, txReviewSlot(&d, txUnit("")))
	if !d.Filter.IsZero() {
		cs = append(cs, txSummarySlot(&d, txUnit("")))
	}
	if upcoming {
		cs = append(cs, txUpcoming(&l, &d, txUnit("")))
	}

	// The touched days by month, newest first like the list.
	byMonth := map[time.Time][]time.Time{}
	for day := range days {
		from := d.Page.MonthStart.Of(day).From
		byMonth[from] = append(byMonth[from], day)
	}
	months := make([]time.Time, 0, len(byMonth))
	for from := range byMonth {
		months = append(months, from)
	}
	newestFirst := func(a, b time.Time) int { return b.Compare(a) }
	slices.SortFunc(months, newestFirst)

	for _, from := range months {
		mi := slices.IndexFunc(l.Months, func(m txMonth) bool { return m.Period.From.Equal(from) })
		if mi < 0 {
			cs = append(cs, txGoneUnit(txMonthID(from)))
			continue
		}
		m := &l.Months[mi]
		if monthAll[from] {
			after := txUpcomingGroupsID
			if mi > 0 {
				after = txMonthID(l.Months[mi-1].Period.From)
			}
			cs = append(cs, txMonthSection(m, d.Def, txUnit(after)))
			continue
		}
		cs = append(cs, txMonthHead(m, d.Def, txUnit("")))
		mdays := byMonth[from]
		slices.SortFunc(mdays, newestFirst)
		for _, day := range mdays {
			di := slices.IndexFunc(m.Days, func(x txDay) bool { return x.Day.Equal(day) })
			if di < 0 {
				cs = append(cs, txGoneUnit(txDayID(day)))
				continue
			}
			after := txMonthHeadID(from)
			if di > 0 {
				after = txDayID(m.Days[di-1].Day)
			}
			cs = append(cs, txDaySection(&m.Days[di], d.Def, txUnit(after)))
		}
	}

	units = len(cs)
	cs = append(cs, txUntil(d.Page, true))
	return templ.Join(cs...), units
}
