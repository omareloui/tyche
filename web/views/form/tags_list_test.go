package form

import (
	"slices"
	"testing"
)

func TestTagsList(t *testing.T) {
	tags := []string{"MILK, FRESH 1LT", "milk"}
	if got := ParseTagsList(JoinTagsList(tags)); !slices.Equal(got, tags) {
		t.Errorf("round trip = %q, want %q", got, tags)
	}
	if got := JoinTagsList(nil); got != "[]" {
		t.Errorf("JoinTagsList(nil) = %q, want []", got)
	}
	if got := ParseTagsList("a, b"); !slices.Equal(got, []string{"a", " b"}) {
		t.Errorf("comma fallback = %q", got)
	}
}
