package handler

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/repository"
)

func TestSetCounterpartyName(t *testing.T) {
	e := newPickEnv(t)
	cats, err := e.repo.GetCategories(e.ctx)
	if err != nil || len(cats) == 0 {
		t.Fatalf("categories: %v", err)
	}
	// With a default category: its kinds aren't sanitizable.
	cp := &models.Counterparty{ID: idgen.New(), Name: "Shop", IsMerchant: true, Aliases: []string{"SHOP 12", "CORNER SHOP"}, DefaultCategory: &cats[0]}
	if err := e.repo.CreateCounterparty(e.ctx, cp); err != nil {
		t.Fatal(err)
	}
	rename := func(name string) (string, *models.Counterparty) {
		t.Helper()
		w, r := e.put("/", url.Values{"name": {name}}, map[string]string{"id": cp.ID})
		c, err := e.h.SetCounterpartyName(w, r)
		if err != nil {
			t.Fatalf("rename %q: %v", name, err)
		}
		got, err := e.repo.GetCounterparty(e.ctx, cp.ID)
		if err != nil {
			t.Fatal(err)
		}
		return renderComp(t, e, c), got
	}

	// An alias now its name is dropped.
	if _, got := rename("  Corner Shop "); got.Name != "Corner Shop" || !slices.Equal(got.Aliases, []string{"SHOP 12"}) {
		t.Errorf("renamed = %q %q, want Corner Shop [SHOP 12]", got.Name, got.Aliases)
	}
	if html, got := rename("  "); got.Name != "Corner Shop" || !strings.Contains(html, "Type a name.") {
		t.Errorf("blank: name = %q, error shown = %t", got.Name, strings.Contains(html, "Type a name."))
	}
}

func TestSetCounterpartyAlias(t *testing.T) {
	e := newPickEnv(t)
	cp := &models.Counterparty{ID: idgen.New(), Name: "Shop", IsMerchant: true, Aliases: []string{"SHOP 12"}}
	if err := e.repo.CreateCounterparty(e.ctx, cp); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.SaveMerchantGuesses(e.ctx, []repository.MerchantGuessWrite{{Raw: "SHP*CAIRO", CounterpartyID: cp.ID}}); err != nil {
		t.Fatal(err)
	}
	set := func(old, alias string) (string, []string) {
		t.Helper()
		w, r := e.put("/", url.Values{"old": {old}, "alias": {alias}}, map[string]string{"id": cp.ID})
		c, err := e.h.SetCounterpartyAlias(w, r)
		if err != nil {
			t.Fatalf("set %q → %q: %v", old, alias, err)
		}
		got, err := e.repo.GetCounterparty(e.ctx, cp.ID)
		if err != nil {
			t.Fatal(err)
		}
		return renderComp(t, e, c), got.Aliases
	}

	if _, got := set("", " SHOP  CAIRO "); !slices.Equal(got, []string{"SHOP 12", "SHP*CAIRO", "SHOP CAIRO"}) {
		t.Errorf("added: %q", got)
	}
	for _, c := range []struct{ old, alias, msg string }{
		{"", "shop 12", "It already has that SMS name."},
		{"", "SHOP", "already its name."},
		{"", "", "Type an SMS name."},
		{"GONE", "X", "That SMS name is gone"},
	} {
		if html, got := set(c.old, c.alias); !strings.Contains(html, c.msg) || len(got) != 3 {
			t.Errorf("set %q → %q: aliases %q, want %q shown", c.old, c.alias, got, c.msg)
		}
	}
	if _, got := set("SHOP 12", "SHOP 13"); !slices.Equal(got, []string{"SHOP 13", "SHP*CAIRO", "SHOP CAIRO"}) {
		t.Errorf("edited: %q", got)
	}
	if _, got := set("SHOP CAIRO", ""); !slices.Equal(got, []string{"SHOP 13", "SHP*CAIRO"}) {
		t.Errorf("removed: %q", got)
	}

	// Removing the AI's alias rejects its guess.
	if _, got := set("shp*cairo", ""); !slices.Equal(got, []string{"SHOP 13"}) {
		t.Errorf("removed the AI's: %q", got)
	}
	guesses, err := e.repo.GetMerchantGuesses(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(guesses) != 1 || guesses[0].RejectedAt == nil {
		t.Errorf("guesses = %+v, want the one rejected", guesses)
	}
}

func renderComp(t *testing.T, e *pickEnv, c templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Render(e.ctx, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
