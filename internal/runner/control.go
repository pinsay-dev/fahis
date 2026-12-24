package runner

import (
	"context"
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// maxExecutedSteps bounds the steps one attempt starts (blocks included), loops or not.
const maxExecutedSteps = 10000

// Skip reasons and repeat stop reasons recorded in step results.
const (
	reasonWhenFalse = "when_false"
	reasonAbsent    = "absent"
	stopWhileFalse  = "while_false"
	stopTimes       = "times"
)

// stepRef is a step with the result id it gets (prefix + id).
type stepRef struct {
	id   string
	step testspec.Step
}

// walkSteps calls fn for every step of the lists, blocks first and then their children (ids joined with "/");
// it stops, returning false, when fn returns false.
func walkSteps(steps []testspec.Step, prefix string, fn func(stepRef) bool) bool {
	for _, s := range steps {
		ref := stepRef{id: prefix + s.ID, step: s}
		if !fn(ref) {
			return false
		}
		if s.Block != nil && !walkSteps(s.Block.Steps, ref.id+"/", fn) {
			return false
		}
	}
	return true
}

// preflightCaps lists the capabilities a step needs itself (not its children): a block's while predicate counts
// like an assert's.
func preflightCaps(s testspec.Step) []driver.CapabilityName {
	if s.Block != nil {
		if s.Block.While == nil {
			return nil
		}
		return capabilitiesOf(testspec.Step{Action: action.Action{Op: action.OpAssert, Predicate: s.Block.While}})
	}
	if s.CopyText != nil || s.Response != nil || s.Layers != nil {
		return nil
	}
	return capabilitiesOf(s)
}

// usesDigits reports whether the step itself (not its children) evaluates a digits predicate.
func usesDigits(s testspec.Step) bool {
	if s.Block != nil {
		return s.Block.While != nil && s.Block.While.Kind == assertion.KindDigits
	}
	return s.Action.Predicate != nil && s.Action.Predicate.Kind == assertion.KindDigits
}

// opOf is the op recorded for a step: the action's, the block kind or copy_text.
func opOf(s testspec.Step) string {
	switch {
	case s.Block != nil:
		return s.Block.Kind
	case s.CopyText != nil:
		return "copy_text"
	case s.Response != nil:
		return "measure_response"
	case s.Layers != nil:
		return "measure_layers"
	}
	return s.Action.Op
}

// runList runs steps in order; ids are prefix+step.ID. After the first failure the remaining steps of this list
// are recorded as not run (blocks as one entry; their children are not listed) and the failure is returned.
func (e *executor) runList(ctx, parent context.Context, steps []testspec.Step, prefix string, out *attemptOut) *stepFail {
	var first *stepFail
	for _, s := range steps {
		if first != nil {
			out.Steps = append(out.Steps, StepResult{ID: prefix + s.ID, Op: opOf(s), Status: StepNotRun})
			continue
		}
		first = e.runOne(ctx, parent, s, prefix+s.ID, out)
	}
	return first
}

// record appends a finished step result and returns its failure, if any.
func (e *executor) record(out *attemptOut, sr StepResult) *stepFail {
	out.Steps = append(out.Steps, sr)
	return failOf(sr)
}

func failOf(sr StepResult) *stepFail {
	if sr.Status != StepFailed {
		return nil
	}
	return &stepFail{code: sr.ErrorCode, outcome: sr.Outcome, msg: sr.Message, id: sr.ID}
}

// withLeaf returns the block's failure f carrying the deepest failure below it (child's own leaf, else child).
func withLeaf(f, child *stepFail) *stepFail {
	if f != nil && child != nil {
		f.leaf = child.leafOf()
	}
	return f
}

// failErr marks sr failed with err, as runStep does: a cancelled run has no code, a dead step context is an
// ACTION_TIMEOUT.
func failErr(ctx, parent context.Context, sr *StepResult, err error, outcome string) {
	sr.Status, sr.Outcome = StepFailed, outcome
	sr.Message = errMsg(err)
	switch {
	case parent.Err() != nil:
		sr.ErrorCode = codeCancelled
	case ctx.Err() != nil:
		sr.ErrorCode, sr.Message = string(errcode.ActionTimeout), "deadline exceeded"
	default:
		sr.ErrorCode = string(errcode.CodeOf(err))
	}
}

// runOne runs one step of a list (a plain action, copy_text, a measure step or a block) and records its result(s).
func (e *executor) runOne(ctx, parent context.Context, s testspec.Step, id string, out *attemptOut) *stepFail {
	start := time.Now()
	e.tl.startStep(id, opOf(s))
	sr := StepResult{ID: id, Op: opOf(s)}
	plain := s.Block == nil && s.CopyText == nil && s.Response == nil && s.Layers == nil
	e.guard = e.newGuard()
	pre := ""
	if plain {
		pre = string(errcode.NotStarted)
	}
	done := func() StepResult {
		sr.DurationMs = time.Since(start).Milliseconds()
		return sr
	}

	if e.executed++; e.executed > maxExecutedSteps {
		failErr(ctx, parent, &sr, errcode.New(errcode.InvalidInput, fmt.Sprintf("step limit %d reached", maxExecutedSteps)), pre)
		return e.record(out, done())
	}
	tmplWhile := (*action.Predicate)(nil)
	if s.Block != nil && s.Captures {
		tmplWhile = s.Block.While // only a condition that holds a capture reference is expanded again per pass
	}
	if s.Captures {
		s2, err := testspec.ExpandCaptures(s, e.captures)
		if err != nil {
			failErr(ctx, parent, &sr, err, pre)
			return e.record(out, done())
		}
		s = s2
	}

	switch {
	case s.Block != nil && s.Block.Kind == testspec.BlockRunFlow:
		return e.runFlow(ctx, parent, s, id, out, start)
	case s.Block != nil:
		return e.runRepeat(ctx, parent, s, tmplWhile, id, out, start)
	case s.CopyText != nil:
		if s.SkipIfAbsent {
			skipped, err := e.absent(ctx, *s.CopyText.Target.Selector, s.AbsentTimeoutMs)
			if err != nil {
				failErr(ctx, parent, &sr, err, "")
				return e.record(out, done())
			}
			if skipped {
				sr.Status, sr.Reason = StepSkipped, reasonAbsent
				return e.record(out, done())
			}
		}
		e.copyText(ctx, parent, s, &sr)
		return e.record(out, done())
	case s.Response != nil:
		if e.measure == nil {
			if s.Optional && e.r.o.AllowOptional {
				sr.Status, sr.Message = StepSkipped, "measure_response works only on a tizen target with devtools (a browser)"
			} else {
				failErr(ctx, parent, &sr, errcode.New(errcode.UnsupportedCapability, "measure_response works only on a tizen target with devtools (a browser)"), "")
			}
			return e.record(out, done())
		}
		if e.measureResponse(ctx, parent, s, &sr, out) {
			e.actedAt, e.lastTerminate = time.Now(), false
		}
		return e.record(out, done())
	case s.Layers != nil:
		if e.layers == nil {
			if s.Optional && e.r.o.AllowOptional {
				sr.Status, sr.Message = StepSkipped, "measure_layers works only on a tizen target with devtools (a browser)"
			} else {
				failErr(ctx, parent, &sr, errcode.New(errcode.UnsupportedCapability, "measure_layers works only on a tizen target with devtools (a browser)"), "")
			}
			return e.record(out, done())
		}
		e.measureLayers(ctx, parent, s, &sr, out)
		return e.record(out, done())
	}

	// A plain action step.
	if s.SkipIfAbsent && s.Action.Op != action.OpWait && s.Action.Target != nil && s.Action.Target.Selector != nil {
		skipped, err := e.absent(ctx, *s.Action.Target.Selector, s.AbsentTimeoutMs)
		if err != nil {
			failErr(ctx, parent, &sr, err, pre)
			return e.record(out, done())
		}
		if skipped {
			sr.Status, sr.Reason = StepSkipped, reasonAbsent
			return e.record(out, done())
		}
	}
	res, counted := e.runStep(ctx, parent, s, false)
	res.ID = id
	if counted {
		out.required++
	}
	if s.SkipIfAbsent && s.Action.Op == action.OpWait && res.Status == StepFailed &&
		res.ErrorCode == string(errcode.WaitTimeout) && res.Check != nil && res.Check.Reason == "not_found" {
		res.Status, res.Reason = StepSkipped, reasonAbsent
		res.ErrorCode, res.Message, res.Outcome = "", "", ""
		res.Expected, res.Actual, res.Detail = "", "", ""
	}
	return e.record(out, res)
}

// absent polls fresh observations every pollInterval until sel matches an element (false) or timeoutMs (0 = the
// default) has passed without a match (true).
//
// Every observation feeds the step's foreground guard: when it trips and sel has no match in that observation the
// step fails PRECONDITION_FAILED (a foreign app in front is not an absent control). A match always wins. Another
// app's screen never counts as the target's absence (ASR-02): when the window ends on it, the step fails
// PRECONDITION_FAILED instead of being skipped.
func (e *executor) absent(ctx context.Context, sel selector.Selector, timeoutMs int) (bool, error) {
	if timeoutMs <= 0 {
		timeoutMs = testspec.DefaultAbsentTimeoutMs
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	if end := e.leaveEnd(); end.After(deadline) {
		deadline = end // the last read must not be of a screen the app is leaving
	}
	poll := e.pollInterval()
	for {
		began := time.Now()
		snap, err := e.sess.Observe(ctx)
		if err != nil {
			return false, err
		}
		if cerr := e.guard.crashed(snap); cerr != nil {
			return false, cerr
		}
		if len(selector.Find(sel, snap.Elements)) > 0 {
			return false, nil
		}
		if gerr := e.guard.see(snap); gerr != nil {
			return false, gerr
		}
		if !time.Now().Before(deadline) && !began.Before(e.leaveEnd()) {
			if other := e.guard.foreign(snap); other != "" {
				return false, notInFront(skipWhat, other)
			}
			return true, nil
		}
		select {
		case <-time.After(min(poll, time.Until(deadline))):
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

// evaluate observes once and evaluates p on that observation (a when: or repeat while condition). An absence
// condition on another app's screen fails PRECONDITION_FAILED at once, like an absence assert (ASR-02).
func (e *executor) evaluate(ctx context.Context, p assertion.Predicate) (assertion.Check, error) {
	snap, err := e.observeFor(ctx, p, nil)
	if err != nil {
		return assertion.Check{}, err
	}
	if cerr := e.guard.crashed(snap); cerr != nil {
		return assertion.Check{}, cerr
	}
	if other := e.guard.foreign(snap); other != "" && isAbsence(p) {
		return assertion.Check{}, notInFront(conditionWhat, other)
	}
	return assertion.Evaluate(p, snap, assertion.Options{AllowsApp: e.policy().AllowsApp, Overflow: session.OverflowOf(e.sess)})
}

// blockFailure marks the block failed because of its child's failure f.
func blockFailure(sr *StepResult, f *stepFail) {
	sr.Status, sr.ErrorCode, sr.Outcome = StepFailed, f.code, f.outcome
	sr.Message = f.id + ": " + f.msg
}

// runFlow runs a run_flow block: its result comes first, its children's after it.
func (e *executor) runFlow(ctx, parent context.Context, s testspec.Step, id string, out *attemptOut, start time.Time) *stepFail {
	b := s.Block
	sr := StepResult{ID: id, Op: b.Kind}
	if b.When != nil {
		p := assertion.Predicate{Kind: assertion.KindVisible}
		if b.When.Visible != nil {
			p.Selector = *b.When.Visible
		} else {
			p.Kind, p.Selector = assertion.KindAbsent, *b.When.Absent
		}
		check, err := e.evaluate(ctx, p)
		if err != nil {
			failErr(ctx, parent, &sr, err, "")
			sr.DurationMs = time.Since(start).Milliseconds()
			return e.record(out, sr)
		}
		if !check.Satisfied {
			sr.Status, sr.Reason = StepSkipped, reasonWhenFalse
			sr.DurationMs = time.Since(start).Milliseconds()
			return e.record(out, sr)
		}
	}
	idx := len(out.Steps)
	out.Steps = append(out.Steps, sr)
	e.depth++
	f := e.runList(ctx, parent, b.Steps, id+"/", out)
	e.depth--
	if f != nil {
		blockFailure(&sr, f)
	} else {
		sr.Status = StepPassed
	}
	sr.DurationMs = time.Since(start).Milliseconds()
	out.Steps[idx] = sr
	return withLeaf(failOf(sr), f)
}

// runRepeat runs a repeat block: up to Times passes, each preceded by one evaluation of While.
//
// while is the condition as written when it holds capture references (nil otherwise): it is expanded again before
// every evaluation, so a capture that a pass changed is seen by the next condition. Without capture references the
// statically expanded b.While is evaluated as it is.
func (e *executor) runRepeat(ctx, parent context.Context, s testspec.Step, while *action.Predicate, id string, out *attemptOut, start time.Time) *stepFail {
	b := s.Block
	sr := StepResult{ID: id, Op: b.Kind}
	idx := len(out.Steps)
	out.Steps = append(out.Steps, sr)
	var f, child *stepFail
	stop := stopTimes
	for i := 1; i <= b.Times; i++ {
		if b.While != nil {
			cond, err := b.While, error(nil)
			if while != nil {
				cond, err = testspec.ExpandPredicateCaptures(while, e.captures)
			}
			var check assertion.Check
			if err == nil {
				check, err = e.evaluate(ctx, *cond)
			}
			if err != nil {
				failErr(ctx, parent, &sr, err, "")
				f = failOf(sr)
				break
			}
			if !check.Satisfied {
				stop = stopWhileFalse
				break
			}
		}
		sr.Iterations++
		e.depth++
		f = e.runList(ctx, parent, b.Steps, fmt.Sprintf("%s[%d]/", id, i), out)
		e.depth--
		if f != nil {
			blockFailure(&sr, f)
			child = f
			break
		}
	}
	if f == nil {
		sr.Status, sr.StopReason = StepPassed, stop
	}
	sr.DurationMs = time.Since(start).Milliseconds()
	out.Steps[idx] = sr
	if child == nil {
		return failOf(sr)
	}
	return withLeaf(failOf(sr), child)
}

// copyText waits for the target to be one stable element (as an action does), then stores its full text or name
// in the capture. A sensitive element is never read.
func (e *executor) copyText(ctx, parent context.Context, s testspec.Step, sr *StepResult) {
	ct := s.CopyText
	if err := e.actionable(ctx, *ct.Target.Selector); err != nil {
		failErr(ctx, parent, sr, err, "")
		return
	}
	idx, err := selector.Resolve(*ct.Target.Selector, e.lastSnap.Elements)
	if err != nil {
		failErr(ctx, parent, sr, err, "")
		return
	}
	el := e.lastSnap.Elements[idx]
	if el.Sensitive {
		failErr(ctx, parent, sr, errcode.New(errcode.PolicyDenied, "copy_text cannot read a sensitive element"), "")
		return
	}
	val := firstNonEmpty(el.FullText, el.Text)
	if ct.From == "name" {
		val = firstNonEmpty(el.FullName, el.Name)
	}
	if e.captures == nil {
		e.captures = map[string]string{}
	}
	e.captures[ct.Into] = val
	sr.Status, sr.Value = StepPassed, val
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
