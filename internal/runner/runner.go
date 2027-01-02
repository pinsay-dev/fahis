// Package runner replays validated YAML tests deterministically (SPEC §3 pass rule, §11.3-11.4, §12.3): steps run
// in order with explicit synchronization only, there is no LLM call, no hidden fallback and no automatic
// coordinate recovery, and a mutation whose outcome is uncertain is never repeated.
package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/orchestrator"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// Options configures a run.
type Options struct {
	Config        config.Config
	Opener        target.Opener
	Targets       []string      // --target (repeatable); empty -> the one compatible target, else INVALID_INPUT
	Timeout       time.Duration // per-attempt deadline, default 2m
	Retries       int           // default 0, max 5
	AllowOptional bool
	FailFast      bool
	Tags          []string          // OR; empty = all; none selected = INVALID_INPUT
	Vars          map[string]string // --var: overrides a declared variable of every test that declares it
	ProjectRoot   string            // folder run_flow files must stay inside; "" = each test's own folder
	Workers       string            // --workers or resources.workers; "" = auto
	// Scheduler builds the scheduler for the units of a run; nil -> orchestrator.New with SystemTelemetry and Config.Resources.
	Scheduler     func(ctx context.Context, units []orchestrator.Request) (*orchestrator.Scheduler, error)
	Healing       string // "propose" (default when "") or "off": record the failure state of a locator failure
	Home, SDKRoot string
	Lock          buildinfo.Lock
	Now           func() time.Time
	Log           io.Writer // stderr

	RecordBaselines bool   // --record-baselines: write a candidate for every visual_match crop
	RunsDir         string // run dir = filepath.Join(RunsDir, runID)
}

const (
	// DefaultTimeout is the per-test deadline when Options.Timeout is zero.
	DefaultTimeout = 2 * time.Minute
	// MaxRetries bounds Options.Retries.
	MaxRetries = 5
)

// Variables so tests can shorten them.
var (
	// cleanupBudget is the separate budget of the finally steps and the session close (SPEC §12.3).
	cleanupBudget = 15 * time.Second
	// closeBudget is the session close's own budget when the finally steps used up cleanupBudget.
	closeBudget = 10 * time.Second
)

// opCapability maps an action to the capability the Android driver reports for it (driver.go Capabilities):
// tap, long_press, fill, physical_swipe (swipe), logical_navigation (navigate), dpad (press_dpad); waits and
// assertions read the tree. launch and terminate need no capability. Predicate kind layout_direction also needs
// the layout_direction capability.
var opCapability = map[string]driver.CapabilityName{
	action.OpTap:       driver.CapTap,
	action.OpLongPress: driver.CapLongPress,
	action.OpFill:      driver.CapFill,
	action.OpSwipe:     driver.CapPhysicalSwipe,
	action.OpNavigate:  driver.CapLogicalNavigation,
	action.OpPressDPad: driver.CapDPad,
	action.OpWait:      driver.CapTree,
	action.OpAssert:    driver.CapTree,

	action.OpOpenLink:     driver.CapDeepLink,
	action.OpPressKey:     driver.CapKeyPress,
	action.OpHideKeyboard: driver.CapKeyPress,
	action.OpEraseText:    driver.CapFill,
	action.OpClearState:   driver.CapAppReset,
	action.OpAddMedia:     driver.CapMediaPush,
}

// appResetBudget is added to the driver bound of a step that resets the app (clear_state, launch with clearState):
// on an iOS simulator the reset copies, uninstalls and reinstalls the app, which takes far longer than a tap on a
// busy machine (T37: a 3-core CI runner).
const appResetBudget = 120 * time.Second

// cloudActionBudget is added to the driver bound of an action on a cloud device: a fill there is about 30 calls to the
// hub, each a network round trip, and a read of a busy app is held for up to 8 s (measured on TestingBot). A launch
// keeps the plain bound: it is few calls, and startCrash asks about an app that died in it.
const cloudActionBudget = 30 * time.Second

// needsAppReset reports whether a step resets the app under test.
func needsAppReset(s testspec.Step) bool {
	for _, c := range capabilitiesOf(s) {
		if c == driver.CapAppReset {
			return true
		}
	}
	return false
}

// capabilitiesOf returns the capabilities a step needs.
func capabilitiesOf(s testspec.Step) []driver.CapabilityName {
	var out []driver.CapabilityName
	if c, ok := opCapability[s.Action.Op]; ok {
		out = append(out, c)
	}
	if s.Action.Op == action.OpLaunch {
		if len(s.Action.Permissions) > 0 {
			out = append(out, driver.CapPermissions)
		}
		if s.Action.ClearState != nil && *s.Action.ClearState {
			out = append(out, driver.CapAppReset)
		}
	}
	if p := s.Action.Predicate; p != nil && p.Kind == assertion.KindLayoutDirection {
		out = append(out, driver.CapLayoutDirection)
	}
	if p := s.Action.Predicate; p != nil && p.Kind == assertion.KindVisualMatch {
		out = append(out, driver.CapScreenshot)
	}
	return out
}

// ExpandPaths expands files and directories (recursively *.fahis.yaml and *.fahis.yml) into a deduplicated list
// sorted by forward-slash path. A file argument is kept whatever its name: Run and validate reject what is not a test.
func ExpandPaths(paths []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = filepath.Clean(p)
		k := filepath.ToSlash(p)
		if !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: no such file or directory", p), err)
		}
		if !info.IsDir() {
			add(p)
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && isTestFile(path) {
				add(path)
			}
			return nil
		})
		if err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot read directory", p), err)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(filepath.ToSlash(a), filepath.ToSlash(b)) })
	return out, nil
}

// isTestFile reports whether path is a test: *.fahis.yaml or *.fahis.yml, never a *.fahis-flow.yaml/.yml flow file.
func isTestFile(path string) bool {
	if strings.HasSuffix(path, ".fahis-flow.yaml") || strings.HasSuffix(path, ".fahis-flow.yml") {
		return false
	}
	return strings.HasSuffix(path, ".fahis.yaml") || strings.HasSuffix(path, ".fahis.yml")
}

type loadedTest struct {
	path string
	sha  string
	test *testspec.Test
}

// withDefaults fills the zero values of o and rejects what is out of range.
func (o Options) withDefaults() (Options, error) {
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Timeout < 0 {
		return o, errcode.New(errcode.InvalidInput, "timeout must be positive")
	}
	if o.Retries < 0 || o.Retries > MaxRetries {
		return o, errcode.New(errcode.InvalidInput, fmt.Sprintf("retries must be between 0 and %d", MaxRetries))
	}
	switch o.Healing {
	case "":
		o.Healing = "propose"
	case "propose", "off":
	default:
		return o, errcode.New(errcode.InvalidInput, fmt.Sprintf("healing must be off or propose (got %q)", o.Healing))
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.Opener == nil {
		return o, errcode.New(errcode.InvalidInput, "no target opener")
	}
	return o, nil
}

// Run parses and validates every file before any device is touched, then replays the tests one after another.
// A file that is not a validated test, or a --tag that selects no test, makes Run return INVALID_INPUT (exit 2) with
// nothing executed and no run record.
func Run(ctx context.Context, files []string, o Options) (*RunResult, error) {
	o, err := o.withDefaults()
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, errcode.New(errcode.InvalidInput, "no test files")
	}

	tests, err := loadAll(files, o.ProjectRoot, o.Config.MatchProfile())
	if err != nil {
		return nil, err
	}
	if tests, err = selectByTags(tests, o.Tags, o.Log); err != nil {
		return nil, err
	}
	if err := applyVars(tests, o.Vars); err != nil { // after the tags: only the tests that run count
		return nil, err
	}

	runID, err := newRunID(o.Now())
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot create a run id", err)
	}
	res := &RunResult{RunID: runID, Started: o.Now().UTC(), FahisVersion: buildinfo.Version, Tests: []TestResult{},
		Privacy: Privacy{Screenshots: o.Config.Privacy.Screenshots, FailureScreenshots: o.Config.Privacy.FailureScreenshots,
			Video: o.Config.Privacy.Video}}
	for _, name := range o.Config.AllowedSecretEnv {
		if v := os.Getenv(name); v != "" {
			res.SecretValues = append(res.SecretValues, v)
		}
	}

	targets, err := selectTargets(o) // tests is never empty here: loadAll and selectByTags refuse that
	if err != nil {
		return nil, err
	}

	workers, err := orchestrator.ParseWorkers(o.Workers)
	if err != nil {
		return nil, err
	}
	var units []unit
	for _, lt := range tests {
		for _, name := range targets {
			plat := driver.Platform(o.Config.Targets[name].Platform)
			if !slices.Contains(lt.test.Platforms, plat) {
				continue
			}
			units = append(units, unit{lt: lt, target: name, plat: plat, req: o.requestFor(lt, name)})
		}
		if !hasCompatible(lt.test, o.Config, targets) {
			units = append(units, unit{lt: lt, none: true, targets: targets})
		}
	}
	var reqs []orchestrator.Request
	for _, u := range units {
		if !u.none {
			reqs = append(reqs, u.req)
		}
	}
	var sched *orchestrator.Scheduler
	if len(reqs) > 0 {
		if o.Scheduler != nil {
			sched, err = o.Scheduler(ctx, reqs)
		} else {
			sched, err = orchestrator.New(ctx, orchestrator.Options{
				Resources: o.Config.Resources, Workers: workers, Source: orchestrator.SystemTelemetry{},
			}, reqs)
		}
		if err != nil {
			return nil, err
		}
	}

	r := &runCtx{o: o, runID: runID, secrets: res.SecretValues}
	res.Tests = append(res.Tests, r.runUnits(ctx, units, sched)...)
	if sched != nil {
		sum := sched.Summary()
		res.Scheduling = &sum
	}
	for i := range res.Tests {
		if res.Tests[i].Repair != nil {
			res.Tests[i].Repair.StateFile = fmt.Sprintf("healing/%d.json", i)
		}
	}

	codes := make([]int, 0, len(res.Tests)+1)
	for _, t := range res.Tests {
		codes = append(codes, t.ExitCode)
	}
	if ctx.Err() != nil {
		codes = append(codes, errcode.ExitCancelled)
	}
	res.ExitCode = errcode.Aggregate(codes)
	res.DurationMs = o.Now().Sub(res.Started).Milliseconds()
	return res, nil
}

