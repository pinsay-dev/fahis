package assertion

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/nearname"
)

// allKinds lists every predicate kind (the Kind constants of predicate.go).
var allKinds = []string{
	string(KindExists), string(KindAbsent), string(KindCount), string(KindVisible), string(KindEnabled),
	string(KindFocused), string(KindText), string(KindLayoutDirection), string(KindWithinBounds), string(KindRelation),
	string(KindNoOverflow), string(KindNoBidiControls), string(KindVisualMatch), string(KindDigits),
}

// SuggestKind returns the predicate kind a misspelled kind was probably meant to be, or "" when none is close.
// The people who write "not exists" or "does not exist" mean absent.
func SuggestKind(name string) string {
	folded := strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(name))
	switch folded {
	case "notexists", "notexist", "doesnotexist", "notpresent", "nonexistent":
		return string(KindAbsent)
	}
	return nearname.Nearest(name, allKinds)
}
