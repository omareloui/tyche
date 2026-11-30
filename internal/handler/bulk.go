package handler

import (
	"context"
	"io"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/oklog/ulid"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/resperr"
)

// Bulk actions of the list pages' selections (list-nav.js, the selection
// bar of components.SelectionBar): the ids posted (id=…), answered with
// events the selection reads (selDropEvent, bulkDoneEvent).

// maxBulkEntities caps the rows a list page's bulk action takes at once
// (the transactions' have maxBulkTxs).
const maxBulkEntities = 500

const (
	// selDropEvent drops rows from the selection ({ids}), with a notice
	// telling why ({message}), if any.
	selDropEvent = "sel-drop"
	// bulkDoneEvent tells the selection a bulk action got saved, with how
	// many were changed and skipped ({updated, skipped}) or what to tell
	// ({message}), ending it.
	bulkDoneEvent = "bulk-done"
	// deleteKeptEvent shows back the rows ({ids}) a delete kept, hidden
	// meanwhile by the undo (makeListDeletes).
	deleteKeptEvent = "delete-kept"
	// toastEvent shows the app's passing message ({lines, level}).
	toastEvent = "toast"
)

var (
	errBulkNoneSel    = resperr.New(http.StatusUnprocessableEntity, "Nothing selected.")
	errBulkTooManySel = resperr.New(http.StatusUnprocessableEntity, fmt.Sprintf("Too many at once (over %d).", maxBulkEntities))
)

// bulkIDs are the ids posted (id=…), deduplicated, each a valid ULID.
func bulkIDs(r *http.Request) ([]string, error) {
	if err := r.ParseForm(); err != nil {
		return nil, resperr.New(http.StatusBadRequest, "Invalid form.")
	}
	ids := slices.Clone(r.PostForm["id"])
	if len(ids) > maxBulkEntities {
		return nil, errBulkTooManySel
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return nil, errBulkNoneSel
	}
	for _, id := range ids {
		if _, err := ulid.ParseStrict(id); err != nil {
			return nil, errs.ErrInvalidID
		}
	}
	return ids, nil
}

// hxEvents are an answer's HX-Trigger events with their details, set
// together (set): HX-Trigger is either a list of names or one JSON object.
type hxEvents map[string]any

// set sets the answer's HX-Trigger to the events, when any.
func (e hxEvents) set(w http.ResponseWriter) {
	if len(e) > 0 {
		setHXTriggerJSON(w, e)
	}
}

// done tells the selection the action got saved: updated of them, skipped
// left out where it didn't fit.
func (e hxEvents) done(updated, skipped int) hxEvents {
	e[bulkDoneEvent] = map[string]any{"updated": updated, "skipped": skipped}
	return e
}

// doneMsg tells the selection the action got saved, with msg.
func (e hxEvents) doneMsg(msg string) hxEvents {
	e[bulkDoneEvent] = map[string]any{"message": msg}
	return e
}

// toast shows lines in the app's passing message.
func (e hxEvents) toast(lines ...string) hxEvents {
	e[toastEvent] = map[string]any{"lines": lines}
	return e
}

// respMsg is an error's message shown to the user (a resperr's), else a
// generic one.
func respMsg(err error) string {
	var re *resperr.RespError
	if errors.As(err, &re) {
		return re.Message
	}
	return "Something went wrong, try again."
}

// bulkNotice answers nothing, the selection's notice telling msg instead
// (the selection bar's picks have no form to show it in).
func bulkNotice(w http.ResponseWriter, msg string) (templ.Component, error) {
	w.Header().Set("HX-Reswap", "none")
	setHXTriggerJSON(w, map[string]any{selDropEvent: map[string]any{"message": msg}})
	return templ.NopComponent, nil
}

// bulkDeleted answers a list page's bulk delete (makeListDeletes sends it
// with nothing to swap into): the ones kept shown back, told in a toast
// with why, plus events (e.g. the list's re-render) and oob, out of band
// swaps (nil: none).
func bulkDeleted(w http.ResponseWriter, ev hxEvents, kept []string, why string, oob templ.Component) (templ.Component, error) {
	if len(kept) > 0 {
		ev[deleteKeptEvent] = map[string]any{"ids": kept}
		ev.toast(fmt.Sprintf("%d kept: %s", len(kept), why))
	}
	return bulkAnswer(w, ev, oob)
}

// bulkAnswer answers a bulk action with nothing to swap but oob (out of
// band swaps, nil: none), with its events.
func bulkAnswer(w http.ResponseWriter, ev hxEvents, oob templ.Component) (templ.Component, error) {
	w.Header().Set("HX-Reswap", "none")
	ev.set(w)
	if oob == nil {
		return templ.NopComponent, nil
	}
	return oob, nil
}

// joinComponents renders cs one after the other (out of band swaps).
func joinComponents(cs ...templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		for _, c := range cs {
			if err := c.Render(ctx, w); err != nil {
				return err
			}
		}
		return nil
	})
}

// setHXTriggerJSON sets the answer's HX-Trigger to events with details,
// anything past ASCII escaped (asciiJSON): browsers read headers as Latin-1,
// so "E£" or "→" would come out garbled.
func setHXTriggerJSON(w http.ResponseWriter, events map[string]any) {
	b, err := json.Marshal(events)
	if err != nil {
		return
	}
	w.Header().Set("HX-Trigger", asciiJSON(b))
}

// asciiJSON is the JSON b with every non-ASCII character as a \u escape
// (surrogate pairs past the BMP), valid JSON safe in a header.
func asciiJSON(b []byte) string {
	var sb strings.Builder
	for _, r := range string(b) {
		switch {
		case r < utf8.RuneSelf:
			sb.WriteRune(r)
		case r > 0xFFFF:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&sb, "\\u%04x\\u%04x", r1, r2)
		default:
			fmt.Fprintf(&sb, "\\u%04x", r)
		}
	}
	return sb.String()
}