func hasCompatible(t *testspec.Test, cfg config.Config, targets []string) bool {
	for _, n := range targets {
		if slices.Contains(t.Platforms, driver.Platform(cfg.Targets[n].Platform)) {
			return true
		}
	}
	return false
}

// noTarget is the result of a test that no selected target can run: a failure, never a skip (skips are not coverage).
func noTarget(lt loadedTest, targets []string) TestResult {
	msg := "no compatible target"
	if len(targets) > 0 {
		msg += ": selected " + strings.Join(targets, ", ")
	}
	return TestResult{
		Path: filepath.ToSlash(lt.path), Name: lt.test.Name, SHA256: lt.sha, Result: Failed,
		Attempts: []Attempt{{Number: 1, Result: Failed, ErrorCode: string(errcode.UnsupportedCapability), Steps: []StepResult{
			{ID: "preflight", Op: "preflight", Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability), Message: msg},
		}}},
		ExitCode: errcode.ExitPrerequisite,
	}
}

func loadAll(files []string, root string, match arabic.Profile) ([]loadedTest, error) {
	var bad []string
	var out []loadedTest
	for _, f := range files {
		if strings.HasSuffix(f, ".ts") {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: run does not execute TypeScript; export YAML", f))
		}
		t, err := testspec.ParseFile(f, root)
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s (%s)", f, errMsg(err)))
			continue
		}
		t.ApplyProjectMatch(match)
		if t.Status != testspec.StatusValidated || len(t.Validate(true)) > 0 {
			bad = append(bad, fmt.Sprintf("%s (not validated)", f))
			continue
		}
		data, err := readBounded(f)
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s (%s)", f, errMsg(err)))
			continue
		}
		sum := sha256.Sum256(data)
		out = append(out, loadedTest{path: f, sha: hex.EncodeToString(sum[:]), test: t})
	}
	if len(bad) > 0 {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("run needs validated test files: %s. Check each with `fahis validate --strict=false <file>`; when it shows no issue, set `status: validated` in the file (or run `fahis validate --promote <file>`)", strings.Join(bad, "; ")))
	}
	return out, nil
}

// applyVars replaces, in every test that declares it, the value of each --var variable. A name that no selected
// test declares as a variable (a secret name does not count) fails the run before any device work.
func applyVars(tests []loadedTest, vars map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		used := false
		for _, lt := range tests {
			if _, ok := lt.test.Variables[name]; !ok {
				continue
			}
			used = true
			lt.test.Variables = maps.Clone(lt.test.Variables)
			lt.test.Variables[name] = vars[name]
		}
		if !used {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("--var %s: no selected test declares it", name))
		}
	}
	return nil
}

func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot open test file", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, testspec.MaxBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot read test file", err)
	}
	return data, nil
}

func errMsg(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}

// selectByTags keeps the tests that have any of tags (all of them when tags is empty). Zero tests left is
// INVALID_INPUT, like zero test files: a mistyped --tag must not turn into an empty run that exits 0. A tag that
// matches no test while others match is named in a warning on log; the run goes on. Tags are quoted (a space in one
// shows) and named once; a comma in one gets a hint, since --tag smoke,login is the one tag "smoke,login".
func selectByTags(in []loadedTest, tags []string, log io.Writer) ([]loadedTest, error) {
	out := filterTags(in, tags)
	if len(tags) == 0 {
		return out, nil
	}
	var known []string
	for _, lt := range in {
		for _, tag := range lt.test.Tags {
			if !slices.Contains(known, tag) {
				known = append(known, tag)
			}
		}
	}
	slices.Sort(known)
	if len(out) == 0 {
		have := "none"
		if len(known) > maxListedTags {
			have = fmt.Sprintf("%s and %d more", listTags(known[:maxListedTags]), len(known)-maxListedTags)
		} else if len(known) > 0 {
			have = listTags(known)
		}
		files := "test files"
		if len(in) == 1 {
			files = "test file"
		}
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("no test has --tag %s (%d %s, tags in them: %s)%s",
			quoteTags(tags), len(in), files, have, commaHint(tags)))
	}
	var unmatched []string
	for _, tag := range tags {
		if !slices.Contains(known, tag) {
			unmatched = append(unmatched, tag)
		}
	}
	if len(unmatched) > 0 {
		// Best effort: a warning that cannot be written must not change the run, whose result and exit code stay.
		_, _ = fmt.Fprintf(log, "warning: no test has --tag %s%s\n", quoteTags(unmatched), commaHint(unmatched))
	}
	return out, nil
}

// maxListedTags caps the tags an error lists: the user looks for one, among possibly hundreds.
const maxListedTags = 20

// quoteTags names each tag once, quoted, in the order given.
func quoteTags(tags []string) string {
	var q []string
	for i, tag := range tags {
		if !slices.Contains(tags[:i], tag) {
			q = append(q, strconv.Quote(tag))
		}
	}
	return strings.Join(q, ", ")
}

// listTags lists the files' tags, each bare unless quoting changes it or it holds a comma or space, so a tag never
// breaks the message's line or its list.
func listTags(tags []string) string {
	q := make([]string, len(tags))
	for i, tag := range tags {
		q[i] = tag
		if strconv.Quote(tag) != `"`+tag+`"` || strings.ContainsAny(tag, ", ") {
			q[i] = strconv.Quote(tag)
		}
	}
	return strings.Join(q, ", ")
}

// commaHint explains the first tag that holds a comma: --tag takes one tag; "" when none does. The flags it suggests
// paste into a POSIX shell as the literal tags (shellQuote); when a piece holds a control or non-printable character
// no flags are suggested, so the message stays on one line.
func commaHint(tags []string) string {
	for _, tag := range tags {
		if strings.Contains(tag, ",") {
			var parts []string
			for _, p := range strings.Split(tag, ",") {
				if p = strings.TrimSpace(p); p == "" {
					continue
				}
				if strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) {
					parts = nil
					break
				}
				parts = append(parts, "--tag "+shellQuote(p))
			}
			if len(parts) == 0 {
				return fmt.Sprintf(" (%q is one tag: give one tag per flag)", tag)
			}
			return fmt.Sprintf(" (%q is one tag: give one tag per flag, %s)", tag, strings.Join(parts, " "))
		}
	}
	return ""
}

