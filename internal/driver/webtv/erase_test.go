package webtv

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEraseSetsValueThroughPrototypeChain runs erase.js under node with a fake input whose value setter lives two
// prototypes up, not on the element's direct prototype. The script must walk the chain to find the setter.
func TestEraseSetsValueThroughPrototypeChain(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script, err := filepath.Abs(filepath.Join("scripts", "erase.js"))
	if err != nil {
		t.Fatal(err)
	}
	const harness = `
var fs = require('fs');
var fn = eval(fs.readFileSync(process.argv[1], 'utf8'));
var base = { get value() { return this._v; }, set value(v) { this._v = v; this._set = true; } };
var mid = Object.create(base);
var el = Object.create(mid);
el.tagName = 'INPUT'; el.type = 'text'; el._v = 'hello';
el.focus = function () {}; el.dispatchEvent = function () {};
global.Event = function (type) { this.type = type; };
global.document = { documentElement: el };
var out = fn({ handle: '', chars: 2 });
console.log(out);
console.log(el._v + '|' + el._set);
`
	got, err := exec.Command(node, "-e", harness, script).CombinedOutput()
	if err != nil {
		t.Fatalf("erase.js threw: %v\n%s", err, got)
	}
	want := `{"found":true,"editable":true,"match":true}` + "\n" + "hel|true"
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// TestFillSetsValueThroughPrototypeChain runs fill.js under node with a fake input whose value setter lives two
// prototypes up, not on the element's direct prototype. The script must walk the chain to find the setter.
func TestFillSetsValueThroughPrototypeChain(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script, err := filepath.Abs(filepath.Join("scripts", "fill.js"))
	if err != nil {
		t.Fatal(err)
	}
	const harness = `
var fs = require('fs');
var fn = eval(fs.readFileSync(process.argv[1], 'utf8'));
var base = { get value() { return this._v; }, set value(v) { this._v = v; this._set = true; } };
var mid = Object.create(base);
var el = Object.create(mid);
el.tagName = 'INPUT'; el.type = 'text'; el._v = 'hello';
el.focus = function () {}; el.dispatchEvent = function () {};
global.Event = function (type) { this.type = type; };
global.document = { documentElement: el };
var out = fn({ handle: '', text: 'hi', replace: true });
console.log(out);
console.log(el._v + '|' + el._set);
`
	got, err := exec.Command(node, "-e", harness, script).CombinedOutput()
	if err != nil {
		t.Fatalf("fill.js threw: %v\n%s", err, got)
	}
	want := `{"found":true,"editable":true,"match":true}` + "\n" + "hi|true"
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
