package models

import (
	"slices"
	"testing"
)

func TestGuessCategoryIcon(t *testing.T) {
	tests := map[string]string{
		"AI":                 "bot",
		"Accessories":        "watch",
		"Bank Cashback":      "coins",
		"Bank fees":          "bank",
		"Car":                "car",
		"Cloths":             "shirt",
		"Cloud Computing":    "cloud",
		"Domains":            "globe",
		"Drink":              "coffee",
		"Eating out":         "utensils",
		"Electronics":        "laptop",
		"Entertainment":      "clapperboard",
		"Flight":             "plane",
		"Gaming":             "gamepad",
		"Gift":               "gift",
		"Government fees":    "stamp",
		"Groceries":          "basket",
		"Health":             "heart-pulse",
		"Home contributions": "home",
		"Hotel":              "bed",
		"Leatherwork":        "scissors",
		"Perfumes":           "spray-can",
		"Phone Bill":         "smartphone",
		"Salary":             "briefcase",
		"Self care":          "sparkles",
		"Shopping":           "shopping-bag",
		"Transportation":     "bus",
		"Vet":                "paw-print",
		"Visa fees":          "passport",
		"Supermarket":        "shopping-cart",
		"Gym":                "dumbbell",
		// Whole words only: no "car" in "care", "cat" in "catering".
		"Catering":  "",
		"Childcare": "",
		"Misc":      "",
		"":          "",
		"  —  ":     "",
	}
	for name, want := range tests {
		if got := GuessCategoryIcon(name); got != want {
			t.Errorf("GuessCategoryIcon(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCategoryIconKeywordsAreKnown(t *testing.T) {
	for _, kw := range categoryIconKeywords {
		if !slices.Contains(CategoryIcons, kw.icon) {
			t.Errorf("keyword icon %q isn't in CategoryIcons", kw.icon)
		}
	}
}
