package action

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Launch argument limits.
const (
	MaxLaunchArgs          = 32
	MaxLaunchArgKeyBytes   = 128
	MaxLaunchArgValueBytes = 4096
)

var (
	launchArgKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
	envNamePattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	integerPattern      = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
)

// LaunchArg is one value of launch's arguments: exactly one of String, Int, Bool or SecretEnv is set.
// JSON: a string, an integer, a boolean, or {"secretEnv": "<environment variable name>"}.
type LaunchArg struct {
	String    *string
	Int       *int64
	Bool      *bool
	SecretEnv string
}

// StringArg, IntArg, BoolArg and SecretArg build a LaunchArg of one kind.
func StringArg(s string) LaunchArg   { return LaunchArg{String: &s} }
func IntArg(n int64) LaunchArg       { return LaunchArg{Int: &n} }
func BoolArg(b bool) LaunchArg       { return LaunchArg{Bool: &b} }
func SecretArg(env string) LaunchArg { return LaunchArg{SecretEnv: env} }

func (v LaunchArg) kinds() int {
	n := 0
	for _, set := range []bool{v.String != nil, v.Int != nil, v.Bool != nil, v.SecretEnv != ""} {
		if set {
			n++
		}
	}
	return n
}

// MarshalJSON writes the value in its JSON form.
func (v LaunchArg) MarshalJSON() ([]byte, error) {
	switch {
	case v.kinds() != 1:
		return nil, errcode.New(errcode.InvalidInput, "launch argument must have exactly one value")
	case v.SecretEnv != "":
		return json.Marshal(struct {
			SecretEnv string `json:"secretEnv"`
		}{v.SecretEnv})
	case v.String != nil:
		return json.Marshal(*v.String)
	case v.Int != nil:
		return []byte(strconv.FormatInt(*v.Int, 10)), nil
	default:
		return json.Marshal(*v.Bool)
	}
}

// UnmarshalJSON reads a string, an integer, a boolean or {"secretEnv": NAME}; null, arrays, fractions,
// exponents, out-of-range integers and any other object are INVALID_INPUT. Messages never repeat the value.
func (v *LaunchArg) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	bad := func(msg string) error { return errcode.New(errcode.InvalidInput, "launch argument "+msg) }
	if len(b) == 0 {
		return bad("is empty")
	}
	switch b[0] {
	case '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return bad("is not a valid JSON string")
		}
		*v = StringArg(s)
	case 't', 'f':
		var x bool
		if err := json.Unmarshal(b, &x); err != nil {
			return bad("is not a valid boolean")
		}
		*v = BoolArg(x)
	case '{':
		var o struct {
			SecretEnv string `json:"secretEnv"`
		}
		if err := strictjson.Decode(b, &o, strictjson.Options{}); err != nil || o.SecretEnv == "" {
			return bad(`object must be {"secretEnv": "<environment variable name>"}`)
		}
		*v = SecretArg(o.SecretEnv)
	case 'n':
		return bad("must not be null")
	case '[':
		return bad("must be a string, an integer, a boolean or a secret reference (got an array)")
	default:
		if !integerPattern.Match(b) {
			return bad("numbers must be integers (no fraction or exponent)")
		}
		n, err := strconv.ParseInt(string(b), 10, 64)
		if err != nil {
			return bad("integer is out of the 64-bit range")
		}
		*v = IntArg(n)
	}
	return nil
}

// ArgKeys returns the keys of args in sorted order.
func ArgKeys(args map[string]LaunchArg) []string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// CheckLaunchArgString reports whether s may be a launch argument value: valid UTF-8, at most
// MaxLaunchArgValueBytes, no control characters (U+0000-U+001F, U+007F).
func CheckLaunchArgString(s string) bool {
	if len(s) > MaxLaunchArgValueBytes || !utf8.ValidString(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// checkArguments validates launch's arguments (keys in sorted order, so the first error is stable).
func (a *Action) checkArguments() error {
	if a.Arguments == nil && a.present&fieldArguments == 0 {
		return nil
	}
	if len(a.Arguments) < 1 || len(a.Arguments) > MaxLaunchArgs {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch arguments must have 1 to %d entries", MaxLaunchArgs))
	}
	for _, k := range ArgKeys(a.Arguments) {
		v := a.Arguments[k]
		if len(k) > MaxLaunchArgKeyBytes || !launchArgKeyPattern.MatchString(k) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument key %q must match [A-Za-z_][A-Za-z0-9_.]* and be at most %d bytes", k, MaxLaunchArgKeyBytes))
		}
		if v.kinds() != 1 {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q must have exactly one value", k))
		}
		if v.String != nil && !CheckLaunchArgString(*v.String) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q must be valid UTF-8 of at most %d bytes without control characters", k, MaxLaunchArgValueBytes))
		}
		if v.SecretEnv != "" && !envNamePattern.MatchString(v.SecretEnv) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q: secretEnv %q is not an environment variable name", k, v.SecretEnv))
		}
	}
	return nil
}

// SecretEnvs returns every environment variable name a resolves: fill's secretEnv and each launch argument's
// secretEnv (sorted by key), without duplicates.
func (a Action) SecretEnvs() []string {
	var out []string
	if a.SecretEnv != "" {
		out = append(out, a.SecretEnv)
	}
	for _, k := range ArgKeys(a.Arguments) {
		if e := a.Arguments[k].SecretEnv; e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}
