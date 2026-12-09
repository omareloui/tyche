package parceltrack

import "strings"

// NormalizeNumber is the number as carriers take it: upper case, without
// spaces.
func NormalizeNumber(n string) string {
	return strings.ToUpper(strings.Join(strings.Fields(n), ""))
}