// shellQuote writes s as one literal POSIX shell word: bare when it holds only letters, digits and _@%+=:./-,
// otherwise in single quotes, each single quote in it ending the quoted part, escaped, and starting a new one.
func shellQuote(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_@%+=:./-", r)
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func filterTags(in []loadedTest, tags []string) []loadedTest {
	if len(tags) == 0 {
		return in
	}
	var out []loadedTest
	for _, lt := range in {
		for _, tag := range tags {
			if slices.Contains(lt.test.Tags, tag) {
				out = append(out, lt)
				break
			}
		}
	}
	return out
}

func newRunID(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "run_" + now.UTC().Format("20060102T150405Z") + "_" + hex.EncodeToString(b[:]), nil
}

// selectTargets resolves --target names, or the one compatible configured target.
func selectTargets(o Options) ([]string, error) {
	if len(o.Targets) > 0 {
		var out []string
		for _, n := range o.Targets {
			if _, ok := o.Config.Targets[n]; !ok {
				return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", n))
			}
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
		return out, nil
	}
	name, err := target.DefaultTarget(o.Config, "pass --target")
	if err != nil {
		return nil, err
	}
	return []string{name}, nil
}

type runCtx struct {
	o       Options
	runID   string
	secrets []string           // values no result may hold (RunResult.SecretValues)
	typed   session.TypedStore // what the run's tests typed and where, to mask the failure pictures
	seen    session.SeenStore  // what the run's tests typed and which sensitive texts they read, to mask the page's console
	n       atomic.Int64       // attempts started, for session ids
	stopped atomic.Bool        // --fail-fast: a unit did not pass, admit no more
	logMu   sync.Mutex         // serializes writes to o.Log across concurrent units
}

func (r *runCtx) logf(format string, args ...any) {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	fmt.Fprintf(r.o.Log, format, args...)
}

// unit is one (test, target) pair, or a test no selected target can run (none).
type unit struct {
	lt      loadedTest
	target  string
	plat    driver.Platform
	req     orchestrator.Request
	none    bool
	targets []string // selected targets, for the no-compatible-target message
}

// requestFor is the scheduler request of a test on a target. The Phase 3 runner only uses existing devices.
func (o Options) requestFor(lt loadedTest, name string) orchestrator.Request {
	t := o.Config.Targets[name]
	dev := t.Device
	if t.AVD != "" {
		dev = "avd:" + t.AVD // the serial is resolved in target open; the scheduler only needs a busy-key
	}
	if t.Worker != "" {
		dev = t.Worker + "/" + t.Device
	}
	if t.TestingBot != nil {
		dev = "testingbot/" + name // one busy key per TestingBot target: its tests run one at a time
	}
	return orchestrator.Request{Unit: filepath.ToSlash(lt.path) + "@" + name, Device: dev, Kind: orchestrator.KindExistingDevice}
}

// runUnits runs the units through the scheduler and returns their results in unit order. Units on different
// devices run concurrently up to the scheduler's slots; an active unit is never cancelled (fail-fast and memory
// pressure only stop new admissions). A test without a compatible target is resolved when it reaches the front.
func (r *runCtx) runUnits(ctx context.Context, units []unit, sched *orchestrator.Scheduler) []TestResult {
	results := make([]TestResult, len(units))
	pending := make([]int, len(units))
	for i := range pending {
		pending[i] = i
	}
	var wg sync.WaitGroup
	skipRest := func() {
		for _, i := range pending {
			u := units[i]
			if u.none {
				nt := noTarget(u.lt, nil)
				results[i] = TestResult{Path: nt.Path, Name: nt.Name, SHA256: nt.SHA256, Result: Skipped, Attempts: []Attempt{}}
			} else {
				results[i] = r.admit(ctx, u.lt, u.target, u.plat)
			}
		}
		pending = nil
	}
	for len(pending) > 0 {
		stopped := r.stopped.Load() || ctx.Err() != nil
		if stopped {
			skipRest()
			break
		}
		if u := units[pending[0]]; u.none {
			results[pending[0]] = noTarget(u.lt, u.targets)
			if r.o.FailFast {
				r.stopped.Store(true)
			}
			pending = pending[1:]
			continue
		}
		var reqs []orchestrator.Request
		var at []int // position in pending of each request
		for pi, i := range pending {
			if !units[i].none {
				reqs = append(reqs, units[i].req)
				at = append(at, pi)
			}
		}
		idx, err := sched.Next(ctx, reqs)
		if err != nil {
			if ctx.Err() != nil {
				continue // the next round skips what is left
			}
			i := pending[at[idx]]
			results[i] = r.refused(units[i], err)
			pending = slices.Delete(pending, at[idx], at[idx]+1)
			continue
		}
		pi := at[idx]
		i := pending[pi]
		pending = slices.Delete(pending, pi, pi+1)
		if r.stopped.Load() || ctx.Err() != nil { // stopped while waiting: give the reservation back
			sched.Release(units[i].req)
			results[i] = r.admit(ctx, units[i].lt, units[i].target, units[i].plat)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer sched.Release(units[i].req)
			results[i] = r.admit(ctx, units[i].lt, units[i].target, units[i].plat)
		}()
	}
	wg.Wait()
	return results
}

// refused is the result of a unit the scheduler refused (new virtual devices without capacity).
func (r *runCtx) refused(u unit, cause error) TestResult {
	code := errcode.PrerequisiteMissing
	msg := errMsg(cause)
	return TestResult{
		Path: filepath.ToSlash(u.lt.path), Name: u.lt.test.Name, SHA256: u.lt.sha, Target: u.target, Platform: u.plat,
		AppID: u.lt.test.App[u.plat], Result: InfrastructureError,
		Attempts: []Attempt{{Number: 1, Result: InfrastructureError, ErrorCode: string(code), Steps: []StepResult{
			{ID: "preflight", Op: "preflight", Status: StepFailed, ErrorCode: string(code), Message: msg},
		}}},
		ExitCode: errcode.ExitPrerequisite,
	}
}

// admit runs one test on one target unless an earlier failure stopped admission (--fail-fast).
func (r *runCtx) admit(ctx context.Context, lt loadedTest, targetName string, plat driver.Platform) TestResult {
	base := TestResult{
		Path: filepath.ToSlash(lt.path), Name: lt.test.Name, SHA256: lt.sha, Target: targetName, Platform: plat,
		AppID: lt.test.App[plat], Attempts: []Attempt{},
	}
	if r.stopped.Load() || ctx.Err() != nil {
		base.Result = Skipped
		return base
	}
	tr := r.runTest(ctx, base, lt.test)
	if r.o.FailFast && tr.Result != Passed {
		r.stopped.Store(true)
	}
	return tr
}

func (r *runCtx) runTest(ctx context.Context, tr TestResult, t *testspec.Test) TestResult {
	r.logf("run %s on %s\n", tr.Path, tr.Target)
	var final *attemptOut
	attempts := 1 + r.o.Retries
	if t.Expect != nil {
		attempts = 1 // an expected failure is never retried
	}
	for n := 1; n <= attempts; n++ {
		out := r.attempt(ctx, t, tr.Target, tr.Platform, tr.Path, n)
		tr.Attempts = append(tr.Attempts, out.Attempt)
		tr.Artifacts = append(tr.Artifacts, out.artifacts...)
		final = out
		if out.Result == Passed || out.cancelled || out.unknown {
			break
		}
		if ctx.Err() != nil {
			break
		}
	}
	if tr.Attempts[len(tr.Attempts)-1].Result == Failed && final.heal != nil && !final.cancelled {
		tr.HealState = final.heal
		tr.Repair = &RepairRef{Status: "available", StepID: final.heal.StepID}
	}
	tr.RequiredAssertionsExecuted = final.required
	tr.CleanupError = final.cleanupErr
	tr.Capabilities = final.caps
	if c := final.cloud; c != nil {
		tr.Device = &Device{Serial: c.Serial, OS: c.OSVersion, Model: c.Model, Name: c.DeviceName, Provider: c.Provider, SessionID: c.SessionID, DashboardURL: c.DashboardURL}
	} else if final.serial != "" || final.engine != "" {
		tr.Device = &Device{Serial: final.serial, Mode: final.mode, Engine: final.engine}
	}
	if final.appID != "" {
		tr.AppID = final.appID
	}
	switch {
	case tr.Attempts[0].Result == Passed:
		tr.Result = Passed
	case final.Result == Passed:
		tr.Result = Flaky
	default:
		tr.Result = final.Result
	}
	code := final.ErrorCode
	if t.Expect != nil {
		last := &tr.Attempts[len(tr.Attempts)-1]
		res, c, rec, extra := applyExpect(t.Expect, *last)
		if extra != nil {
			last.Steps = append(last.Steps, *extra)
		}
		// A cleanup failure is the infrastructure's, whatever the test expected.
		res, c = promoteCleanup(res, c, final.cleanupErr)
		last.Result, last.ErrorCode = res, c
		tr.Result, code, tr.Expectation = res, c, &rec
		if rec.Matched {
			tr.HealState, tr.Repair = nil, nil // a failure the test expected needs no repair
		}
	}
	tr.ExitCode = exitCodeOf(tr.Result, code, final.cancelled)
	return tr
}

// promoteCleanup is the rule for a failed cleanup (finally step or session close): an otherwise passing result
// becomes an infrastructure_error with DRIVER_ERROR; any other result is kept.
func promoteCleanup(res Result, code, cleanupErr string) (Result, string) {
	if cleanupErr != "" && res == Passed {
		return InfrastructureError, string(errcode.DriverError)
	}
	return res, code
}

// exitCodeOf maps a test result to its exit code (SPEC §7.3): a code of another class (input, prerequisite,
// security) wins over the result's own class.
func exitCodeOf(res Result, code string, cancelled bool) int {
	if cancelled {
		return errcode.ExitCancelled
	}
	switch res {
	case Passed, Skipped:
		return errcode.ExitOK
	}
	if res != Flaky && code != "" {
		switch x := errcode.ExitCode(errcode.Code(code)); x {
		case errcode.ExitInvalidInput, errcode.ExitPrerequisite, errcode.ExitSecurity:
			return x
		}
	}
	if res == InfrastructureError {
		return errcode.ExitInfrastructure
	}
	return errcode.ExitTestFailure
}

// attemptOut is an Attempt plus what the test result needs.
type attemptOut struct {
	Attempt
	required     int
	restoreErrs  []string // a page that a measure_response step could not bring back to full speed
	cleanupErr   string
	caps         []string
	appID        string
	serial       string
	mode, engine string
	cloud        *target.CloudInfo
	unknown      bool // a mutation had an uncertain outcome: never retry
	cancelled    bool
	artifacts    []Artifact
	heal         *healer.State // failure state of a locator failure (Healing != off)
}

// stepFail describes the first failing step of an attempt.
type stepFail struct {
	code    string
	outcome string
	msg     string
	id      string    // result id of the failing step; inside blocks, the innermost one
	leaf    *stepFail // a block's failure: the deepest failing step below it (nil = this one)
}

// leafOf is the deepest failing step: where the evidence (failure screenshot) belongs.
func (f *stepFail) leafOf() *stepFail {
	if f.leaf != nil {
		return f.leaf
	}
	return f
}

// failedCodes are the codes of a step that did not pass because of the test or its app, not the infrastructure.
var failedCodes = map[errcode.Code]bool{
	errcode.StaleReference:               true,
	errcode.ElementNotFound:              true,
	errcode.AmbiguousSelector:            true,
	errcode.InputVerificationUnavailable: true,
	errcode.PolicyDenied:                 true,
	errcode.InvalidInput:                 true,
	errcode.UnsupportedCapability:        true,
	errcode.UnavailableFeature:           true,
	errcode.PreconditionFailed:           true,
	errcode.BaselineNotFound:             true,
	errcode.AssertionFailed:              true,
	errcode.WaitTimeout:                  true,
	errcode.ActionTimeout:                true, // only before dispatch: after it the outcome is unknown
}

func classify(code string, outcome string) Result {
	if outcome == string(errcode.Unknown) {
		return InfrastructureError
	}
	if failedCodes[errcode.Code(code)] {
		return Failed
	}
	return InfrastructureError
}

// crashedInSetup reports whether a setup error says the app under test crashed: a failure of the app (exit code 1), not
// of the infrastructure, with foregroundGuardMs: 0 too (the app the test needs is not there either way).
func crashedInSetup(err error) bool {
	return errors.Is(err, driver.ErrAppCrashed) && errcode.CodeOf(err) == errcode.PreconditionFailed
}

func (r *runCtx) attempt(parent context.Context, t *testspec.Test, targetName string, plat driver.Platform, path string, n int) *attemptOut {
	attemptStart := time.Now()
	started := r.o.Now().UTC()
	out := &attemptOut{Attempt: Attempt{Number: n, Started: started, Steps: []StepResult{}}}
	finish := func(res Result, code string) *attemptOut {
		out.Result, out.ErrorCode = res, code
		out.DurationMs = r.o.Now().Sub(started).Milliseconds()
		if out.cancelled {
			out.Evidence = nil // cancelled after the failure, for example during its screenshot
		}
		return out
	}
	failWith := func(f stepFail) *attemptOut {
		if parent.Err() != nil {
			out.cancelled = true
			return finish(InfrastructureError, codeCancelled)
		}
		if f.outcome == string(errcode.Unknown) {
			out.unknown = true
		}
		return finish(classify(f.code, f.outcome), f.code)
	}
	infra := func(code string) *attemptOut {
		if parent.Err() != nil {
			out.cancelled = true
			return finish(InfrastructureError, codeCancelled)
		}
		return finish(InfrastructureError, code)
	}
	pre := func(code errcode.Code, msg string) *attemptOut {
		out.Steps = append(out.Steps, StepResult{ID: "preflight", Op: "preflight", Status: StepFailed, ErrorCode: string(code), Message: msg})
		return finish(Failed, string(code))
	}

	steps, finally, err := t.Expand(plat)
	if err != nil {
		return pre(errcode.CodeOf(err), errMsg(err))
	}
	var missingEnv *stepRef
	var missingName string
	walkSteps(steps, "", func(ref stepRef) bool {
		s := ref.step
		// A worker target resolves the value in the worker's environment (P4-6): the controller need not hold it.
		if r.o.Config.Targets[targetName].Worker != "" {
			return true
		}
		for _, env := range s.Action.SecretEnvs() {
			if os.Getenv(env) == "" {
				missingEnv, missingName = &ref, env
				return false
			}
		}
		return true
	})
	if missingEnv != nil {
		return pre(errcode.InvalidInput, fmt.Sprintf("step %s: environment variable %s is not set", missingEnv.id, missingName))
	}

	ctx, cancel := context.WithTimeout(parent, r.o.Timeout)
	defer cancel()

	n64 := r.n.Add(1)
	opts := target.Options{
		Config: r.o.Config, TargetName: targetName,
		SessionID: fmt.Sprintf("sess_%s_%d", strings.TrimPrefix(r.runID, "run_"), n64),
		Launch:    t.Setup.Launch && t.Setup.Reset != testspec.ResetClearData && t.Setup.Locale == "",
		Home:      r.o.Home, SDKRoot: r.o.SDKRoot, Lock: r.o.Lock,
		TestName: path,
	}
	op, err := r.o.Opener.Open(ctx, opts)
	if err != nil {
		out.Steps = append(out.Steps, StepResult{ID: "setup", Op: "open", Status: StepFailed, ErrorCode: string(errcode.CodeOf(err)), Message: errMsg(err)})
		if crashedInSetup(err) {
			return failWith(stepFail{code: string(errcode.CodeOf(err)), id: "setup"})
		}
		return infra(string(errcode.CodeOf(err)))
	}
	out.caps = capabilityNames(op.Capabilities)
	out.appID = string(op.AppID)
	out.serial = op.Serial
	out.mode, out.engine = op.TargetMode, op.Engine
	out.cloud = op.Cloud
	out.Warnings = append([]string(nil), op.Warnings...)

	stepper := op.Stepper
	if stepper == nil && op.Session != nil {
		stepper = op.Session
	}
	e := &executor{r: r, sess: stepper, caps: op.Capabilities, t: t, attempt: int(n64), appID: string(op.AppID), platform: op.Platform, engine: op.Engine, cloud: op.Cloud != nil}
	if r.o.Config.Privacy.FailureScreenshots == "masked" && op.Session != nil {
		launched := ""
		if opts.Launch { // else the app is launched later, after its data or its language is set
			launched = string(op.AppID)
		}
		op.Session.KeepTyped(&r.typed, typedDevice(op, targetName), launched)
	}
	keysOn := r.o.Config.Privacy.FailureKeys == "on"
	consoleOn := r.o.Config.Privacy.FailureConsole == "errors" || r.o.Config.Privacy.FailureConsole == "all"
	if keysOn || consoleOn {
		e.tl = &timeline{keys: "off", attemptStart: attemptStart}
		if keysOn {
			e.tl.keys = "on"
			if op.Session == nil {
				e.tl.keys = "unavailable"
			} else {
				op.Session.OnSent(e.tl.sent)
			}
		}
		if consoleOn && canReadConsole(op) {
			op.Session.KeepSeen(&e.r.seen)
		}
	}
	if canMeasure(op) {
		e.measure = op.Session
	}
	if canMeasureLayers(op) {
		e.layers = op.Session
	}
	var rec driver.VideoRecording
	if r.o.Config.Privacy.Video {
		// Video never fails a test: a recorder that is missing or does not start is a skipped "video" step.
		if op.Video == nil {
			out.Steps = append(out.Steps, StepResult{ID: "video", Op: "video", Status: StepSkipped,
				ErrorCode: string(errcode.UnsupportedCapability), Message: "video is unsupported on this target; the attempt was not recorded"})
		} else if rec, err = op.Video.Start(ctx, fmt.Sprintf("%s-%d-%d", strings.TrimPrefix(r.runID, "run_"), int(n64), n)); err != nil {
			rec = nil
			out.Steps = append(out.Steps, StepResult{ID: "video", Op: "video", Status: StepSkipped,
				ErrorCode: string(errcode.CodeOf(err)), Message: "video not recorded: " + errMsg(err)})
		}
	}
	res := r.execute(ctx, parent, e, op, t, steps, out, failWith, finish, infra)
	out.artifacts = e.artifacts
	out.heal = e.heal

	// Cleanup runs whatever happened, on its own budget (the per-test deadline may be gone), and never replaces
	// an earlier failure.
	cctx, ccancel := context.WithTimeout(context.Background(), cleanupBudget)
	defer ccancel()
	cleanupErrs := slices.Clone(out.restoreErrs)
	for _, s := range finally {
		sr, _ := e.runStep(cctx, parent, s, true)
		out.Steps = append(out.Steps, sr)
		if sr.Status == StepFailed {
			cleanupErrs = append(cleanupErrs, fmt.Sprintf("%s: %s %s", sr.ID, sr.ErrorCode, sr.Message))
		}
	}
	if rec != nil {
		if a, err := r.stopVideo(cctx, rec, int(n64)); err != nil {
			out.Steps = append(out.Steps, StepResult{ID: "video", Op: "video", Status: StepSkipped,
				ErrorCode: string(errcode.CodeOf(err)), Message: "video not saved: " + errMsg(err)})
		} else {
			out.artifacts = append(out.artifacts, a)
		}
	}
	if op.Report != nil {
		// The cloud verdict follows the test's own result: a failure the test expects (`expect`) and got is a pass,
		// and an expected failure that did not happen is a failure (the same mapping as the run's result).
		passed, msg := res.Result == Passed, res.ErrorCode
		if t.Expect != nil {
			xr, xc, _, _ := applyExpect(t.Expect, res)
			passed, msg = xr == Passed, xc
		}
		// A failed finally step makes a passing test an infrastructure error (promoteCleanup); the cloud verdict follows.
		if passed && len(cleanupErrs) > 0 {
			passed, msg = false, string(errcode.DriverError)
		}
		op.Report(cctx, target.CloudOutcome{TestName: path, Passed: passed, Message: msg})
	}
	// Teardown restores the device (IME, UIA2) even when the finally steps used up the cleanup budget.
	closeCtx := cctx
	if cctx.Err() != nil {
		var closeCancel context.CancelFunc
		closeCtx, closeCancel = context.WithTimeout(context.Background(), closeBudget)
		defer closeCancel()
	}
	if err := stepper.Close(closeCtx); err != nil {
		cleanupErrs = append(cleanupErrs, "close session: "+errMsg(err))
	}
	if len(cleanupErrs) > 0 {
		out.cleanupErr = strings.Join(cleanupErrs, "; ")
		if r, c := promoteCleanup(res.Result, res.ErrorCode, out.cleanupErr); r != res.Result {
			return finish(r, c)
		}
	}
	return finish(res.Result, res.ErrorCode)
}

// stopVideo stops one attempt's recording and stores it in the run directory, described as an artifact. The
// recorder writes into a private scratch directory; the bytes are then copied in through a handle on the runs
// directory, so a symlinked or swapped <runId> or videos directory cannot redirect the file (security finding 4).
func (r *runCtx) stopVideo(ctx context.Context, rec driver.VideoRecording, attemptID int) (Artifact, error) {
	rel := fmt.Sprintf("videos/video-%d.mp4", attemptID)
	tmp, err := os.MkdirTemp("", "fahis-video-")
	if err != nil {
		// The recording must still be stopped (and the device copy removed): fall back to a private scratch
		// directory in the runs directory; the bytes are still published through the handle below.
		if merr := os.MkdirAll(r.o.RunsDir, 0o700); merr == nil {
			tmp, err = os.MkdirTemp(r.o.RunsDir, ".video-")
		}
		if err != nil {
			return Artifact{}, errcode.Wrap(errcode.DriverError, "video directory could not be created", err)
		}
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, "v.mp4")
	if err := rec.Stop(ctx, src); err != nil {
		return Artifact{}, err
	}
	root, err := safefs.Open(r.o.RunsDir)
	if err != nil {
		return Artifact{}, errcode.Wrap(errcode.DriverError, "video directory could not be created", err)
	}
	defer root.Close()
	if err := root.MkdirAll(path.Join(r.runID, "videos"), 0o700); err != nil {
		return Artifact{}, errcode.Wrap(errcode.DriverError, "video directory could not be created", err)
	}
	in, err := os.Open(src)
	if err != nil {
		return Artifact{}, errcode.Wrap(errcode.DriverError, "video file could not be read", err)
	}
	defer in.Close()
	dstRel := path.Join(r.runID, rel)
	out, err := root.CreateExcl(dstRel, 0o600)
	if err != nil {
		return Artifact{}, errcode.Wrap(errcode.DriverError, "video file could not be stored", err)
	}
	h := sha256.New()
	size, cerr := io.Copy(io.MultiWriter(out, h), in)
	if err := out.Close(); cerr == nil {
		cerr = err
	}
	if cerr != nil {
		_ = root.Remove(dstRel)
		return Artifact{}, errcode.Wrap(errcode.DriverError, "video file could not be stored", cerr)
	}
	id, err := artifact.NewID()
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{ArtifactID: id, MimeType: "video/mp4", SHA256: hex.EncodeToString(h.Sum(nil)), Size: size, Kind: "video", Path: rel}, nil
}

// execute runs requires, preflight, setup and the steps; it returns the attempt's provisional result.
func (r *runCtx) execute(ctx, parent context.Context, e *executor, op *target.Opened, t *testspec.Test, steps []testspec.Step,
	out *attemptOut, failWith func(stepFail) *attemptOut, finish func(Result, string) *attemptOut, infra func(string) *attemptOut) Attempt {
	fail := func(sr StepResult, f stepFail) Attempt {
		out.Steps = append(out.Steps, sr)
		return failWith(f).Attempt
	}
	for _, name := range t.Requires {
		if op.Capabilities.Get(name).Status == driver.StatusUnsupported {
			msg := fmt.Sprintf("required capability %s is unsupported: %s", name, op.Capabilities.Get(name).Reason)
			return fail(StepResult{ID: "requires", Op: "requires", Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability), Message: msg},
				stepFail{code: string(errcode.UnsupportedCapability), outcome: string(errcode.NotStarted)})
		}
	}
	// Preflight: a step whose capability is unsupported fails the test, unless it is optional and --allow-optional
	// lets it skip. Blocks are walked recursively; a block's while predicate counts like an assert's.
	var unsupported *StepResult
	walkSteps(steps, "", func(ref stepRef) bool {
		s := ref.step
		if op.Session == nil && usesDigits(s) {
			unsupported = &StepResult{ID: ref.id, Op: opOf(s), Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability),
				Message: "step " + ref.id + ": digits needs a local session: worker observations do not carry element parents, packages or scroll-indicator marks"}
			return false
		}
		if s.Response != nil && !canMeasure(op) {
			if s.Optional && r.o.AllowOptional {
				return true
			}
			unsupported = &StepResult{ID: ref.id, Op: opOf(s), Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability),
				Message: "step " + ref.id + ": measure_response works only on a tizen target with devtools (a browser)"}
			return false
		}
		if s.Layers != nil && !canMeasureLayers(op) {
			if s.Optional && r.o.AllowOptional {
				return true
			}
			unsupported = &StepResult{ID: ref.id, Op: opOf(s), Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability),
				Message: "step " + ref.id + ": measure_layers works only on a tizen target with devtools (a browser)"}
			return false
		}
		if s.Action.Op == action.OpPressDPad && !(s.Optional && r.o.AllowOptional) {
			if err := driver.CheckKeyPlatform(s.Action.Key, op.Platform); err != nil {
				unsupported = &StepResult{ID: ref.id, Op: opOf(s), Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability),
					Message: "step " + ref.id + ": " + errMsg(err)}
				return false
			}
		}
		for _, c := range preflightCaps(s) {
			cp := op.Capabilities.Get(c)
			if cp.Status != driver.StatusUnsupported || (s.Optional && r.o.AllowOptional) {
				continue
			}
			msg := fmt.Sprintf("step %s needs capability %s: %s", ref.id, c, cp.Reason)
			unsupported = &StepResult{ID: ref.id, Op: opOf(s), Status: StepFailed, ErrorCode: string(errcode.UnsupportedCapability), Message: msg}
			return false
		}
		return true
	})
	if unsupported != nil {
		return fail(*unsupported, stepFail{code: string(errcode.UnsupportedCapability), outcome: string(errcode.NotStarted)})
	}
	// Setup, before every attempt.
	setupFail := func(err error) Attempt {
		code := string(errcode.CodeOf(err))
		out.Steps = append(out.Steps, StepResult{ID: "setup", Op: "setup", Status: StepFailed, ErrorCode: code, Message: errMsg(err)})
		if crashedInSetup(err) {
			return failWith(stepFail{code: code, id: "setup"}).Attempt
		}
		return infra(code).Attempt
	}
	if t.Setup.Reset == testspec.ResetClearData || t.Setup.Locale != "" {
		if t.Setup.Reset == testspec.ResetClearData {
			if op.ClearData == nil {
				return setupFail(errcode.New(errcode.UnsupportedCapability, "setup.reset clear_data is not supported on this target"))
			}
			if err := op.ClearData(ctx); err != nil {
				return setupFail(err)
			}
			if op.Session != nil {
				op.Session.AppCleared(string(op.AppID))
			}
		}
		if t.Setup.Locale != "" {
			if op.SetLocale == nil {
				return setupFail(errcode.New(errcode.UnsupportedCapability, "setup.locale is not supported on this target"))
			}
			if err := op.SetLocale(ctx, t.Setup.Locale); err != nil {
				return setupFail(err)
			}
		}
		if t.Setup.Launch {
			if op.Launch == nil {
				return setupFail(errcode.New(errcode.UnsupportedCapability, "this target cannot launch the app"))
			}
			if err := op.Launch(ctx); err != nil {
				return setupFail(err)
			}
			if op.Session != nil {
				op.Session.AppLaunched(string(op.AppID))
			}
		}
	}

	if t.Setup.Launch {
		e.actedAt = time.Now()
	}
	first := e.runList(ctx, parent, steps, "", out)
	if first != nil {
		if parent.Err() == nil {
			e.takeEvidence(parent, op, out, first.leafOf().id)
			if art, skip := e.failureShot(first.leafOf().id); skip != nil {
				insertAfterStep(out, first.leafOf().id, *skip)
			} else if art.ArtifactID != "" {
				e.artifacts = append(e.artifacts, art)
			}
		}
		return failWith(*first).Attempt
	}
	if out.required < 1 {
		out.Steps = append(out.Steps, StepResult{ID: "pass-rule", Op: "pass_rule", Status: StepFailed,
			ErrorCode: string(errcode.AssertionFailed), Message: "no required assertion executed"})
		if parent.Err() == nil {
			e.takeEvidence(parent, op, out, "pass-rule")
		}
		return finish(Failed, string(errcode.AssertionFailed)).Attempt
	}
	sr, warn := e.endCheck(ctx)
	if warn != "" {
		out.Warnings = append(out.Warnings, warn)
	}
	if sr != nil {
		f := stepFail{code: sr.ErrorCode, msg: sr.Message, id: sr.ID}
		if sr.ErrorCode == string(errcode.ActionTimeout) {
			// The app was not checked: an unknown verdict (infrastructure error, never retried, never matched by expect).
			sr.Outcome, f.outcome = string(errcode.Unknown), string(errcode.Unknown)
		}
		out.Steps = append(out.Steps, *sr)
		if parent.Err() == nil {
			e.takeEvidence(parent, op, out, sr.ID)
		}
		return failWith(f).Attempt
	}
	return finish(Passed, "").Attempt
}

