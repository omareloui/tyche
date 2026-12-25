package models

import (
	"strings"
	"unicode"
)

// CategoryIcons are the icons a category can pick, in the picker's order,
// as rendered by icons.Category. A category without one shows the tag.
var CategoryIcons = []string{
	"basket", "shopping-cart", "utensils", "coffee",
	"home", "zap", "smartphone", "receipt", "repeat",
	"car", "fuel", "bus", "train", "plane", "ship", "bed", "luggage", "passport",
	"shopping-bag", "shirt", "watch", "spray-can", "sparkles", "scissors",
	"laptop", "cloud", "globe", "bot", "gamepad", "clapperboard",
	"heart-pulse", "dumbbell", "paw-print", "graduation-cap", "gift", "shield-check",
	"bank", "stamp", "briefcase", "banknote", "coins", "piggy-bank", "trending-up",
}

// categoryIconKeywords guess an icon from a category's name, first match
// winning: the specific ones (cashback, visa fees, phone bill) come before
// the words they share (bank, fees, bill). A keyword matches whole words,
// one ending in * any word starting with it ("grocer*" matches "groceries").
var categoryIconKeywords = []struct {
	icon     string
	keywords []string
}{
	{"coins", []string{"cashback", "cash back", "interest", "dividend*"}},
	{"passport", []string{"visa*", "passport*", "residency", "immigration"}},
	{"smartphone", []string{"phone*", "mobile*", "telecom*"}},
	{"bot", []string{"ai", "chatgpt", "openai", "claude", "llm*"}},
	{"cloud", []string{"cloud*", "hosting", "server*", "aws"}},
	{"globe", []string{"domain*", "internet", "website*", "web"}},
	{"shopping-cart", []string{"supermarket*", "hypermarket*"}},
	{"basket", []string{"grocer*", "market*", "produce"}},
	{"utensils", []string{"eating", "eat", "restaurant*", "dining", "food*", "meal*", "lunch*", "dinner*", "takeaway", "takeout", "delivery"}},
	{"coffee", []string{"drink*", "coffee*", "cafe*", "café*", "beverage*", "tea", "juice*"}},
	{"fuel", []string{"fuel", "gas", "petrol", "gasoline", "benzine"}},
	{"car", []string{"car", "cars", "vehicle*", "parking", "auto"}},
	{"plane", []string{"flight*", "airline*", "airfare*", "plane*"}},
	{"bed", []string{"hotel*", "airbnb", "accommodation*", "lodging", "hostel*"}},
	{"luggage", []string{"travel*", "trip*", "vacation*", "holiday*"}},
	{"train", []string{"train*", "metro", "subway", "rail*"}},
	{"ship", []string{"cruise*", "ferry", "ferries"}},
	{"bus", []string{"transport*", "bus", "buses", "taxi*", "uber", "careem", "commute", "rides"}},
	{"home", []string{"home", "house*", "rent", "household", "furniture"}},
	{"zap", []string{"utilit*", "electric*", "power", "water"}},
	{"repeat", []string{"subscription*", "streaming"}},
	{"receipt", []string{"bill*", "invoice*"}},
	{"shirt", []string{"cloth*", "apparel", "fashion", "outfit*", "shoe*"}},
	{"watch", []string{"accessor*", "watch*", "jewel*"}},
	{"spray-can", []string{"perfume*", "fragrance*", "cologne*"}},
	{"sparkles", []string{"self care", "selfcare", "personal care", "beauty", "cosmetic*", "skincare", "makeup", "spa", "salon*"}},
	{"scissors", []string{"leather*", "craft*", "sewing", "hobby", "hobbies", "barber*", "haircut*"}},
	{"laptop", []string{"electronic*", "gadget*", "computer*", "tech", "software", "laptop*"}},
	{"gamepad", []string{"gaming", "game*", "playstation", "xbox", "steam"}},
	{"clapperboard", []string{"entertainment", "movie*", "cinema*", "film*", "netflix", "concert*", "fun"}},
	{"heart-pulse", []string{"health*", "medical", "doctor*", "pharmac*", "medicine*", "hospital*", "clinic*", "dental", "dentist*"}},
	{"dumbbell", []string{"gym", "fitness", "sport*", "workout*"}},
	{"paw-print", []string{"vet", "vets", "veterinary", "pet", "pets", "cat", "cats", "dog", "dogs"}},
	{"graduation-cap", []string{"education", "school*", "tuition", "course*", "universit*", "college", "learning", "book*"}},
	{"gift", []string{"gift*", "present*", "charity", "charities", "donation*"}},
	{"shield-check", []string{"insurance"}},
	{"bank", []string{"bank*"}},
	{"stamp", []string{"government", "tax", "taxes", "fee", "fees", "fine", "fines", "license*", "legal"}},
	{"briefcase", []string{"salary", "salaries", "payroll", "wage*", "work", "business", "freelanc*"}},
	{"banknote", []string{"income", "cash", "bonus*", "allowance*"}},
	{"piggy-bank", []string{"saving*"}},
	{"trending-up", []string{"invest*", "stock*", "crypto"}},
	{"shopping-bag", []string{"shopping", "shop*", "amazon"}},
}

// GuessCategoryIcon is the icon of CategoryIcons a category's name stands
// for, "" when none fits.
func GuessCategoryIcon(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return ""
	}
	joined := " " + strings.Join(words, " ") + " "
	for _, kw := range categoryIconKeywords {
		for _, k := range kw.keywords {
			if prefix, ok := strings.CutSuffix(k, "*"); ok {
				if strings.Contains(joined, " "+prefix) {
					return kw.icon
				}
			} else if strings.Contains(joined, " "+k+" ") {
				return kw.icon
			}
		}
	}
	return ""
}
