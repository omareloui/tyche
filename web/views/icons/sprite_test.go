package icons

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSprite(t *testing.T) {
	var buf bytes.Buffer
	if err := Sprite().Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if strings.Count(s, "<symbol ") != len(spriteIcons) || strings.Count(s, "</symbol>") != len(spriteIcons) {
		t.Fatalf("want %d symbols, got %s", len(spriteIcons), s)
	}
	for n := range spriteIcons {
		if !strings.Contains(s, `<symbol id="icon-`+n+`" viewBox="0 0 24 24"`) {
			t.Errorf("no symbol for %s", n)
		}
	}
	// The paths inherit the stroke from their symbol.
	if !strings.Contains(s, `<symbol id="icon-pencil" viewBox="0 0 24 24" fill="none" stroke="currentColor"`) {
		t.Errorf("pencil's symbol lost its stroke: %s", s)
	}
}

func TestUse(t *testing.T) {
	var buf bytes.Buffer
	if err := Use("pencil", "16").Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if want := `<svg width="16" height="16" aria-hidden="true"><use href="#icon-pencil"></use></svg>`; buf.String() != want {
		t.Errorf("got %s, want %s", buf.String(), want)
	}

	defer func() {
		if recover() == nil {
			t.Error("Use of an icon not in the sprite didn't panic")
		}
	}()
	Use("nope", "16")
}