func capabilityNames(c driver.Capabilities) []string {
	var out []string
	for _, n := range driver.AllCapabilities() {
		if c.Get(n).Status != driver.StatusUnsupported {
			out = append(out, string(n))
		}
	}
	slices.Sort(out)
	return out
}

// canMeasure reports whether a measure_response step can run on the opened target: a browser reached by DevTools,
// driven in this process.
func canMeasure(op *target.Opened) bool {
	return op.TargetMode == target.TizenModeDevTools && op.Session != nil && op.Session.CanMeasureResponse()
}

// canMeasureLayers is canMeasure for a measure_layers step.
func canMeasureLayers(op *target.Opened) bool {
	return op.TargetMode == target.TizenModeDevTools && op.Session != nil && op.Session.CanMeasureLayers()
}

// canReadConsole reports whether the opened target is a browser whose page console can be read.
func canReadConsole(op *target.Opened) bool {
	return op.TargetMode == target.TizenModeDevTools && op.Session != nil && op.Session.CanReadConsole()
}

// executor runs steps on one session.
type executor struct {
	r    *runCtx
	sess target.Stepper
	caps driver.Capabilities
	t    *testspec.Test

	cloud     bool // the device is a cloud provider's (target.Opened.Cloud)
	attempt   int  // run-wide attempt sequence (r.n after this attempt's Add)
	artifacts []Artifact
	// lastSnap is the last snapshot a successful Observe in actionable returned; heal is the failure state of the
	// first locator failure of the attempt (never set in cleanup, never when healing is off).
	lastSnap  *snapshot.Snapshot
	heal      *healer.State
	settledID string // SnapshotID of the last capture settle proved still (two equal consecutive digests); "" when none

	appID    string          // the attempt's app (Opened.AppID)
	platform driver.Platform // Opened.Platform
	engine   string          // Opened.Engine, the web engine driven
	measure  measurer        // set only where measure_response works (canMeasure)
	layers   layerReader     // set only where measure_layers works (canMeasureLayers)
	tl       *timeline       // evidence timeline when privacy.failureKeys is on; nil otherwise
	actedAt  time.Time       // when the last action (or the setup's launch) ended; zero before the first
	guard    *fgGuard        // foreground guard of the step being run
	// lastTerminate: the last dispatched action was a terminate of the app under test.
	lastTerminate bool

	captures map[string]string // copy_text values by capture name
	executed int               // steps started in this attempt (all lists, blocks included)
	depth    int               // block nesting of the step being run; 0 = top level

	// keyboardLeft is set when a hide_keyboard step passed with driver.WarnKeyboardStillShown and no later
	// hide_keyboard, launch or terminate has passed: a target not found may be under that keyboard (KeyboardHint).
	keyboardLeft bool
}

