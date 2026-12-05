package redact

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Regression tests for REVIEW-p1-core-fix-gpt.md: residual finding 5 and findings 10, 11. All values are synthetic.

// identityStrings walks distiller.Identity by reflection and returns every string it holds (string fields, named
// string types and string slices), so a field added later is covered without editing this test.
func identityStrings(t *testing.T, id distiller.Identity) []string {
	t.Helper()
	var out []string
	v := reflect.ValueOf(id)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		switch {
		case f.Kind() == reflect.String:
			out = append(out, f.String())
		case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String:
			for k := 0; k < f.Len(); k++ {
				out = append(out, f.Index(k).String())
			}
		case f.Kind() == reflect.Slice || f.Kind() == reflect.Map || f.Kind() == reflect.Pointer ||
			f.Kind() == reflect.Interface:
			t.Fatalf("Identity.%s has kind %s: extend identityStrings", v.Type().Field(i).Name, f.Kind())
		}
	}
	return out
}

// Residual finding 5: a learned value inside Identity.Class (and any identity field) is cleared.
func TestDistillRedactLearnedValueInClass(t *testing.T) {
	const learned = "SYNTHETIC_SECRET"
	const configured = "CONFIGURED_SECRET"
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: driver.Viewport{Width: 1080, Height: 2400},
		Root: &driver.RawNode{
			Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
			Children: []*driver.RawNode{
				{Class: "com.acme." + learned, Password: true, Text: learned,
					Bounds: driver.Bounds{0, 0, 1080, 100}, Enabled: true},
				{Class: "com.acme.Other_" + learned + "_View", Text: "Visible label",
					Bounds: driver.Bounds{0, 200, 1080, 300}, Enabled: true},
				{Class: "com.acme." + configured + ".Field", Text: "Other label",
					Bounds: driver.Bounds{0, 400, 1080, 500}, Enabled: true},
			},
		},
	}
	res, err := distiller.Distill(obs, distiller.Options{})
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	found := false
	for _, el := range res.Elements {
		if strings.Contains(el.Identity.Class, learned) {
			found = true
		}
	}
	if !found {
		t.Fatalf("fixture: no element carries %q in Identity.Class: %+v", learned, res.Elements)
	}
	if _, err := Elements(res.Elements, Policy{SecretValues: []string{configured}}); err != nil {
		t.Fatalf("Elements: %v", err)
	}
	assertAbsent(t, res.Elements, learned, configured)
	for i, el := range res.Elements {
		for _, s := range identityStrings(t, el.Identity) {
			if strings.Contains(s, learned) || strings.Contains(s, configured) {
				t.Errorf("els[%d] identity field %q holds a collected or configured value", i, s)
			}
		}
	}
	for i, el := range res.Elements {
		if el.Text == "Visible label" && el.Identity.Text != "Visible label" {
			t.Errorf("els[%d] unrelated Identity.Text cleared: %+v", i, el.Identity)
		}
	}
}

// idChain builds the reviewer's ID-only exposure chain: independent elements, element 0 sensitive; element i's
// ResourceID (256-byte prefix) contains element i-1's text.
func idChain(n int) []distiller.Element {
	prefix := strings.Repeat("p", 256)
	els := make([]distiller.Element, n)
	for i := range els {
		text := fmt.Sprintf("VALUE_%05d_X", i)
		els[i] = distiller.Element{Role: distiller.RoleText, Text: text, ParentIndex: -1, Actions: []string{},
			Identity: distiller.Identity{Text: text}}
		if i > 0 {
			id := prefix + fmt.Sprintf("VALUE_%05d_X", i-1)
			els[i].ResourceID = id
			els[i].Identity.ResourceID = id
		}
	}
	els[0].Sensitive = true
	return els
}

// timeBudget scales a hang guard for the race detector, which slows memory access several times.
func timeBudget(d time.Duration) time.Duration {
	if raceEnabled {
		return 10 * d
	}
	return d
}

