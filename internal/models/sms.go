package models

import "time"

type SMSStatus string

const (
	// SMSStatusParsed means a transaction got created from the sms.
	SMSStatusParsed SMSStatus = "parsed"
	// SMSStatusUnparsed means no parser could read the sms.
	SMSStatusUnparsed SMSStatus = "unparsed"
	// SMSStatusUnmatched means the sms got parsed but no account matched it.
	SMSStatusUnmatched SMSStatus = "unmatched"
	// SMSStatusFailed means creating the transaction failed, e.g. no fx rate.
	SMSStatusFailed SMSStatus = "failed"
	// SMSStatusIgnored means the user dismissed the sms.
	SMSStatusIgnored SMSStatus = "ignored"
	// SMSStatusDuplicate is never stored, it's returned when the sms was
	// already received.
	SMSStatusDuplicate SMSStatus = "duplicate"
)

type SMSMessage struct {
	ID            string
	Sender        string
	Body          string
	ReceivedAt    time.Time
	Hash          string
	Status        SMSStatus
	Error         string
	TransactionID string
	DeviceID      string
	// TemplateID is the template that read it (or made it ignored).
	TemplateID string
	// TemplateGuess is the template the AI guessed for it, nil when none was
	// asked for.
	TemplateGuess *SMSTemplateGuess
	CreatedAt     time.Time
	// BalanceFix is the balance the sms says its transaction's account has
	// after it, set when the user syncs balances from sms (not stored).
	BalanceFix *BalanceFix
}