// newGuard makes the foreground guard of one step: defaults.foregroundGuardMs (nil = 3000, 0 = off).
func (e *executor) newGuard() *fgGuard {
	ms := testspec.DefaultForegroundGuardMs
	if e.t.Defaults.ForegroundGuardMs != nil {
		ms = *e.t.Defaults.ForegroundGuardMs
	}
	allowed := map[string]bool{}
	if e.appID != "" {
		allowed[e.appID] = true
	}
	for _, a := range e.r.o.Config.AllowedApps {
		allowed[a] = true
	}
	return &fgGuard{allowed: allowed, grace: time.Duration(ms) * time.Millisecond}
}

// observeGuarded observes and feeds the guard; a foreign app in front ends the step unless sel resolves in the
// snapshot anyway.
func (e *executor) observeGuarded(ctx context.Context, sel selector.Selector) (*snapshot.Snapshot, error) {
	snap, err := e.sess.Observe(ctx)
	return e.guardCheck(sel, snap, err)
}

// guardCheck feeds one observation's result to the guard (observeGuarded's rule).
func (e *executor) guardCheck(sel selector.Selector, snap *snapshot.Snapshot, err error) (*snapshot.Snapshot, error) {
	if err != nil {
		return nil, err
	}
	if gerr := e.guard.see(snap); gerr != nil {
		if isCrash(gerr) {
			return nil, gerr
		}
		if _, rerr := selector.Resolve(sel, snap.Elements); rerr != nil {
			return nil, gerr
		}
	}
	return snap, nil
}

