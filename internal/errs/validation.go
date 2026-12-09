package errs

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidID     = errors.New("invalid id")
	ErrInvalidFloat  = errors.New("invalid float")
	ErrInvalidNumber = errors.New("invalid number")
	ErrInvalidDate   = errors.New("invalid date")
)

type ValidationErrors map[string]ValidationField

type ValidationField struct {
	Tag   string
	Param string
}

func (e *ValidationErrors) MsgFor(fieldName string) string {
	f, ok := (*e)[fieldName]
	if !ok {
		return ""
	}
	return f.String()
}

func (v ValidationField) String() string {
	if v.Tag == "" {
		return ""
	}

	switch v.Tag {
	case "required", "required_if":
		return "This field is required"
	case "excluded_unless":
		return fmt.Sprintf("This field can't be included on %s", v.Param)
	case "email":
		return "Invalid email"
	case "ulid":
		return "Invalid ID"
	case "http_url":
		return "This field must be a valid URL"
	case "gte":
		return fmt.Sprintf("Value is low (at least %s is required)", v.Param)
	case "gt":
		return fmt.Sprintf("Value has to be more than %s", v.Param)
	case "lte":
		return fmt.Sprintf("Value is high (at most %s)", v.Param)
	case "unique":
		return "Values have to be unique"
	case "min":
		var pluralS string
		if v.Param != "1" {
			pluralS = "s"
		}
		return fmt.Sprintf("Value is too short (at least %s element%s)", v.Param, pluralS)
	case "max":
		return fmt.Sprintf("Value is too log (maximum %s elements)", v.Param)
	case "eqfield":
		return fmt.Sprintf(`This field must match the "%s" field`, v.Tag)
	case "not_blank":
		return "This field can't be empty"
	case "alphanum":
		return "This field expects alphanumeric value"
	case "alphanum_with_underscore":
		return "This field expects alphanumeric or underscore characters"
	case "mongodb":
		return "Invalid ID"
	case "oneof":
		return fmt.Sprintf(`This field must be one of %s`, v.Param)
	case "gtcsfield", "gtfield":
		return fmt.Sprintf(`This field has to be greater than %s`, v.Param)
	case "duplicate":
		return "This field is in use, try another one"
	case "credit_card":
		return "This field has to be a valid card number"
	case "lt_reimbursed":
		return fmt.Sprintf("Can't be less than what got reimbursed of it (%s)", v.Param)
	case "gt_reimbursable":
		return fmt.Sprintf("Exceeds what's left to reimburse of its expense (%s)", v.Param)
	case "lt_subs":
		return fmt.Sprintf("Can't be less than its separated items (%s)", v.Param)
	case "has_subs":
		return "It has separated items: move them back first"
	case "subs_currency":
		return "Its lines and its separated items' are in one currency"
	case "rescan_subs":
		return "Move its separated items back before scanning its receipt again"
	case "lt_bought_by":
		return fmt.Sprintf("Can't be less than what the people who bought it paid (%s)", v.Param)
	case "gt_bought_for":
		return fmt.Sprintf("Exceeds what's left of the expense it paid for (%s)", v.Param)
	case "bought_by_person":
		return "Pick who bought it, or type a new name"
	case "time_ahead":
		return "Can't be later than now"
	case "historical_ahead":
		return "Past data can't be ahead of today"
	case "historical_repeat":
		return "Past data can't repeat"
	case "historical_wish":
		return "A wishlist item bought now isn't past data"
	case "bought_by_once":
		return "Can't be bought by someone and repeat"
	case "months_or_amount":
		return "Fill in the months or the amount per month"
	case "down_payment_too_high":
		return "With the last payment, it's more than the price"
	case "amount_too_low":
		return "It doesn't pay off the price in these months"
	case "goal_currency_used":
		return "Money already moved in or out of it, so the currency can't change"
	case "gt_goal_balance":
		return fmt.Sprintf("More than what's in the goal (%s)", v.Param)
	case "future_date":
		return "Can't be in the future"
	case "hold_day_passed":
		return "Pick a day after today"
	case "hold_goal_reached":
		return "That goal already got there"
	case "brand_icon":
		return "Unknown icon, use a slug from simpleicons.org or leave it empty"
	default:
		msg := fmt.Sprintf(`Failed on "%s" tag`, v.Tag)
		if v.Param != "" {
			msg += fmt.Sprintf(` with "%s" as a param`, v.Param)
		}
		return msg
	}
}

type ValidationError struct {
	Errors ValidationErrors
}

func (v ValidationError) Error() string {
	return "Validation Error"
}
