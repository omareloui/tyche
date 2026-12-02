package components

import "github.com/a-h/templ"

// Undo makes an element's request undoable (web/public/js/undo.js): held
// while a countdown toast offers to undo it, like deleting a transaction.
type Undo struct {
	// Text is the toast's, e.g. Removed “UBER *TRIP”.
	Text string
	// Group is its section (e.g. a merchant's SMS names): removals of one
	// pile up in one toast, Many its text then ({n} the count, e.g.
	// "Removed {n} SMS names").
	Group, Many string
	// Key is what it hides while held: the elements of UndoKeyAttrs(Key),
	// and the list rows holding it (SelRowAttrs' data-sel-ids, an entity's
	// id).
	Key string
	// Close closes its drawer once held: a whole thing deleted from its
	// details.
	Close bool
}

// Attrs are the element's undo.js attributes.
func (u Undo) Attrs() templ.Attributes {
	a := templ.Attributes{"data-undo": u.Text}
	if u.Group != "" {
		a["data-undo-group"] = u.Group
	}
	if u.Many != "" {
		a["data-undo-many"] = u.Many
	}
	if u.Key != "" {
		a["data-undo-hide"] = u.Key
	}
	if u.Close {
		a["data-undo-close"] = true
	}
	return a
}

// UndoKeyAttrs mark an element hidden while the removal of key is held (an
// Undo's Key).
func UndoKeyAttrs(key string) templ.Attributes {
	return templ.Attributes{"data-undo-key": key}
}