// Finding 10: an ID-only exposure chain closes in linear work, each edge visited once. At 64,000 elements a
// quadratic index scan takes minutes, far past the hang guard.
func TestIDOnlyChainLinear(t *testing.T) {
	const n = 64000
	els := idChain(n)
	var st closureStats
	start := time.Now()
	if _, err := elements(els, Policy{}, &st); err != nil {
		t.Fatalf("Elements: %v", err)
	}
	elapsed := time.Since(start)
	for i := range els {
		if !els[i].Sensitive {
			t.Fatalf("els[%d] not sensitive", i)
		}
		if els[i].Text != Replacement || (i > 0 && els[i].ResourceID != Replacement) {
			t.Fatalf("els[%d] = %+v, want text and ID redacted", i, els[i])
		}
	}
	if st.edgesVisited != st.edges {
		t.Errorf("edges visited %d, want each of %d edges once", st.edgesVisited, st.edges)
	}
	// Edges are fixed by the input (3n-1 here): this bounds the index's size, not its work. The work is bounded by
	// edgesVisited == edges above and, for the index scan, by the hang guard at this size.
	if st.edges > 4*n {
		t.Errorf("edges indexed %d for %d elements, want at most %d (linear)", st.edges, n, 4*n)
	}
	if limit := timeBudget(10 * time.Second); elapsed > limit {
		t.Errorf("%d-element ID chain took %v, want under %v (hang guard)", n, elapsed, limit)
	}
}

// Finding 10: more than maxEdges value-to-receiver edges fails with RESOURCE_LIMIT and rewrites nothing.
func TestIDEdgeLimit(t *testing.T) {
	// 1,001 distinct one-letter-prefixed values, each contained in 1,000 IDs: 1,001,000 edges > 1,000,000.
	const nVals, nIDs = 1001, 1000
	var all strings.Builder
	els := make([]distiller.Element, 0, nVals+nIDs)
	for v := 0; v < nVals; v++ {
		text := fmt.Sprintf("<%04d>", v)
		all.WriteString(text)
		els = append(els, distiller.Element{Role: distiller.RoleText, Text: text, ParentIndex: -1, Actions: []string{}})
	}
	id := all.String()
	for k := 0; k < nIDs; k++ {
		els = append(els, distiller.Element{Role: distiller.RoleText, ResourceID: id, ParentIndex: -1, Actions: []string{}})
	}
	els[0].Sensitive = true
	before := mustJSON(t, els)
	n, err := Elements(els, Policy{})
	if err == nil || !strings.Contains(err.Error(), "RESOURCE_LIMIT") {
		t.Fatalf("err = %v, want RESOURCE_LIMIT", err)
	}
	if n != 0 || !bytes.Equal(mustJSON(t, els), before) {
		t.Fatalf("partial result on RESOURCE_LIMIT: n=%d", n)
	}
}

// countingWriter counts the Write calls and bytes that reach the underlying writer.
type countingWriter struct{ calls, bytes int }

func (c *countingWriter) Write(p []byte) (int, error) {
	c.calls++
	c.bytes += len(p)
	return len(p), nil
}

// Finding 11: one Write of many short lines is linear. Without detectors the complete lines go out in one
// underlying Write; per-line processing (the quadratic regression) makes one call per line.
func TestNewWriterShortLinesLinear(t *testing.T) {
	in := bytes.Repeat([]byte("x\n"), 512*1024/2)
	cw := &countingWriter{}
	w := NewWriter(cw, Policy{})
	start := time.Now()
	if _, err := w.Write(in); err != nil {
		t.Fatal(err)
	}
	if cw.calls != 1 || cw.bytes != len(in) {
		t.Errorf("Write made %d underlying writes of %d bytes, want 1 of %d", cw.calls, cw.bytes, len(in))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if cw.calls != 1 {
		t.Errorf("Close made %d more underlying writes, want none", cw.calls-1)
	}
	if elapsed, limit := time.Since(start), timeBudget(10*time.Second); elapsed > limit {
		t.Errorf("512 KiB of short lines took %v, want under %v (hang guard)", elapsed, limit)
	}
}

func BenchmarkWriterShortLines(b *testing.B) {
	in := bytes.Repeat([]byte("x\n"), 64*1024/2)
	b.SetBytes(int64(len(in)))
	for i := 0; i < b.N; i++ {
		w := NewWriter(io.Discard, Policy{SecretValues: []string{"SYNTHETIC_FIRST\nSYNTHETIC_SECOND"}})
		if _, err := w.Write(in); err != nil {
			b.Fatal(err)
		}
		if err := w.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
