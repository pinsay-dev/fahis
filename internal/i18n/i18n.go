// Package i18n holds Fahis user-facing messages in Arabic and English. Machine fields stay English.
package i18n

import "fmt"

// Lang is a supported user-facing message language.
type Lang string

const (
	AR Lang = "ar"
	EN Lang = "en"
)

// Parse returns AR for "", "ar"; EN for "en"; an error otherwise.
func Parse(s string) (Lang, error) {
	switch s {
	case "", "ar":
		return AR, nil
	case "en":
		return EN, nil
	default:
		return "", fmt.Errorf("unsupported language %q (supported: ar, en)", s)
	}
}

// T returns the message for id in lang, formatted with fmt.Sprintf(args...).
// A missing id returns the id itself (tests make that impossible for shipped ids).
func T(lang Lang, id string, args ...any) string {
	catalog := ar
	if lang == EN {
		catalog = en
	}
	msg, ok := catalog[id]
	if !ok {
		return id
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}
