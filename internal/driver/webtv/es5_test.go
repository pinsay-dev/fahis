package webtv

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestDOMScriptsAreES5 keeps every injected DOM script inside ES5 and the DOM a Chromium 63-class engine has
// (SPEC §4(b)): no ES2015+ syntax and no newer built-ins.
func TestDOMScriptsAreES5(t *testing.T) {
	forbidden := []string{"=>", "`", "let ", "const ", "class ", "...", "async ", "await ", "?.", "??",
		".includes(", ".startsWith(", ".endsWith(", ".repeat(", ".find(", ".findIndex(", ".padStart(", ".padEnd(",
		"Array.from", "Array.of", "Object.assign", "Object.entries", "Object.values", "Number.is", "new Map",
		"new Set", "new WeakMap", "Symbol", "Promise", "fetch(", ".closest(", ".append(", ".prepend(", ".remove()"}
	forOf := regexp.MustCompile(`for\s*\(\s*(var\s+)?\w+\s+of\b`)
	files, err := filepath.Glob(filepath.Join("scripts", "*.js"))
	if err != nil || len(files) < 3 {
		t.Fatalf("scripts: %v %v", files, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if !strings.HasPrefix(src, "// fahis-dom-script v1\n") {
			t.Errorf("%s: missing the version header", f)
		}
		for _, tok := range forbidden {
			if strings.Contains(src, tok) {
				t.Errorf("%s: uses %q (not ES5 / Chromium 63)", f, tok)
			}
		}
		if forOf.MatchString(src) {
			t.Errorf("%s: uses for…of (not ES5)", f)
		}
	}
}
