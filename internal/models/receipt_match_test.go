package models

import (
	"testing"
	"time"
)

func TestReceiptLikely(t *testing.T) {
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	tx := func(amount float64, at time.Time) *Transaction {
		return &Transaction{Kind: ExpenseTxKind, Amount: amount, ScheduledTo: at}
	}
	cases := []struct {
		name string
		tx   *Transaction
		m    ReceiptMatch
		want bool
	}{
		{"same amount and day", tx(100, day), ReceiptMatch{Day: day, Total: 100}, true},
		{"within the share", tx(104, day.AddDate(0, 0, 2)), ReceiptMatch{Day: day, Total: 100}, true},
		{"too far", tx(100, day.AddDate(0, 0, 4)), ReceiptMatch{Day: day, Total: 100}, false},
		{"other amount", tx(120, day), ReceiptMatch{Day: day, Total: 100}, false},
		{"no day", tx(100, day), ReceiptMatch{Total: 100}, false},
		{"merchant", &Transaction{Kind: ExpenseTxKind, Amount: 300, ScheduledTo: day, Counterparty: &Counterparty{Name: "Carrefour"}},
			ReceiptMatch{Day: day, Total: 100, Merchant: "CARREFOUR MAADI"}, true},
		{"foreign paid", &Transaction{Kind: ExpenseTxKind, Amount: 500, ScheduledTo: day, Original: &ForeignAmount{Amount: 10, Currency: "USD"}},
			ReceiptMatch{Day: day, Code: "USD", Printed: 10}, true},
	}
	for _, c := range cases {
		if got := ReceiptLikely(c.tx, c.m); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
