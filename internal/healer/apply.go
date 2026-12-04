package healer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// ApplyOptions controls Apply.
type ApplyOptions struct {
	Dir    string         // working directory
	Root   string         // project folder run_flow files must stay inside; "" = the test's own folder
	Choose map[string]int // stepId -> 1-based index among that step's proposals (--choose STEP=N, repeatable)
	Check  bool           // verify only
	// Match is the project's textMatch profile, applied to a test that omits defaults.match exactly as run and
	// validate do. Empty means arabic.Default.
	Match arabic.Profile
}

// ApplyResult is what Apply did (or, with Check, would do).
type ApplyResult struct {
	SourcePath string   `json:"sourcePath"`
	OldSha256  string   `json:"oldSha256"`
	NewSha256  string   `json:"newSha256"`
	Steps      []string `json:"steps"` // patched step ids, patch order
	Written    bool     `json:"written"`
}

// rename renames beneath a root handle; tests replace it to simulate a failed replace.
var rename = func(r *safefs.Root, oldRel, newRel string) error { return r.Rename(oldRel, newRel) }

// Select picks exactly one proposal per step (SPEC §12.4), in first-appearance order of the steps.
func Select(p *Patch, choose map[string]int) ([]Proposal, error) {
	var order []string
	groups := map[string][]Proposal{}
	for _, pr := range p.Proposals {
		if _, ok := groups[pr.StepID]; !ok {
			order = append(order, pr.StepID)
		}
		groups[pr.StepID] = append(groups[pr.StepID], pr)
	}
	for id := range choose {
		if _, ok := groups[id]; !ok {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--choose names step %s, which the patch does not change", id))
		}
	}
	out := make([]Proposal, 0, len(order))
	for _, id := range order {
		list := groups[id]
		n, chosen := choose[id]
		switch {
		case len(list) == 1 && (!chosen || n == 1):
			n = 1
		case len(list) > 1 && chosen && n >= 1 && n <= len(list):
		case len(list) > 1 && !chosen:
			return nil, errcode.New(errcode.InvalidInput,
				fmt.Sprintf("step %s has %d proposals; keep one or pass --choose %s=N", id, len(list), id))
		default:
			return nil, errcode.New(errcode.InvalidInput,
				fmt.Sprintf("--choose %s=%d is out of range (step %s has %d proposals)", id, n, id, len(list)))
		}
		out = append(out, list[n-1])
	}
	return out, nil
}

var errMore = "patch would change more than a target selector"

// Apply verifies the patch against the source and rewrites the chosen steps' target selectors atomically.
// Nothing is written unless every check passes.
func Apply(p *Patch, o ApplyOptions) (*ApplyResult, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	chosen, err := Select(p, o.Choose)
	if err != nil {
		return nil, err
	}

	src, err := sourceFile(o.Dir, p.SourcePath)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	data, mode, err := readSource(src, p.SourcePath)
	if err != nil {
		return nil, err
	}
	if sha256Hex(data) != p.SourceSha256 {
		return nil, errcode.New(errcode.PreconditionFailed, "source changed since the patch was proposed")
	}
	old, err := testspec.ParseBytes(data, filepath.Join(o.Dir, filepath.FromSlash(p.SourcePath)), o.Root)
	if err != nil {
		return nil, err
	}
	match := o.Match
	if match == "" {
		match = arabic.Default
	}
	old.ApplyProjectMatch(match)

	byID := map[string]selector.Selector{}
	ids := make([]string, 0, len(chosen))
	for _, pr := range chosen {
		step := findStep(old.Steps, pr.StepID)
		if step == nil {
			return nil, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("step %s does not exist in %s", pr.StepID, p.SourcePath))
		}
		switch step.Action.Op {
		case action.OpWait, action.OpAssert, action.OpLaunch, action.OpTerminate:
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("step %s: only an action's target selector can be patched", pr.StepID))
		}
		if step.Action.Target == nil || step.Action.Target.Selector == nil {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("step %s: only an action's target selector can be patched", pr.StepID))
		}
		// Both selectors are compared and written with every match profile explicit, the way testspec.Parse
		// reads the file: an omitted match means the test's defaults.match.
		oldSel, newSel := withMatch(pr.OldSelector, old.Defaults.Match), withMatch(pr.NewSelector, old.Defaults.Match)
		cur, _ := json.Marshal(*step.Action.Target.Selector)
		want, _ := json.Marshal(oldSel)
		if !bytes.Equal(cur, want) {
			return nil, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("step %s: selector differs from the patch's oldSelector", pr.StepID))
		}
		if weakens(oldSel, newSel, old.Defaults.Match) {
			return nil, errcode.New(errcode.InvalidInput, "repair cannot weaken matching")
		}
		byID[pr.StepID] = newSel
		ids = append(ids, pr.StepID)
	}

	newBytes, err := rewrite(data, byID)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, errMore, err)
	}
	if err := guard(old, newBytes, filepath.Join(o.Dir, filepath.FromSlash(p.SourcePath)), o.Root, byID); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, errMore, err)
	}
	res := &ApplyResult{SourcePath: p.SourcePath, OldSha256: p.SourceSha256, NewSha256: sha256Hex(newBytes), Steps: ids}
	if o.Check {
		return res, nil
	}
	if err := replaceFile(src, p.SourcePath, p.SourceSha256, newBytes, mode); err != nil {
		return nil, err
	}
	res.Written = true
	return res, nil
}

