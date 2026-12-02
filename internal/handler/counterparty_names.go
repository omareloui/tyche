package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/errs"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/resperr"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// counterpartyAIAliases maps the counterparty's aliases the AI added
// (models.MerchantGuessKey's) to their guess's id, nil when none.
func (h Handler) counterpartyAIAliases(ctx context.Context, id string) (map[string]string, error) {
	guesses, err := h.repo.GetMerchantGuesses(ctx)
	if err != nil {
		return nil, err
	}
	var ai map[string]string
	for _, g := range guesses {
		if g.CounterpartyID == id && g.RejectedAt == nil {
			if ai == nil {
				ai = map[string]string{}
			}
			ai[models.MerchantGuessKey(g.Raw)] = g.ID
		}
	}
	return ai, nil
}

// detailsCounterparty is the counterparty of the request's id.
func (h Handler) detailsCounterparty(r *http.Request) (*models.Counterparty, error) {
	cp, err := h.repo.GetCounterparty(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, resperr.New(http.StatusNotFound, "Counterparty not found.")
	}
	return cp, err
}

// SetCounterpartyName renames the counterparty from its details' title
// (an alias now its name is dropped), answering the title (with its error,
// if any), its SMS names and its card out of band.
func (h Handler) SetCounterpartyName(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	cp, err := h.detailsCounterparty(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)

	// Only the name: the saved counterparty's other fields aren't the
	// form's (its default category's kinds can't be sanitized).
	named := &models.Counterparty{Name: r.FormValue("name")}
	if err := named.SanitizeAndValidate(h.sani, h.valid); err != nil {
		var valerr errs.ValidationError
		if !errors.As(err, &valerr) {
			return nil, err
		}
		if _, ok := valerr.Errors["Name"]; ok {
			return views.CounterpartyDetailsName(cp, "Type a name."), nil
		}
	}
	prev := cp.Name
	cp.Name = named.Name
	if cp.Name == prev {
		return views.CounterpartyDetailsName(cp, ""), nil
	}
	cp.Aliases = models.WithoutAlias(cp.Aliases, cp.Name)
	if err := h.repo.SetCounterpartyNameAndAliases(ctx, cp.ID, cp.Name, cp.Aliases); err != nil {
		l.Error("renaming counterparty", zap.Error(err), zap.String("id", cp.ID))
		return nil, err
	}
	l.Info("renamed counterparty", zap.String("id", cp.ID))
	addHXTrigger(w, views.CounterpartiesChangedEvent)

	ai, err := h.counterpartyAIAliases(ctx, cp.ID)
	if err != nil {
		return nil, err
	}
	return joinComponents(
		views.CounterpartyDetailsName(cp, ""),
		views.CounterpartyDetailsAliasesOOB(cp, ai),
		views.CounterpartyReplaceOOB(cp),
	), nil
}

// SetCounterpartyAlias edits one of the counterparty's SMS names from its
// details: old replaced by alias, old empty adding alias, alias empty
// removing old. Removing (or changing) one the AI added rejects that guess,
// so the AI isn't asked about it again. Answers the SMS names (with the
// error, if any) and its card out of band.
func (h Handler) SetCounterpartyAlias(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	cp, err := h.detailsCounterparty(r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	l := logger.FromCtx(ctx)
	ai, err := h.counterpartyAIAliases(ctx, cp.ID)
	if err != nil {
		return nil, err
	}

	old := strings.TrimSpace(r.FormValue("old"))
	alias := strings.Join(strings.Fields(r.FormValue("alias")), " ")
	oldKey, key := models.MerchantGuessKey(old), models.MerchantGuessKey(alias)
	refuse := func(msg string) (templ.Component, error) {
		return views.CounterpartyDetailsAliases(cp, ai, msg), nil
	}
	if old == "" && alias == "" {
		return refuse("Type an SMS name.")
	}
	if oldKey == key {
		return views.CounterpartyDetailsAliases(cp, ai, ""), nil
	}
	if alias != "" && key == models.MerchantGuessKey(cp.Name) {
		return refuse("That's already its name.")
	}
	if alias != "" && slices.ContainsFunc(cp.Aliases, func(a string) bool { return models.MerchantGuessKey(a) == key }) {
		return refuse("It already has that SMS name.")
	}

	aliases := slices.Clone(cp.Aliases)
	i := slices.IndexFunc(aliases, func(a string) bool { return models.MerchantGuessKey(a) == oldKey })
	switch {
	case old == "":
		aliases = append(aliases, alias)
	case i < 0:
		return refuse("That SMS name is gone: reopen the details.")
	case alias == "":
		aliases = slices.Delete(aliases, i, i+1)
	default:
		aliases[i] = alias
	}

	if gid := ai[oldKey]; old != "" && gid != "" {
		// Takes the old alias off too.
		if err := h.repo.RejectMerchantGuess(ctx, gid); err != nil {
			l.Error("rejecting merchant guess", zap.Error(err), zap.String("id", gid))
			return nil, err
		}
		delete(ai, oldKey)
	}
	if err := h.repo.SetCounterpartyNameAndAliases(ctx, cp.ID, cp.Name, aliases); err != nil {
		l.Error("setting counterparty aliases", zap.Error(err), zap.String("id", cp.ID))
		return nil, err
	}
	cp.Aliases = aliases
	l.Info("set counterparty aliases", zap.String("id", cp.ID), zap.Int("aliases", len(aliases)))
	addHXTrigger(w, views.CounterpartiesChangedEvent)

	return joinComponents(
		views.CounterpartyDetailsAliases(cp, ai, ""),
		views.CounterpartyReplaceOOB(cp),
	), nil
}