func (e *executor) policy() action.Policy {
	return action.Policy{AllowedApps: e.r.o.Config.AllowedApps, AllowedSecretEnv: e.r.o.Config.AllowedSecretEnv}
}

func (e *executor) pollInterval() time.Duration {
	if ms := e.t.Defaults.PollMs; ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return assertion.DefaultPoll
}

// runStep runs one step. counted reports an executed required assertion (never for cleanup or optional steps).
func (e *executor) runStep(ctx, parent context.Context, s testspec.Step, cleanup bool) (sr StepResult, counted bool) {
	start := time.Now()
	sr = StepResult{ID: s.ID, Op: s.Action.Op, Cleanup: cleanup}
	e.guard = e.newGuard()
	defer func() {
		sr.DurationMs = time.Since(start).Milliseconds()
		describeFailure(s, &sr)
	}()

	// dispatchTimeout is set when a driver call outlived its own bound (actionTimeoutMs + 5 s) while the attempt
	// was still alive.
	var dispatchTimeout time.Duration
	failStep := func(err error, outcome string) {
		sr.Status, sr.Outcome = StepFailed, outcome
		sr.Message = errMsg(err)
		switch {
		case parent.Err() != nil:
			sr.ErrorCode = codeCancelled
		case dispatchTimeout > 0 && ctx.Err() == nil:
			sr.ErrorCode, sr.Outcome = string(errcode.ActionTimeout), string(errcode.Unknown)
			budget := "actionTimeoutMs + 5 s"
			if needsAppReset(s) {
				budget = fmt.Sprintf("actionTimeoutMs + 5 s + %.0f s for the app reset", appResetBudget.Seconds())
			} else if e.cloudAction(s) {
				budget = fmt.Sprintf("actionTimeoutMs + 5 s + %.0f s for a cloud device", cloudActionBudget.Seconds())
			}
			sr.Message = fmt.Sprintf("the driver did not answer within %.0f s (%s); the action may or may not have happened",
				dispatchTimeout.Seconds(), budget)
		case ctx.Err() != nil:
			sr.ErrorCode, sr.Message = string(errcode.ActionTimeout), "deadline exceeded"
		default:
			sr.ErrorCode = string(errcode.CodeOf(err))
		}
	}
	skipUnsupported := func(err error) bool {
		if s.Optional && e.r.o.AllowOptional && errcode.CodeOf(err) == errcode.UnsupportedCapability {
			sr.Status, sr.Message = StepSkipped, errMsg(err)
			return true
		}
		return false
	}
	// Optional steps whose capability the session reports unsupported are skipped (preflight already refused the
	// run without --allow-optional).
	if s.Optional && e.r.o.AllowOptional {
		for _, c := range capabilitiesOf(s) {
			if e.caps.Get(c).Status == driver.StatusUnsupported {
				sr.Status, sr.Message = StepSkipped, fmt.Sprintf("capability %s is unsupported: %s", c, e.caps.Get(c).Reason)
				return sr, false
			}
		}
	}

	switch s.Action.Op {
	case action.OpWait:
		wo := assertion.WaitOptions{}
		if s.Action.TimeoutMs != nil {
			wo.Timeout = time.Duration(*s.Action.TimeoutMs) * time.Millisecond
		}
		if s.Action.PollMs != nil {
			wo.Poll = time.Duration(*s.Action.PollMs) * time.Millisecond
		}
		if s.Action.StableForMs != nil {
			wo.StableFor = time.Duration(*s.Action.StableForMs) * time.Millisecond
		}
		clock := &assertion.PausableClock{}
		var began time.Time // the last observation's start
		absence := isAbsence(*s.Action.Predicate)
		lastForeign := "" // the app in front at the last observation when it is another app (a skipIfAbsent wait)
		observe := func(ctx context.Context) (*snapshot.Snapshot, error) {
			began = time.Now()
			snap, err := e.observeFor(ctx, *s.Action.Predicate, clock)
			if err != nil {
				return snap, err
			}
			lastForeign = e.guard.foreign(snap)
			gerr := e.guard.see(snap)
			if gerr != nil && isCrash(gerr) {
				return nil, gerr
			}
			if other := e.guard.foreign(snap); absence && other != "" {
				// ASR-02: another app's screen never satisfies an absence. Until the guard's grace ends it is one
				// unsatisfied poll (Wait polls on and restarts a stableFor window); at the wait's timeout it is the
				// step's error (foreignFrame, below).
				if gerr != nil {
					return nil, gerr
				}
				return nil, foreignFrame{errcode.New(errcode.DriverError, "another app is in front: "+other), notInFront(absenceWhat, other)}
			}
			if gerr != nil {
				// A satisfied (presence) predicate wins over the guard.
				if c, cerr := assertion.Evaluate(*s.Action.Predicate, snap, assertion.Options{AllowsApp: e.policy().AllowsApp, Overflow: session.OverflowOf(e.sess)}); cerr != nil || !c.Satisfied {
					return nil, gerr
				}
			}
			return snap, nil
		}
		opts := assertion.Options{AllowsApp: e.policy().AllowsApp, Overflow: session.OverflowOf(e.sess)}
		check, wsnap, err := assertion.Wait(ctx, observe, *s.Action.Predicate, wo, opts, clock)
		if end := e.leaveEnd(); s.SkipIfAbsent && !absence && lastForeign == "" && began.Before(end) &&
			errcode.CodeOf(err) == errcode.WaitTimeout && check.Reason == "not_found" && ctx.Err() == nil {
			// The step would be skipped on a screen the app may be leaving: one sample at leaveEnd decides instead.
			if err = clock.Pause(ctx, end); err == nil {
				check, wsnap, err = assertion.Wait(ctx, observe, *s.Action.Predicate, assertion.WaitOptions{}, opts, clock)
			}
			switch {
			case err == nil && wo.StableFor > 0: // the element is there now: it still has to stay for stableForMs
				check, wsnap, err = assertion.Wait(ctx, observe, *s.Action.Predicate, wo, opts, clock)
			case errcode.CodeOf(err) == errcode.WaitTimeout:
				err = errcode.New(errcode.WaitTimeout, fmt.Sprintf("%s not satisfied within %s; last: %s", check.Kind, wo.Timeout, check.Reason))
			}
		}
		var ff foreignFrame
		if errors.As(err, &ff) && ctx.Err() == nil {
			err, check = ff.step, assertion.Check{} // ended on another app's screen: never DRIVER_ERROR, nor an older frame's check
		}
		if s.SkipIfAbsent && lastForeign != "" && errcode.CodeOf(err) == errcode.WaitTimeout && check.Reason == "not_found" && ctx.Err() == nil {
			// ASR-02: a wait that timed out on another app's screen did not see its target absent; it is not skipped
			// (runOne skips exactly this case). Any other timeout keeps its WAIT_TIMEOUT and check.
			err, check = notInFront(skipWhat, lastForeign), assertion.Check{}
		}
		if check.Kind != "" {
			c := check
			sr.Check = &c
		}
		if err != nil {
			if skipUnsupported(err) {
				return sr, false
			}
			failStep(err, "")
			if sr.ErrorCode == string(errcode.WaitTimeout) {
				sr.Message += assertion.HintFor(check, wsnap)
				if check.Detail != "" {
					sr.Message += "\n" + check.Detail
				}
			}
			return sr, false
		}
		sr.Status = StepPassed
		return sr, false

	case action.OpAssert:
		if s.Action.Predicate.Kind == assertion.KindVisualMatch {
			return e.visualAssert(ctx, parent, s, cleanup)
		}
		snap, err := e.observeFor(ctx, *s.Action.Predicate, nil)
		var check assertion.Check
		if err == nil {
			err = e.guard.crashed(snap)
		}
		if other := e.guard.foreign(snap); err == nil && other != "" && isAbsence(*s.Action.Predicate) {
			err = notInFront(absenceWhat, other) // ASR-02
		}
		if err == nil {
			check, err = assertion.Evaluate(*s.Action.Predicate, snap, assertion.Options{AllowsApp: e.policy().AllowsApp, Overflow: session.OverflowOf(e.sess)})
		}
		if err != nil {
			if skipUnsupported(err) {
				return sr, false
			}
			failStep(err, "")
			return sr, false
		}
		sr.Check = &check
		// Evaluated: counts as executed whether or not it was satisfied (a failure is reported separately).
		counted = !s.Optional && !cleanup
		if !check.Satisfied {
			sr.Status, sr.ErrorCode = StepFailed, string(errcode.AssertionFailed)
			sr.Message = "assertion not satisfied: " + check.Reason + assertion.HintFor(check, snap)
			if check.Detail != "" {
				sr.Message += "\n" + check.Detail
			}
			return sr, counted
		}
		sr.Status = StepPassed
		return sr, counted
	}

	if s.Action.Op == action.OpSwipe && s.Action.Until != nil {
		r, err := e.swipeUntil(ctx, s)
		sr.Iterations, sr.Outcome, sr.Message = r.Iterations, r.Outcome, r.Message
		if err != nil {
			if skipUnsupported(err) {
				return sr, false
			}
			outcome := r.Outcome
			failStep(err, outcome)
			return sr, false
		}
		sr.Status = StepPassed
		return sr, false
	}

	// Mutating actions: wait until the target is one stable element, then dispatch exactly once.
	var awaited *snapshot.Snapshot
	if s.Action.Target != nil && s.Action.Target.Selector != nil {
		coverOp := ""
		switch s.Action.Op {
		case action.OpTap:
			coverOp = "tap"
		case action.OpLongPress:
			coverOp = "long-press"
		}
		if err := e.awaitActionable(ctx, *s.Action.Target.Selector, coverOp); err != nil {
			if skipUnsupported(err) {
				return sr, false
			}
			failStep(err, string(errcode.NotStarted))
			if sr.ErrorCode == string(errcode.ElementNotFound) && e.keyboardLeft {
				sr.Message += "; " + KeyboardHint
			}
			if sr.ErrorCode == string(errcode.ElementNotFound) && e.lastSnap != nil {
				sr.Detail = nearestDetail(*s.Action.Target.Selector, e.lastSnap.Elements)
			}
			if (sr.ErrorCode == string(errcode.ElementNotFound) || sr.ErrorCode == string(errcode.AmbiguousSelector)) &&
				!cleanup && e.depth == 0 && e.r.o.Healing != "off" && e.lastSnap != nil && e.heal == nil {
				e.heal = healer.StateFrom(e.lastSnap, s.ID, sr.ErrorCode)
			}
			return sr, false
		}
		awaited = e.lastSnap
	}
	actionTimeout := time.Duration(e.t.Defaults.ActionTimeoutMs) * time.Millisecond
	if actionTimeout <= 0 {
		actionTimeout = time.Duration(testspec.DefaultActionTimeoutMs) * time.Millisecond
	}
	bound := actionTimeout + 5*time.Second
	if needsAppReset(s) {
		bound += appResetBudget
	} else if e.cloudAction(s) {
		bound += cloudActionBudget
	}
	// A launch of the app under test is confirmed after dispatch against the app that was in front before it
	// (confirmLaunched); a valid capture is reused, otherwise one is taken here and the launch resolves against it.
	// A session that cannot reuse it (a worker's) is not read twice: its pre-launch app stays unknown.
	// The read before the launch runs under the action call's bound, as the read inside Session.Do does: a read that
	// hangs ends the step at the bound, with the launch not sent.
	dctx, dcancel := context.WithTimeout(ctx, bound)
	confirmLaunch := s.Action.Op == action.OpLaunch && s.Action.AppID == e.appID && e.guard.on()
	var preLaunch *snapshot.Snapshot
	if _, reusable := e.sess.(target.OptionDoer); confirmLaunch && reusable {
		if lo, ok := e.sess.(target.LatestObserver); ok {
			if snap, valid := lo.Latest(); valid {
				preLaunch = snap
			}
		}
		if preLaunch == nil {
			preLaunch, _ = e.sess.Observe(dctx) // an error leaves the front app unknown; the launch is not refused for it
			if dctx.Err() != nil {
				dcancel()
				if ctx.Err() != nil {
					failStep(ctx.Err(), string(errcode.NotStarted))
				} else {
					failStep(errcode.New(errcode.ActionTimeout, fmt.Sprintf("the screen before the launch was not read within %.1f s; the launch was not sent", bound.Seconds())), string(errcode.NotStarted))
				}
				return sr, false
			}
		}
	}
	var res driver.ActionResult
	var err error
	var after *snapshot.Snapshot
	od, isOD := e.sess.(target.OptionDoer)
	swipeSettles := s.Action.Op == action.OpSwipe && isOD
	terminates := s.Action.Op == action.OpTerminate && isOD
	if confirmLaunch {
		// What the driver remembers of earlier launches is no evidence about this one: a launch that never reaches it
		// (the read before it uses up the bound) must not be judged by them.
		if p := e.runProber(); p != nil {
			p.ForgetLaunch()
		}
	}
	if isOD && (awaited != nil || swipeSettles || terminates || preLaunch != nil) {
		o := session.DoOptions{Fresh: awaited}
		if preLaunch != nil {
			o.Fresh = preLaunch
		}
		if swipeSettles {
			o.After = driver.ObserveOptions{NoIdleWait: true}
		}
		if terminates {
			// The app under test leaves: nothing reads the screen it leaves behind, and terminate resolves only its own
			// appId. On a slow cloud iPhone each tree read takes seconds, and two of them overran the cleanup budget (T23).
			o.SkipAfter = true
			if lo, ok := e.sess.(target.LatestObserver); ok {
				if snap, valid := lo.Latest(); valid && snap != nil {
					o.Fresh = snap
				}
			}
		}
		res, after, err = od.DoWith(dctx, s.Action, e.policy(), o)
	} else {
		res, after, err = e.sess.Do(dctx, s.Action, e.policy())
	}
	done := dispatchEnded(res)
	e.actedAt = done
	e.lastTerminate = s.Action.Op == action.OpTerminate && (s.Action.AppID == "" || s.Action.AppID == e.appID)
	if err != nil && dctx.Err() != nil && ctx.Err() == nil {
		dispatchTimeout = bound
	}
	dcancel()
	if err != nil && dispatchTimeout > 0 && confirmLaunch {
		if cerr := e.startCrash(ctx, bound); cerr != nil {
			// The launch was sent and the app is known not to run: a known failure of the app, not an unknown outcome.
			dispatchTimeout = 0
			sr.Warnings = res.Warnings
			failStep(cerr, string(errcode.Failed))
			return sr, false
		}
	}
	sr.Outcome = res.Outcome
	sr.Warnings = res.Warnings
	if err == nil {
		e.noteKeyboard(s.Action.Op, res.Warnings)
	}
	if err != nil {
		if skipUnsupported(err) {
			return sr, false
		}
		// The action may have been dispatched: its outcome is unknown (never retried) unless the error and the
		// driver's result agree it did not start (no result) or failed knownly (a failed result or none), as a
		// fill read-back mismatch does; those keep normal failure and retry handling (SPEC §10.4, §12.3).
		outcome := string(errcode.Unknown)
		if ee, ok := errcode.As(err); ok {
			switch {
			case ee.Code == errcode.UncertainOutcome || ee.Code == errcode.ActionTimeout:
			case ee.Outcome == errcode.NotStarted && (res.Outcome == "" || res.Outcome == string(errcode.NotStarted)):
				outcome = string(errcode.NotStarted)
			case ee.Outcome == errcode.Failed && (res.Outcome == "" || res.Outcome == driver.OutcomeFailed):
				outcome = string(errcode.Failed)
			}
		}
		if ctx.Err() != nil || dispatchTimeout > 0 {
			// The context ended while the action may have been in flight: never assume it did not happen.
			outcome = string(errcode.Unknown)
		}
		failStep(err, outcome)
		return sr, false
	}
	switch res.Outcome {
	case driver.OutcomeUnknown:
		sr.Status, sr.ErrorCode, sr.Message = StepFailed, string(errcode.UncertainOutcome), "the action's outcome is unknown"
		return sr, false
	case driver.OutcomeFailed:
		sr.Status, sr.ErrorCode, sr.Message = StepFailed, string(errcode.DriverError), "the action failed"
		return sr, false
	}
	if res.Verification == driver.VerificationMismatch {
		sr.Status, sr.ErrorCode, sr.Message = StepFailed, string(errcode.InputVerificationUnavailable), "the entered text did not verify"
		return sr, false
	}
	if confirmLaunch {
		pre := ""
		if preLaunch != nil {
			pre = preLaunch.AppID
		}
		if err := e.confirmLaunched(ctx, after, pre); err != nil {
			failStep(err, sr.Outcome) // the launch was sent: its outcome stays the driver's
			return sr, false
		}
	}
	if swipeSettles {
		// The swipe happened (sr.Outcome stays the driver's): the next step starts on a screen that stopped moving.
		var sel selector.Selector
		if s.Action.Target != nil && s.Action.Target.Selector != nil {
			sel = *s.Action.Target.Selector
		}
		snap, serr := e.settle(ctx, sel, after)
		if serr != nil {
			failStep(serr, sr.Outcome)
			return sr, false
		}
		e.lastSnap = snap
	}
	if s.Action.Op == action.OpTap && awaited != nil && awaited.Platform == driver.IOS &&
		e.tapUnchanged(ctx, awaited, after, done) {
		// L4: the step passes; the warning says the tap may have gone to a layer Fahis cannot see.
		sr.Warnings = append(append([]string(nil), sr.Warnings...), tapNoChangeWarning)
	}
	sr.Status = StepPassed
	return sr, false
}

