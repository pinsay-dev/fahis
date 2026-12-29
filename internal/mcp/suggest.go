package mcp

import (
	"slices"

	"github.com/pinsay-dev/fahis/internal/nearname"
)

// suggest returns the accepted fields that the unknown fields were probably meant to be, sorted, each once. A field
// the caller already sent is not suggested. The caller's own names never leave this function.
func suggest(unknown, accept []string, sent map[string]any) []string {
	var out []string
	for _, name := range unknown {
		f := nearname.Nearest(name, accept)
		if _, ok := sent[f]; f != "" && !ok {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
