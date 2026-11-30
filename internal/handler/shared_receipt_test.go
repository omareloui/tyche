package handler

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/tyche/internal/config"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/receiptocr"
)

// fakeReceiptReader reads every image as res, counting the calls.
type fakeReceiptReader struct {
	res   receiptocr.Result
	calls int
}

func (f *fakeReceiptReader) Read(context.Context, []byte, string) (*receiptocr.Result, receiptocr.Usage, error) {
	f.calls++
	res := f.res
	return &res, receiptocr.Usage{}, nil
}

func (f *fakeReceiptReader) Model() string { return "fake" }

// receiptPost is a multipart POST of a small PNG as "receipt".
func (e *pickEnv) receiptPost(t *testing.T, path string) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var pic bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("receipt", "receipt.png")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(pic.Bytes())
	mw.Close()
	r := httptest.NewRequest("POST", path, &body).WithContext(e.ctx)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("HX-Request", "true")
	return httptest.NewRecorder(), r
}

func TestSharedReceiptAttach(t *testing.T) {
	e := newPickEnv(t)
	cat := e.category(t, models.ExpenseTxKind, "")
	tx := e.expense(t, cat) // 50, today
	fake := &fakeReceiptReader{res: receiptocr.Result{
		IsReceipt: true, Merchant: "Shop", Date: time.Now().Format(time.DateOnly), Total: 50,
		Items: []receiptocr.Item{{Name: "Bread", Quantity: 2, UnitPrice: 10, Total: 20}, {Name: "Milk", Quantity: 1, UnitPrice: 30, Total: 30}},
	}}
	e.h.SetReceiptOCR(fake, config.ReceiptOCR{ScansPerMonth: 5})

	// Shared: read once, the expense listed as likely.
	w, r := e.receiptPost(t, "/receipts/shared")
	c, err := e.h.SharedReceipt(w, r)
	if err != nil {
		t.Fatal(err)
	}
	var html strings.Builder
	if err := c.Render(e.ctx, &html); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), "/transactions/"+tx.ID+"/receipt") || !strings.Contains(html.String(), "Likely") {
		t.Fatalf("the expense isn't offered as likely:\n%s", html.String())
	}
	if fake.calls != 1 {
		t.Fatalf("calls = %d", fake.calls)
	}
	cands, err := e.h.receiptCandidates(e.ctx, &fake.res, "")
	if err != nil || len(cands) == 0 {
		t.Fatalf("candidates: %v (%d)", err, len(cands))
	}
	receiptID := ""
	if i := strings.Index(html.String(), "/receipts/shared/"); i >= 0 {
		receiptID = strings.SplitN(html.String()[i+len("/receipts/shared/"):], "/", 2)[0]
	}
	if receiptID == "" {
		t.Fatal("no receipt id in the drawer")
	}

	// Attached: its lines and receipt, the details opened.
	w, r = e.put("/transactions/"+tx.ID+"/receipt", url.Values{"receipt_id": {receiptID}}, map[string]string{"id": tx.ID})
	if _, err := e.h.AttachReceiptToTx(w, r); err != nil {
		t.Fatal(err)
	}
	if trig := w.Header().Get("HX-Trigger"); !strings.Contains(trig, `"tx-open":"`+tx.ID+`"`) || !strings.Contains(trig, drawerSavedEvent) {
		t.Errorf("trigger = %s", trig)
	}
	got, err := e.repo.GetTransaction(e.ctx, tx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Receipt == nil || got.Receipt.ID != receiptID {
		t.Fatalf("items = %d, receipt = %+v", len(got.Items), got.Receipt)
	}
	if fake.calls != 1 {
		t.Errorf("attaching read it again: calls = %d", fake.calls)
	}

	// Another transaction can't take the same receipt.
	other := e.expense(t, cat)
	w, r = e.put("/", url.Values{"receipt_id": {receiptID}}, map[string]string{"id": other.ID})
	if _, err := e.h.AttachReceiptToTx(w, r); statusOf(err) != http.StatusConflict {
		t.Errorf("another tx: err = %v", err)
	}

	// Sharing it again is answered from the cache.
	w, r = e.receiptPost(t, "/receipts/shared")
	if _, err := e.h.SharedReceipt(w, r); err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Errorf("shared again: calls = %d", fake.calls)
	}
}

func TestSharedReceiptUnknown(t *testing.T) {
	e := newPickEnv(t)
	tx := e.expense(t, nil)
	w, r := e.put("/", url.Values{"receipt_id": {"01JAAAAAAAAAAAAAAAAAAAAAAA"}}, map[string]string{"id": tx.ID})
	if _, err := e.h.AttachReceiptToTx(w, r); statusOf(err) != http.StatusNotFound {
		t.Errorf("err = %v", err)
	}
}