// confirmLaunched checks a launch step of the app under test, starting from the post-launch observation snap (nil:
// observe), with pre the app that was in front before the launch ("" = unknown). ASR-02: a launch was `confirmed`
// once the start command was sent, also for an app that died while starting. It returns nil once the app (or an
// allowed app) is in front, or another app than pre (a system dialog the app asked for at start: Android's permission
// controller, iOS's SpringBoard alert over the app); it fails on a crash, or when pre is still in front at the end of
// the guard's grace (the launch did not bring the app to the front). A front app never known ends as passed: the
// absence rule and the crash detector still judge the next steps. Limit: a relaunch of the app while it is in front
// (pre = the app) is confirmed by any other screen, the home screen of a crash at start included; the next step judges
// that screen.
func (e *executor) confirmLaunched(ctx context.Context, snap *snapshot.Snapshot, pre string) error {
	deadline := time.Now().Add(e.guard.grace)
	var lastErr error
	still := "" // pre, while it is seen in front
	for {
		if snap != nil {
			if err := e.guard.crashed(snap); err != nil {
				return err
			}
			switch app := snap.AppID; {
			case app == "":
				still = "" // unknown, as if never known
			case e.guard.foreign(snap) == "", pre == "", app != pre:
				return nil
			case e.appBehind(ctx):
				return nil // iOS: a system alert (named SpringBoard, like the home screen) over the running app
			default:
				still = app
			}
		}
		if !time.Now().Before(deadline) {
			switch {
			case snap == nil && lastErr != nil:
				return lastErr // the last read failed: what is in front now is not known
			case still != "":
				return notInFront(fmt.Sprintf("the launch did not bring it to the front within %.1f s", e.guard.grace.Seconds()), still)
			}
			return nil
		}
		select {
		case <-time.After(min(e.pollInterval(), time.Until(deadline))):
		case <-ctx.Done():
			return ctx.Err()
		}
		var err error
		snap, err = e.sess.Observe(ctx)
		if err != nil {
			if errcode.CodeOf(err) != errcode.DriverError || ctx.Err() != nil {
				return err
			}
			snap, lastErr = nil, err // a read failing while the app starts is one more poll
		}
	}
}