// source is a patch's source file: a handle on the working directory and the file's path relative to it. Every
// read, the temporary file and the replacing rename go through the handle, so a directory swapped for a symlink
// after sourceFile's check cannot redirect them outside the working directory (SPEC §17.4).
type source struct {
	root *safefs.Root
	rel  string // slash-separated, relative to root
}

func (s *source) Close() error { return s.root.Close() }

// sourceFile resolves the patch's source path under dir, refuses a parent directory that leaves dir, and opens dir
// as the root every later step uses.
func sourceFile(dir, rel string) (*source, error) {
	if dir == "" {
		dir = "."
	}
	src := filepath.Join(dir, filepath.FromSlash(rel))
	rd, err1 := filepath.EvalSymlinks(dir)
	pd, err2 := filepath.EvalSymlinks(filepath.Dir(src))
	if err1 != nil || err2 != nil {
		return nil, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("cannot find %s", rel))
	}
	if r, err := filepath.Rel(rd, pd); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is outside the working directory", rel))
	}
	local, err := filepath.Rel(dir, src)
	if err != nil || !filepath.IsLocal(local) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is outside the working directory", rel))
	}
	root, err := safefs.OpenExisting(dir)
	if err != nil {
		return nil, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("cannot find %s", rel))
	}
	return &source{root: root, rel: filepath.ToSlash(local)}, nil
}

// readSource reads the source (a regular file, at most testspec.MaxBytes) through the root handle and returns its
// bytes and permission bits; name is the path shown in messages.
func readSource(src *source, name string) ([]byte, os.FileMode, error) {
	fi, err := src.root.Lstat(src.rel)
	if err != nil {
		return nil, 0, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("cannot find %s", name))
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is not a regular file (symbolic links are refused)", name))
	}
	f, err := src.root.OpenFile(src.rel, os.O_RDONLY, 0)
	if err != nil {
		return nil, 0, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot read %s", name), err)
	}
	defer f.Close()
	data, err := readCappedFile(f, name, testspec.MaxBytes)
	if err != nil {
		return nil, 0, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot read %s", name), err)
	}
	return data, fi.Mode().Perm(), nil
}

func findStep(steps []testspec.Step, id string) *testspec.Step {
	for i := range steps {
		if steps[i].ID == id {
			return &steps[i]
		}
	}
	return nil
}

// withMatch returns a copy of s in which every text and name match names its profile; an omitted one takes def
// (the test's defaults.match), exactly as testspec.Parse fills it.
func withMatch(s selector.Selector, def arabic.Profile) selector.Selector {
	if def == "" {
		def = arabic.Default
	}
	fill := func(m *selector.TextMatch) *selector.TextMatch {
		if m == nil {
			return nil
		}
		c := *m
		if c.Match == "" {
			c.Match = def
		}
		return &c
	}
	s.Text, s.Name = fill(s.Text), fill(s.Name)
	if s.Within != nil {
		w := *s.Within
		w.Text, w.Name = fill(w.Text), fill(w.Name)
		s.Within = &w
	}
	return s
}

// weakens reports whether next uses a lossy matching profile that old did not already use. A lossy profile equal
// to def (the test's own default) is allowed for a field old did not constrain; a field whose old match was not
// lossy (a step that chose exact) is never loosened, whatever the default.
func weakens(old, next selector.Selector, def arabic.Profile) bool {
	lossy := func(n, o *selector.TextMatch) bool {
		if n == nil || !arabic.Profile(n.Match).Lossy() {
			return false
		}
		if o != nil && !arabic.Profile(o.Match).Lossy() {
			return true
		}
		return n.Match != def && (o == nil || o.Match != n.Match)
	}
	if lossy(next.Text, old.Text) || lossy(next.Name, old.Name) {
		return true
	}
	if next.Within != nil {
		var ow selector.Atom
		if old.Within != nil {
			ow = *old.Within
		}
		if lossy(next.Within.Text, ow.Text) || lossy(next.Within.Name, ow.Name) {
			return true
		}
	}
	return false
}

