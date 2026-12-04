package healer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

var (
	runIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	stateFilePattern = regexp.MustCompile(`^healing/[0-9]+\.json$`)
)

// ProposeOptions selects the failed run to repair.
type ProposeOptions struct {
	RunsDir string // --output, default ".fahis/runs"
	RunID   string
	Test    string // --test PATH; required when the run's repairable failures span more than one source file
	Dir     string // working directory sourcePath is relative to
	Root    string // project folder run_flow files must stay inside; "" = the test's own folder
	Log     io.Writer
}

// Propose builds a patch from a failed run's record and its recorded failure state. It reads files only: the
// run record is never modified and the run stays failed.
func Propose(o ProposeOptions) (*Patch, error) {
	if o.RunsDir == "" {
		o.RunsDir = ".fahis/runs"
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if !runIDPattern.MatchString(o.RunID) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid run id %q", o.RunID))
	}
	runDir := filepath.Join(o.RunsDir, o.RunID)
	rec, err := readRecord(filepath.Join(runDir, runRecordFile))
	if err != nil {
		return nil, err
	}
	var repairable []recordTest
	for _, t := range rec.Tests {
		if t.Result == "failed" && t.Repair.Status == "available" {
			repairable = append(repairable, t)
		}
	}
	if len(repairable) == 0 {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("run %s has no locator failure to repair", o.RunID))
	}
	var paths []string
	for _, t := range repairable {
		if !slices.Contains(paths, t.Path) {
			paths = append(paths, t.Path)
		}
	}
	if o.Test != "" {
		want := filepath.ToSlash(filepath.Clean(o.Test))
		var keep []recordTest
		for _, t := range repairable {
			if filepath.ToSlash(filepath.Clean(t.Path)) == want {
				keep = append(keep, t)
			}
		}
		if len(keep) == 0 {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--test %s is not among the repairable tests: %s", o.Test, strings.Join(paths, ", ")))
		}
		repairable = keep
	} else if len(paths) > 1 {
		return nil, errcode.New(errcode.InvalidInput, "the run's repairable failures span several test files, pass --test: "+strings.Join(paths, ", "))
	}

	rec0 := repairable[0]
	srcPath := rec0.Path
	abs := filepath.FromSlash(srcPath)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(o.Dir, abs)
	}
	rel, err := filepath.Rel(o.Dir, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is outside the working directory", srcPath))
	}
	src, err := sourceFile(o.Dir, filepath.ToSlash(rel))
	if err != nil {
		return nil, err
	}
	defer src.Close()
	data, _, err := readSource(src, srcPath)
	if err != nil {
		return nil, err
	}
	sum := sha256Hex(data)
	if sum != rec0.SHA256 {
		return nil, errcode.New(errcode.PreconditionFailed, "source changed since the run; run the test again")
	}
	test, err := testspec.ParseBytes(data, filepath.Join(o.Dir, rel), o.Root)
	if err != nil {
		return nil, err
	}

	patch := &Patch{SchemaVersion: PatchSchemaVersion, SourcePath: filepath.ToSlash(rel), SourceSha256: sum, Proposals: []Proposal{}}
	done := map[string]bool{}
	var skipped error
	for _, t := range repairable {
		if done[t.Repair.StepID] {
			continue
		}
		props, err := proposeTest(runDir, t, test)
		if err != nil {
			fmt.Fprintf(o.Log, "skipped %s step %s: %s\n", t.Path, t.Repair.StepID, errMessage(err))
			if skipped == nil && errcode.CodeOf(err) == errcode.InvalidInput {
				skipped = err
			}
			continue
		}
		if len(props) > 0 {
			done[t.Repair.StepID] = true
			patch.Proposals = append(patch.Proposals, props...)
		}
	}
	if len(patch.Proposals) == 0 {
		if skipped != nil {
			return nil, skipped
		}
		return nil, errcode.New(errcode.PreconditionFailed, "no compatible candidate")
	}
	if err := patch.Validate(); err != nil {
		return nil, err
	}
	return patch, nil
}

// proposeTest ranks the candidates of one failed test. A nil error with no proposals means "nothing to propose".
func proposeTest(runDir string, t recordTest, test *testspec.Test) ([]Proposal, error) {
	if !stateFilePattern.MatchString(t.Repair.StateFile) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid stateFile %q", t.Repair.StateFile))
	}
	statePath := filepath.Join(runDir, filepath.FromSlash(t.Repair.StateFile))
	if fi, err := os.Lstat(statePath); err != nil || !fi.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, "the healing state is not a regular file")
	}
	raw, err := readCapped(statePath, maxStateBytes)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot read the healing state", err)
	}
	st, err := DecodeState(raw)
	if err != nil {
		return nil, err
	}
	if st.StepID != t.Repair.StepID {
		return nil, errcode.New(errcode.InvalidInput, "the healing state belongs to another step")
	}
	var step *testspec.Step
	for i := range test.Steps {
		if test.Steps[i].ID == st.StepID {
			step = &test.Steps[i]
		}
	}
	if step == nil {
		return nil, errcode.New(errcode.PreconditionFailed, "the step no longer exists in the source")
	}
	if step.Action.Target == nil || step.Action.Target.Selector == nil {
		return nil, errcode.New(errcode.InvalidInput, "the step has no target selector")
	}
	old := *step.Action.Target.Selector
	if js, _ := json.Marshal(old); strings.Contains(string(js), "${") {
		return nil, errcode.New(errcode.InvalidInput, "the selector uses variables: repair by hand")
	}
	plat := driver.Platform(t.Platform)
	if _, _, err := test.Expand(plat); err != nil {
		return nil, err
	}
	expectedApp := test.App[plat]
	var fp *testspec.Fingerprint
	if f, ok := test.Fingerprints[step.ID]; ok {
		fp = &f
	}
	ev := EvidenceFrom(old, fp)
	cands, conf, err := Rank(ev, st, expectedApp)
	if err != nil {
		return nil, err
	}
	out := make([]Proposal, 0, len(cands))
	for i, c := range cands {
		pc := Low
		if i == 0 {
			pc = conf
		}
		out = append(out, Proposal{StepID: step.ID, OldSelector: old, NewSelector: c.NewSelector, Score: c.Score,
			Confidence: pc, Evidence: append([]string{}, c.Evidence...)})
	}
	return out, nil
}

// The healer reads the run record through these local shapes: the reporter imports the runner, which imports
// this package, so it cannot import the reporter. They name only the members the healer needs (run record
// schema version 1, written by internal/reporter).
const (
	runRecordFile          = "run.json"
	runRecordSchemaVersion = 1
)

type runRecord struct {
	SchemaVersion int          `json:"schemaVersion"`
	Tests         []recordTest `json:"tests"`
}

type recordTest struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Platform string `json:"platform"`
	Result   string `json:"result"`
	Repair   struct {
		Status    string `json:"status"`
		StepID    string `json:"stepId"`
		StateFile string `json:"stateFile"`
	} `json:"repair"`
}

func readRecord(path string) (*runRecord, error) {
	data, err := readCapped(path, maxStateBytes)
	if err != nil {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("no run record at %s", path))
	}
	var rec runRecord
	if err := json.Unmarshal(data, &rec); err != nil || rec.SchemaVersion != runRecordSchemaVersion {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is not a valid run record", path))
	}
	return &rec, nil
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// readCapped reads a regular file of at most max bytes.
func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readCappedFile(f, path, max)
}

// readCappedFile reads the open regular file f of at most max bytes; name is the path shown in errors.
func readCappedFile(f *os.File, name string, max int64) ([]byte, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%s is larger than %d bytes", name, max)
	}
	return data, nil
}