// appBehindProber is a driver that can tell whether the app under test runs in front behind another app's window
// (the Apple driver: a system alert is named SpringBoard, as the home screen is).
type appBehindProber interface {
	AppUnderTestInFront(ctx context.Context) (bool, error)
}

// appBehind reports whether the session's driver says the app under test is in front behind the observed app.
func (e *executor) appBehind(ctx context.Context) bool {
	ss, ok := e.sess.(*session.Session)
	if !ok {
		return false
	}
	p, ok := ss.Driver.(appBehindProber)
	if !ok {
		return false
	}
	in, err := p.AppUnderTestInFront(ctx)
	return err == nil && in
}

// appRunProber is a driver that can tell whether the app under test's process runs (the Apple driver).
type appRunProber interface {
	AppUnderTestNotRunning(ctx context.Context) (bool, error)
	// ForgetLaunch drops the evidence of earlier launches; see the Apple driver.
	ForgetLaunch()
}

// runProber is the session's driver as an appRunProber: nil when the session is no *session.Session or its driver
// has no such methods.
func (e *executor) runProber() appRunProber {
	ss, ok := e.sess.(*session.Session)
	if !ok {
		return nil
	}
	p, _ := ss.Driver.(appRunProber)
	return p
}

// launchProbeWait is how long startCrash waits for the driver to say whether the app runs. A hub iPhone whose app
// died in init does not answer for about 60 s (measured on TestingBot, iOS 26.5).
var launchProbeWait = 90 * time.Second

// cloudAction reports whether s is an action that gets cloudActionBudget.
func (e *executor) cloudAction(s testspec.Step) bool {
	return e.cloud && s.Action.Op != action.OpLaunch
}

// startCrash is asked when a launch of the app under test did not answer within bound: it returns the crash error when
// the driver then says the app does not run (K: an app that dies while starting made the launch, or the read after it,
// hang, and the step ended ACTION_TIMEOUT). nil when the app runs, the driver cannot tell, or it does not answer
// within launchProbeWait.
func (e *executor) startCrash(ctx context.Context, bound time.Duration) error {
	p := e.runProber()
	if p == nil {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, launchProbeWait)
	defer cancel()
	for {
		gone, err := p.AppUnderTestNotRunning(pctx)
		if err == nil {
			if !gone {
				return nil
			}
			return crashError{errcode.New(errcode.PreconditionFailed, fmt.Sprintf("the app under test crashed (it ended while starting: "+
				"the launch did not answer within %.0f s and the app is not running). Set defaults.foregroundGuardMs: 0 if that is expected", bound.Seconds()))}
		}
		if c := errcode.CodeOf(err); c == errcode.UnsupportedCapability || c == errcode.SessionNotFound {
			return nil // it can never turn into an answer
		}
		select {
		case <-pctx.Done():
			return nil
		case <-time.After(e.pollInterval()):
		}
	}
}

// actionable observes until sel resolves to exactly one element whose bounds are equal in two consecutive
// observations (Flutter moves elements about 0.5 s after navigation), bounded by defaults.actionTimeoutMs.
func (e *executor) actionable(ctx context.Context, sel selector.Selector) error {
	return e.awaitActionable(ctx, sel, "")
}

// KeyboardHint ends the message of an ELEMENT_NOT_FOUND after a hide_keyboard that left the keyboard shown: on iOS
// an element under the keyboard is not in the accessibility tree, so it reads as missing, not as covered.
const KeyboardHint = "an on-screen keyboard is shown (hide_keyboard could not hide it); the target may be under it"

// noteKeyboard keeps keyboardLeft after a dispatched step: hide_keyboard sets it from its warning, launch and
// terminate clear it (the app's screen is gone).
func (e *executor) noteKeyboard(op string, warnings []string) {
	switch op {
	case action.OpHideKeyboard:
		e.keyboardLeft = false
		for _, w := range warnings {
			if strings.HasPrefix(w, driver.WarnKeyboardStillShown) {
				e.keyboardLeft = true
			}
		}
	case action.OpLaunch, action.OpTerminate:
		e.keyboardLeft = false
	}
}

// awaitActionable is actionable; a non-empty coverOp (tap, long-press) also treats a target whose tap point is
// covered by another clickable element as not stable yet, and fails PRECONDITION_FAILED if it stays covered (T328).
func (e *executor) awaitActionable(ctx context.Context, sel selector.Selector, coverOp string) error {
	timeout := time.Duration(e.t.Defaults.ActionTimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(testspec.DefaultActionTimeoutMs) * time.Millisecond
	}
	poll := e.pollInterval()
	deadline := time.Now().Add(timeout)
	actx, cancel := context.WithDeadline(ctx, deadline) // every observation ends with the action budget
	defer cancel()
	var prev *driver.Bounds
	var prevAt time.Time // when the observation that set prev was captured
	var tooClose bool    // the last two observations were equal but less than poll apart
	var last error
	var coverMsg string
	timeoutErr := func() error {
		if last != nil {
			return last
		}
		if coverMsg != "" {
			return errcode.New(errcode.PreconditionFailed, fmt.Sprintf(
				"%s target stayed covered by %s at its tap point for %s; nothing was dispatched", coverOp, coverMsg, timeout)).
				WithOutcome(errcode.NotStarted)
		}
		if tooClose {
			return errcode.New(errcode.ActionTimeout, fmt.Sprintf(
				"the target could not be observed still twice %s apart within %s", poll, timeout))
		}
		return errcode.New(errcode.ActionTimeout, fmt.Sprintf("the target kept moving for %s", timeout))
	}
	if lo, ok := e.sess.(target.LatestObserver); ok {
		if snap, valid := lo.Latest(); valid && snap != nil {
			if idx, rerr := selector.Resolve(sel, snap.Elements); rerr == nil {
				b := snap.Elements[idx].Bounds
				cx, cy := b.Center()
				if coverOp == "" || action.CoveredBy(snap, idx, [2]int{cx, cy}) < 0 {
					prev, prevAt = &b, snap.CapturedAt
					if e.settledID != "" && snap.SnapshotID == e.settledID {
						e.lastSnap = snap
						return nil // settle already saw this capture twice with every element's bounds equal
					}
					if wait := poll - time.Since(snap.CapturedAt); wait > 0 {
						select {
						case <-time.After(min(wait, time.Until(deadline))):
						case <-ctx.Done():
							return ctx.Err()
						}
					}
				}
			}
		}
	}
	for {
		snap, err := e.observeGuarded(actx, sel)
		if err != nil {
			if ctx.Err() == nil && actx.Err() != nil {
				return timeoutErr() // the read outlived the action deadline, not the run
			}
			return err
		}
		e.lastSnap = snap
		idx, rerr := selector.Resolve(sel, snap.Elements)
		coverMsg = ""
		if rerr == nil {
			b := snap.Elements[idx].Bounds
			if coverOp != "" {
				cx, cy := b.Center()
				if c := action.CoveredBy(snap, idx, [2]int{cx, cy}); c >= 0 {
					coverMsg = action.CoverSummary(snap.Elements[c])
				}
			}
			if coverMsg != "" {
				prev, last, tooClose = nil, nil, false
			} else {
				tooClose = false
				if prev != nil && *prev == b {
					if snap.CapturedAt.Sub(prevAt) >= poll && time.Now().Before(deadline) {
						return nil
					}
					tooClose = true // equal, but not a full poll apart: the deadline left no room for the gap
				}
				prev, prevAt, last = &b, snap.CapturedAt, nil
			}
		} else {
			prev, last, tooClose = nil, rerr, false
		}
		if !time.Now().Before(deadline) {
			return timeoutErr()
		}
		select {
		case <-time.After(min(poll, time.Until(deadline))):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// typedDevice names the device of op for what the run typed on it: two targets can be one device. The serial of a cloud
// phone can be the name of its model, so its session names it.
func typedDevice(op *target.Opened, targetName string) string {
	if op.Cloud != nil && op.Cloud.SessionID != "" {
		return op.Cloud.Provider + " " + op.Cloud.SessionID
	}
	if op.Serial == "" {
		return "target " + targetName
	}
	return op.Serial
}
