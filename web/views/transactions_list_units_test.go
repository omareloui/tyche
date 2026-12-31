package views

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/models"
)

var unitsCur = models.Currency{String: "EGP"}

func unitsDay(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// unitsTx is a fulfilled expense on day (YYYY-MM-DD).
func unitsTx(id, day string) models.Transaction {
	d := unitsDay(day)
	return models.Transaction{ID: id, Kind: models.ExpenseTxKind, Amount: 10, ScheduledTo: d, FulfilledAt: d, Account: models.Account{Currency: unitsCur}}
}

// unitsScheduled is an expense due days from now, not fulfilled.
func unitsScheduled(id string, days int) models.Transaction {
	d := dateOf(time.Now()).AddDate(0, 0, days)
	return models.Transaction{ID: id, Kind: models.ExpenseTxKind, Amount: 10, ScheduledTo: d, Account: models.Account{Currency: unitsCur}}
}

// unitsData is a list of upcoming and history, padded with an untouched
// older month so the units of a change stay under half of it.
func unitsData(upcoming []models.Transaction, history ...models.Transaction) TxListData {
	for i := range 20 {
		history = append(history, unitsTx(fmt.Sprint("pad", i), fmt.Sprintf("2026-01-%02d", 20-i)))
	}
	return unitsBare(upcoming, history...)
}

// unitsBare is a list of just upcoming and history.
func unitsBare(upcoming []models.Transaction, history ...models.Transaction) TxListData {
	return TxListData{
		Page: &models.TxPage{Upcoming: upcoming, History: history, MonthStart: models.MonthStart(1)},
		Def:  &unitsCur,
	}
}

func renderUnits(t *testing.T, d TxListData, ids []string, before ...*models.Transaction) (string, int) {
	t.Helper()
	c, n := TxListUnits(context.Background(), d, ids, before)
	if n == 0 {
		return "", 0
	}
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String(), n
}

// unitTag is the opening tag of the element with id, "" when none.
func unitTag(html, id string) string {
	return regexp.MustCompile(`<[a-z0-9]+ [^>]*id="` + regexp.QuoteMeta(id) + `"[^>]*>`).FindString(html)
}

func wantUnit(t *testing.T, html, id string, attrs ...string) {
	t.Helper()
	tag := unitTag(html, id)
	if tag == "" {
		t.Errorf("no unit %s", id)
		return
	}
	if !strings.Contains(tag, "data-tx-unit") {
		t.Errorf("%s isn't a unit: %s", id, tag)
	}
	for _, a := range attrs {
		if !strings.Contains(tag, a) {
			t.Errorf("%s lacks %s: %s", id, a, tag)
		}
	}
}

func noUnit(t *testing.T, html, id string) {
	t.Helper()
	if unitTag(html, id) != "" {
		t.Errorf("unexpected unit %s", id)
	}
}

func TestTxListUnitsReviewToggled(t *testing.T) {
	a, b, c := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12"), unitsTx("c", "2026-09-03")
	d := unitsData(nil, a, b, c)
	html, n := renderUnits(t, d, []string{"b"}, &b)
	if n == 0 {
		t.Fatal("want units")
	}
	wantUnit(t, html, "tx-review-slot")
	wantUnit(t, html, "tx-month-head-2026-10-01")
	wantUnit(t, html, "tx-day-2026-10-12", `data-tx-after="tx-day-2026-10-20"`)
	noUnit(t, html, "tx-day-2026-10-20")
	noUnit(t, html, "tx-month-2026-09-01")
	noUnit(t, html, "tx-upcoming-groups")
	noUnit(t, html, "tx-summary-slot")
	if strings.Contains(html, `id="tx-list"`) {
		t.Error("units hold the whole list")
	}
	// The depth goes as a unit, patched in without hx-swap-oob.
	wantUnit(t, html, "tx-until")
}

func TestTxListUnitsDateMovedInMonth(t *testing.T) {
	a, b, c := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12"), unitsTx("c", "2026-10-05")
	// b moved from the 12th to the 15th.
	moved := b
	moved.ScheduledTo, moved.FulfilledAt = unitsDay("2026-10-15"), unitsDay("2026-10-15")
	html, _ := renderUnits(t, unitsData(nil, a, moved, c), []string{"b"}, &b)
	wantUnit(t, html, "tx-day-2026-10-15", `data-tx-after="tx-day-2026-10-20"`)
	wantUnit(t, html, "tx-day-2026-10-12", "data-tx-gone")
	noUnit(t, html, "tx-day-2026-10-05")
	// Newest first.
	if strings.Index(html, "tx-day-2026-10-15") > strings.Index(html, "tx-day-2026-10-12") {
		t.Error("days out of order")
	}
}

func TestTxListUnitsFirstDayOfMonth(t *testing.T) {
	a, b := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12")
	moved := b
	moved.ScheduledTo, moved.FulfilledAt = unitsDay("2026-10-25"), unitsDay("2026-10-25")
	html, _ := renderUnits(t, unitsData(nil, moved, a), []string{"b"}, &b)
	wantUnit(t, html, "tx-day-2026-10-25", `data-tx-after="tx-month-head-2026-10-01"`)
}

func TestTxListUnitsMovedToNewMonth(t *testing.T) {
	a, b, c := unitsTx("a", "2026-11-20"), unitsTx("b", "2026-11-12"), unitsTx("c", "2026-09-03")
	// b moved into October, which had nothing.
	moved := b
	moved.ScheduledTo, moved.FulfilledAt = unitsDay("2026-10-08"), unitsDay("2026-10-08")
	html, _ := renderUnits(t, unitsData(nil, a, moved, c), []string{"b"}, &b)
	wantUnit(t, html, "tx-month-2026-10-01", `data-tx-after="tx-month-2026-11-01"`)
	wantUnit(t, html, "tx-day-2026-11-12", "data-tx-gone")
	wantUnit(t, html, "tx-month-head-2026-11-01")
	// The month's days ride in it, not units of their own.
	if tag := unitTag(html, "tx-day-2026-10-08"); strings.Contains(tag, "data-tx-unit") {
		t.Errorf("day of a whole month is a unit: %s", tag)
	}
}

func TestTxListUnitsNewestMonthAfterUpcoming(t *testing.T) {
	a, b := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12")
	moved := b
	moved.ScheduledTo, moved.FulfilledAt = unitsDay("2026-11-02"), unitsDay("2026-11-02")
	html, _ := renderUnits(t, unitsData(nil, moved, a), []string{"b"}, &b)
	wantUnit(t, html, "tx-month-2026-11-01", `data-tx-after="tx-upcoming-groups"`)
}

func TestTxListUnitsLastOfMonthGone(t *testing.T) {
	a, b := unitsTx("a", "2026-11-20"), unitsTx("b", "2026-10-12")
	moved := b
	moved.ScheduledTo, moved.FulfilledAt = unitsDay("2026-11-21"), unitsDay("2026-11-21")
	html, _ := renderUnits(t, unitsData(nil, moved, a), []string{"b"}, &b)
	wantUnit(t, html, "tx-month-2026-10-01", "data-tx-gone")
	wantUnit(t, html, "tx-day-2026-11-21", `data-tx-after="tx-month-head-2026-11-01"`)
}

func TestTxListUnitsLeftFilter(t *testing.T) {
	a, b, c := unitsTx("a", "2026-10-12"), unitsTx("b", "2026-10-12"), unitsTx("c", "2026-10-05")
	d := unitsData(nil, a, c)
	d.Filter = models.ParseTxFilter(url.Values{models.TxFilterCategory: {"food"}})
	d.Summary = &models.TxSummary{Count: 2}
	// b's category changed: it's out of the filtered list.
	html, _ := renderUnits(t, d, []string{"b"}, &b)
	wantUnit(t, html, "tx-day-2026-10-12")
	wantUnit(t, html, "tx-summary-slot")
	day := html[strings.Index(html, `id="tx-day-2026-10-12"`):]
	if strings.Contains(day, TxRowID("b")) || !strings.Contains(day, TxRowID("a")) {
		t.Error("the day should hold a without b")
	}
}

func TestTxListUnitsUpcoming(t *testing.T) {
	s, a := unitsScheduled("s", 1), unitsTx("a", "2026-10-12")
	html, _ := renderUnits(t, unitsData([]models.Transaction{s}, a), []string{"s"}, &s)
	wantUnit(t, html, "tx-upcoming-groups")
	noUnit(t, html, "tx-month-head-2026-10-01")
}

func TestTxListUnitsFulfilled(t *testing.T) {
	s, a := unitsScheduled("s", 1), unitsTx("a", "2026-10-12")
	other := unitsScheduled("o", 2)
	done := unitsTx("s", "2026-10-14")
	html, _ := renderUnits(t, unitsData([]models.Transaction{other}, done, a), []string{"s"}, &s)
	wantUnit(t, html, "tx-upcoming-groups")
	wantUnit(t, html, "tx-day-2026-10-14", `data-tx-after="tx-month-head-2026-10-01"`)
}

func TestTxListUnitsPartners(t *testing.T) {
	exp, inc, other := unitsTx("e", "2026-10-12"), unitsTx("i", "2026-10-20"), unitsTx("o", "2026-10-05")
	inc.Kind, inc.ReimbursesID = models.IncomeTxKind, "e"
	exp.Reimbursements = []models.Transaction{inc}
	// The reimbursing income touched: the expense's day too (its breakdown).
	html, _ := renderUnits(t, unitsData(nil, inc, exp, other), []string{"i"}, &inc)
	wantUnit(t, html, "tx-day-2026-10-20")
	wantUnit(t, html, "tx-day-2026-10-12")
	noUnit(t, html, "tx-day-2026-10-05")
}

func TestTxListUnitsWholeList(t *testing.T) {
	a, b := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12")
	if _, n := renderUnits(t, unitsBare(nil, a, b), []string{"a", "b"}, &a, &b); n != 0 {
		t.Error("all rows touched: want the whole list")
	}
	if _, n := renderUnits(t, unitsBare(nil), []string{"a"}); n != 0 {
		t.Error("empty list: want the whole list")
	}
	// One row touched, but its day holds most of the list.
	var rows []models.Transaction
	for i := range 10 {
		rows = append(rows, unitsTx(fmt.Sprint("t", i), "2026-10-12"))
	}
	rows = append(rows, unitsTx("x", "2026-10-01"), unitsTx("y", "2026-09-01"))
	if _, n := renderUnits(t, unitsBare(nil, rows...), []string{"t0"}); n != 0 {
		t.Error("units holding most of the list: want the whole list")
	}
}

// A bulk edit of many rows in a few days of a long list gets units.
func TestTxListUnitsManyInFewDays(t *testing.T) {
	var rows []models.Transaction
	var ids []string
	for i := range 40 {
		rows = append(rows, unitsTx(fmt.Sprint("t", i), "2026-10-12"))
		ids = append(ids, fmt.Sprint("t", i))
	}
	rows = append(rows, unitsTx("o", "2026-10-03"))
	for i := range 60 {
		rows = append(rows, unitsTx(fmt.Sprint("u", i), fmt.Sprintf("2026-09-%02d", 28-i*27/59)))
	}
	html, n := renderUnits(t, unitsBare(nil, rows...), ids)
	if n == 0 {
		t.Fatal("want units")
	}
	wantUnit(t, html, "tx-day-2026-10-12")
	noUnit(t, html, "tx-month-head-2026-09-01")
}

func TestTxListUnitsSummarySlot(t *testing.T) {
	a, b := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12")
	html, _ := renderUnits(t, unitsData(nil, a, b), []string{"b"}, &b)
	noUnit(t, html, "tx-summary-slot")
}

// The whole list renders its empty slots with nothing in them (no gap in
// its grid, empty:hidden).
func TestTxListEmptySlots(t *testing.T) {
	var buf bytes.Buffer
	if err := TxList(unitsData(nil, unitsTx("a", "2026-10-20"))).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="tx-review-slot" class="empty:hidden"></div>`, `id="tx-summary-slot" class="empty:hidden"></div>`, `id="tx-upcoming-groups" class="grid grid-cols-1 gap-3 empty:hidden"></div>`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
}

// A goal's rows show its progress: touching one touches the others.
func TestTxListUnitsGoalRows(t *testing.T) {
	gl := &models.Goal{ID: "g", Name: "Car"}
	a, b, other := unitsTx("a", "2026-10-20"), unitsTx("b", "2026-10-12"), unitsTx("o", "2026-10-05")
	a.Goal, b.Goal = gl, gl
	html, _ := renderUnits(t, unitsData(nil, a, b, other), []string{"a"}, &a)
	wantUnit(t, html, "tx-day-2026-10-20")
	wantUnit(t, html, "tx-day-2026-10-12")
	noUnit(t, html, "tx-day-2026-10-05")

	// A deleted deposit (only its snapshot left) touches the goal's others.
	html, _ = renderUnits(t, unitsData(nil, b, other), []string{"a"}, &a)
	wantUnit(t, html, "tx-day-2026-10-12")
	wantUnit(t, html, "tx-day-2026-10-20", "data-tx-gone")
}

// Unpairing a transfer: the incoming leg, nested in the outgoing one's row
// before, gets a row of its own on its day.
func TestTxListUnitsPairSplit(t *testing.T) {
	out, in, other := unitsTx("o", "2026-10-12"), unitsTx("n", "2026-10-20"), unitsTx("x", "2026-10-05")
	in.Kind = models.IncomeTxKind
	was := out
	was.TransferPairID, was.TransferPair = "n", &models.Transaction{ID: "n", Kind: models.IncomeTxKind, TransferPairID: "o", ScheduledTo: in.ScheduledTo, FulfilledAt: in.FulfilledAt}
	html, n := renderUnits(t, unitsData(nil, in, out, other), []string{"o"}, &was)
	if n == 0 {
		t.Fatal("want units")
	}
	wantUnit(t, html, "tx-day-2026-10-12")
	wantUnit(t, html, "tx-day-2026-10-20", `data-tx-after="tx-month-head-2026-10-01"`)
	noUnit(t, html, "tx-day-2026-10-05")
}

// Pairing a transfer: the incoming leg leaves its day for the outgoing
// one's row.
func TestTxListUnitsPairLinked(t *testing.T) {
	out, in, other := unitsTx("o", "2026-10-12"), unitsTx("n", "2026-10-20"), unitsTx("x", "2026-10-05")
	in.Kind = models.IncomeTxKind
	wasOut, wasIn := out, in
	paired := out
	paired.TransferPairID = "n"
	nested := in
	nested.TransferPairID = "o"
	paired.TransferPair = &nested
	html, _ := renderUnits(t, unitsData(nil, paired, other), []string{"o", "n"}, &wasOut, &wasIn)
	wantUnit(t, html, "tx-day-2026-10-12")
	wantUnit(t, html, "tx-day-2026-10-20", "data-tx-gone")
	noUnit(t, html, "tx-day-2026-10-05")
}

// A sub made of a purchase's lines: the purchase's day.
func TestTxListUnitsSubCreated(t *testing.T) {
	p, other := unitsTx("p", "2026-10-12"), unitsTx("x", "2026-10-05")
	was := p
	s := unitsTx("s", "2026-10-12")
	s.ParentID = "p"
	p.Subs = []models.Transaction{s}
	html, _ := renderUnits(t, unitsData(nil, p, other), []string{"p", "s"}, &was)
	wantUnit(t, html, "tx-day-2026-10-12")
	noUnit(t, html, "tx-day-2026-10-05")
	noUnit(t, html, "tx-upcoming-groups")
}

// Split payments requested: paybacks pending under the expense, scheduled
// on another day (upcoming), new ids only known by what they reimburse.
func TestTxListUnitsPaybackCreated(t *testing.T) {
	e, other := unitsTx("e", "2026-10-12"), unitsTx("x", "2026-10-05")
	was := e
	pb := unitsScheduled("pb", 3)
	pb.Kind, pb.ReimbursesID = models.IncomeTxKind, "e"
	e.Reimbursements = []models.Transaction{pb}
	html, _ := renderUnits(t, unitsData([]models.Transaction{pb}, e, other), []string{"e"}, &was)
	wantUnit(t, html, "tx-upcoming-groups")
	wantUnit(t, html, "tx-day-2026-10-12")
	noUnit(t, html, "tx-day-2026-10-05")
}
