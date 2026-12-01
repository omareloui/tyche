package form

import (
	"encoding/json"
	"strings"
)

// JoinTagsList is a TagsInputList's value: the entries as a JSON array, so
// they may hold commas.
func JoinTagsList(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

// ParseTagsList reads a TagsInputList's value back; a value that isn't a JSON
// array (a client without the script) is split on commas.
func ParseTagsList(s string) []string {
	var tags []string
	if strings.HasPrefix(strings.TrimSpace(s), "[") && json.Unmarshal([]byte(s), &tags) == nil {
		return tags
	}
	return strings.Split(s, ",")
}
