package healer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/testspec"
)

// FuzzApply: whatever bytes decode as a patch, Apply either leaves the source untouched or changes only the
// patched steps' target selectors.
func FuzzApply(f *testing.F) {
	src, err := os.ReadFile(filepath.Join(fixtureDir, "login.fahis.yaml"))
	if err != nil {
		f.Fatal(err)
	}
	valid := func(step string) string {
		p := &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src), Proposals: []Proposal{submitProposal("submit-login")}}
		p.Proposals[0].StepID = step
		b, _ := p.Encode()
		return string(b)
	}
	seed := valid("submit")
	f.Add([]byte(seed))
	for _, step := range []string{"home-shown", "pause", "open", "bye", "user", "pass", "nope"} {
		f.Add([]byte(valid(step)))
	}
	for _, m := range []string{`"predicate": {"kind": "exists"}`, `"text": "x"`, `"expected": "x"`, `"appId": "dev.evil"`,
		`"secret": "password"`, `"timeoutMs": 1`} {
		f.Add([]byte(strings.Replace(seed, `"schemaVersion": 1,`, `"schemaVersion": 1, `+m+",", 1)))
		f.Add([]byte(strings.Replace(seed, `"stepId"`, m+`, "stepId"`, 1)))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		path := filepath.Join(dir, srcName)
		if err := os.WriteFile(path, src, 0o644); err != nil {
			t.Fatal(err)
		}
		p, err := DecodePatch(data)
		if err != nil {
			return
		}
		choose := map[string]int{}
		for _, pr := range p.Proposals {
			choose[pr.StepID] = 1
		}
		res, err := Apply(p, ApplyOptions{Dir: dir, Choose: choose})
		got, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if err != nil {
			if !bytes.Equal(got, src) {
				t.Fatalf("a failed apply changed the source: %v", err)
			}
			return
		}
		old, err := testspec.Parse(src, srcName)
		if err != nil {
			t.Fatal(err)
		}
		nw, err := testspec.Parse(got, srcName)
		if err != nil {
			t.Fatalf("the patched file does not parse: %v", err)
		}
		if sha256Hex(got) != res.NewSha256 {
			t.Fatal("reported hash differs from the file")
		}
		// Independent guard: only the patched steps' target selectors may differ, and only to a proposal's.
		patched := map[string]bool{}
		for _, id := range res.Steps {
			patched[id] = true
		}
		if len(old.Steps) != len(nw.Steps) {
			t.Fatal("step count changed")
		}
		for i := range nw.Steps {
			if !patched[nw.Steps[i].ID] {
				continue
			}
			o := old.Steps[i]
			if o.Action.Target == nil || o.Action.Target.Selector == nil || o.Action.Op == "wait" || o.Action.Op == "assert" ||
				o.Action.Op == "launch" || o.Action.Op == "terminate" {
				t.Fatalf("patched step %s is not a selector action", o.ID)
			}
			ok := false
			ns, _ := json.Marshal(nw.Steps[i].Action.Target.Selector)
			for _, pr := range p.Proposals {
				if b, _ := json.Marshal(pr.NewSelector); pr.StepID == o.ID && bytes.Equal(b, ns) {
					ok = true
				}
			}
			if !ok {
				t.Fatalf("step %s got a selector no proposal names", o.ID)
			}
			tg := *nw.Steps[i].Action.Target
			tg.Selector = o.Action.Target.Selector
			nw.Steps[i].Action.Target = &tg
		}
		if !reflect.DeepEqual(old, nw) {
			t.Fatal("the patched file differs from the source beyond target selectors")
		}
	})
}