// rewrite replaces the selector value of each listed step through the YAML node API, keeping comments.
func rewrite(data []byte, byID map[string]selector.Selector) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("the source is not a mapping")
	}
	steps := mapValue(doc.Content[0], "steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("the source has no steps")
	}
	for id, ns := range byID {
		sel, err := selectorNode(steps, id)
		if err != nil {
			return nil, err
		}
		node, err := nodeOf(ns)
		if err != nil {
			return nil, err
		}
		node.HeadComment, node.LineComment, node.FootComment = sel.node.HeadComment, sel.node.LineComment, sel.node.FootComment
		*sel.node = *node
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type selRef struct{ node *yaml.Node }

// selectorNode finds steps[id].<action>.target.selector.
func selectorNode(steps *yaml.Node, id string) (selRef, error) {
	for _, st := range steps.Content {
		if st.Kind != yaml.MappingNode {
			continue
		}
		if v := mapValue(st, "id"); v == nil || v.Kind != yaml.ScalarNode || v.Value != id {
			continue
		}
		for i := 0; i+1 < len(st.Content); i += 2 {
			switch st.Content[i].Value {
			case "id", "description", "platforms", "optional":
				continue
			}
			body := st.Content[i+1]
			if body.Kind != yaml.MappingNode {
				continue
			}
			tgt := mapValue(body, "target")
			if tgt == nil || tgt.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(tgt.Content); j += 2 {
				if tgt.Content[j].Value == "selector" {
					return selRef{tgt.Content[j+1]}, nil
				}
			}
		}
	}
	return selRef{}, fmt.Errorf("step %s has no target selector in the YAML", id)
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// nodeOf builds a block-style YAML node from a selector.
func nodeOf(s selector.Selector) (*yaml.Node, error) {
	js, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(js, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, fmt.Errorf("unexpected selector node")
	}
	n := doc.Content[0]
	clearStyle(n)
	return n, nil
}

func clearStyle(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		clearStyle(c)
	}
}

// guard proves the rewritten bytes differ from the old test only in the patched steps' target selectors.
func guard(old *testspec.Test, newBytes []byte, name, root string, byID map[string]selector.Selector) error {
	nw, err := testspec.ParseBytes(newBytes, name, root)
	if err != nil {
		return err
	}
	nw.ApplyProjectMatch(old.Defaults.Match) // the effective default old already carries
	for id, want := range byID {
		step := findStep(nw.Steps, id)
		if step == nil || step.Action.Target == nil || step.Action.Target.Selector == nil {
			return fmt.Errorf("step %s lost its selector", id)
		}
		a, _ := json.Marshal(*step.Action.Target.Selector)
		b, _ := json.Marshal(want)
		if !bytes.Equal(a, b) {
			return fmt.Errorf("step %s: the selector in the rewritten file differs from the proposal", id)
		}
	}
	restored := *nw
	restored.Steps = slices.Clone(nw.Steps)
	for i, st := range restored.Steps {
		if _, ok := byID[st.ID]; !ok {
			continue
		}
		o := findStep(old.Steps, st.ID)
		t := *st.Action.Target
		t.Selector = o.Action.Target.Selector
		restored.Steps[i].Action.Target = &t
	}
	if !reflect.DeepEqual(*old, restored) {
		return fmt.Errorf("the rewritten file differs beyond the selectors")
	}
	if !slices.Equal(issueStrings(old.Validate(false)), issueStrings(nw.Validate(false))) {
		return fmt.Errorf("the validation findings changed")
	}
	return nil
}

func issueStrings(is []testspec.Issue) []string {
	out := make([]string, len(is))
	for i, x := range is {
		out[i] = x.String()
	}
	return out
}

// replaceFile re-checks the source hash, then replaces it atomically through the root handle (synced temporary
// file in the same directory with the source's permission bits, rename over the source). The source stays
// untouched on any error.
func replaceFile(src *source, name, wantSha string, content []byte, mode os.FileMode) error {
	cur, _, rerr := readSource(src, name)
	if rerr != nil {
		return rerr
	}
	if sha256Hex(cur) != wantSha {
		return errcode.New(errcode.PreconditionFailed, "source changed since the patch was proposed")
	}
	fail := func(cause error) error {
		return errcode.Wrap(errcode.DriverError, "cannot replace "+name, cause)
	}
	tmp, err := src.root.WriteTemp(src.rel, content, mode)
	if err != nil {
		return fail(err)
	}
	if err := rename(src.root, tmp, src.rel); err != nil {
		_ = src.root.Remove(tmp)
		return fail(err)
	}
	return nil
}
