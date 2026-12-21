package mcp

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

type batchInput struct {
	SessionID          string                `json:"sessionId"`
	RequestID          string                `json:"requestId"`
	ExpectedSnapshotID string                `json:"expectedSnapshotId"`
	Preconditions      []assertion.Predicate `json:"preconditions"`
	Actions            []action.Action       `json:"actions"`
}

type batchRow struct {
	Index      int        `json:"index"`
	Op         string     `json:"op"`
	DurationMs int64      `json:"durationMs"`
	Check      *checkData `json:"check,omitempty"`
}

type batchData struct {
	CompletedCount int                `json:"completedCount"`
	Results        []batchRow         `json:"results"`
	Snapshot       *snapshot.Snapshot `json:"snapshot"`
}

func mutating(op string) bool {
	switch op {
	case action.OpTap, action.OpLongPress, action.OpFill, action.OpSwipe, action.OpNavigate,
		action.OpPressDPad, action.OpLaunch, action.OpTerminate, action.OpOpenLink, action.OpPressKey, action.OpHideKeyboard,
		action.OpEraseText, action.OpClearState, action.OpAddMedia:
		return true
	}
	return false
}

// mediaPaths confines add_media files to the project directory (where fahis.config.json is; the working directory
// when there is none) and returns that folder and the relative names.
func (s *Server) mediaPaths(files []string) (string, []string, error) {
	root := s.cfg.ProjectRoot
	if root == "" {
		var err error
		if root, err = os.Getwd(); err != nil {
			return "", nil, failure(errcode.DriverError, "the project root is unknown")
		}
	}
	return action.ConfineMedia(root, files)
}

// batchFail is a batch failure before any action ran (index >= 0 names the offender) or after completed ones.
func batchFail(err error, snapshotID string, index, completed int, started bool) (any, *toolFailure) {
	f := &toolFailure{err: err, snapshotID: snapshotID, started: started, completedCount: &completed}
	if index >= 0 {
		f.failedIndex = &index
	}
	return nil, f
}

// validateBatch checks the whole batch before any device call (SPEC §10.4).
func (s *Server) validateBatch(in *batchInput) (index int, err error) {
	policy := s.actionPolicy()
	for i := range in.Preconditions {
		s.inheritMatch(&in.Preconditions[i])
		p, err := in.Preconditions[i].Normalize()
		if err != nil {
			return i, err
		}
		in.Preconditions[i] = p
	}
	mutated := false
	for i := range in.Actions {
		a := &in.Actions[i]
		a.InheritMatch(s.config().MatchProfile())
		if a.Op == action.OpSwipe && (a.Until != nil || a.MaxSwipes != nil) {
			return i, failure(errcode.InvalidInput, "swipe.until is only available in YAML tests")
		}
		if err := a.Normalize(); err != nil {
			return i, err
		}
		if s.cfg.ReadOnly && mutating(a.Op) {
			return i, failure(errcode.PolicyDenied, fmt.Sprintf("action %d (%s) is a mutation and is not allowed in read-only mode", i, a.Op))
		}
		for _, env := range a.SecretEnvs() {
			if !policy.AllowsSecretEnv(env) {
				return i, failure(errcode.PolicyDenied, fmt.Sprintf("action %d: secretEnv %q is not allowed by policy", i, env))
			}
		}
		if (a.Op == action.OpLaunch || a.Op == action.OpTerminate || a.Op == action.OpOpenLink || a.Op == action.OpClearState) && !policy.AllowsApp(a.AppID) {
			return i, failure(errcode.PolicyDenied, fmt.Sprintf("action %d: appId %q is not allowed by policy", i, a.AppID))
		}
		if a.Op == action.OpAddMedia {
			if _, _, err := s.mediaPaths(a.Files); err != nil {
				return i, err
			}
		}
		if mutated && a.Target != nil && a.Target.Ref != "" {
			return i, failure(errcode.InvalidInput, fmt.Sprintf("action %d uses a ref after a mutation; use a selector", i))
		}
		if mutating(a.Op) {
			mutated = true
		}
	}
	return -1, nil
}

func (s *Server) executeBatch(ctx context.Context, owner string, in *batchInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	if idx, err := s.validateBatch(in); err != nil {
		return batchFail(err, "", idx, 0, false)
	}
	sess := e.sess
	if in.ExpectedSnapshotID != "" {
		cur, valid := sess.Store.CurrentValid()
		switch {
		case cur == nil || cur.SnapshotID != in.ExpectedSnapshotID:
			return batchFail(failure(errcode.PreconditionFailed, "expectedSnapshotId is not the current snapshot"), snapID(cur), -1, 0, false)
		case !valid:
			return batchFail(failure(errcode.PreconditionFailed, "expectedSnapshotId was invalidated by a mutation"), cur.SnapshotID, -1, 0, false)
		}
	}
	if len(in.Preconditions) > 0 {
		snap, err := s.observeFor(ctx, e, nil, in.Preconditions...)
		if err != nil {
			return batchFail(err, "", -1, 0, false)
		}
		for i, p := range in.Preconditions {
			if err := s.absenceFront(e, p, snap); err != nil {
				return batchFail(err, snap.SnapshotID, i, 0, false)
			}
			check, err := assertion.Evaluate(p, snap, assertion.Options{AllowsApp: s.actionPolicy().AllowsApp, Overflow: e.sess.OverflowFunc()})
			if err != nil {
				return batchFail(err, snap.SnapshotID, i, 0, false)
			}
			if !check.Satisfied {
				return batchFail(failure(errcode.PreconditionFailed, fmt.Sprintf("precondition %d failed: %s%s", i, checkOf(check, e.secretValues()).Message, detailLines(check, e.secretValues()))),
					snap.SnapshotID, i, 0, false)
			}
		}
	}

	rows := make([]batchRow, 0, len(in.Actions))
	mutated := false
	for i, a := range in.Actions {
		start := s.cfg.Now()
		row := batchRow{Index: i, Op: a.Op}
		var ferr error
		var snapshotID string
		started, acted := false, mutated
		switch a.Op {
		case action.OpWait:
			row.Check, snapshotID, ferr = s.batchWait(ctx, e, a)
		case action.OpAssert:
			row.Check, snapshotID, ferr = s.batchAssert(ctx, e, a)
		default:
			if mutating(a.Op) {
				mutated = true
			}
			snapshotID, ferr = s.batchDo(ctx, e, a)
			started = true
		}
		if ferr != nil {
			if ec, ok := errcode.As(ferr); ok && acted && ec.Outcome != errcode.Failed && resendableCode(ec.Code) {
				ferr = ec.WithOutcome(errcode.Unknown) // an earlier action ran: sent again, the batch would repeat it
			}
			if snapshotID == "" {
				if cur, _ := sess.Store.Current(); cur != nil {
					snapshotID = cur.SnapshotID
				}
			}
			return batchFail(ferr, snapshotID, i, len(rows), started)
		}
		row.DurationMs = max(0, s.cfg.Now().Sub(start).Milliseconds())
		rows = append(rows, row)
	}

	final, err := sess.Observe(ctx)
	var page *snapshot.Snapshot
	if err == nil {
		page, err = firstPage(sess, final)
	}
	if err != nil {
		if ec, ok := errcode.As(err); ok && mutated {
			err = ec.WithOutcome(errcode.Unknown) // the actions ran; their final state was not read
		}
		return batchFail(err, "", -1, len(rows), mutated)
	}
	return batchData{CompletedCount: len(rows), Results: rows, Snapshot: page}, nil
}

func snapID(s *snapshot.Snapshot) string {
	if s == nil {
		return ""
	}
	return s.SnapshotID
}

func (s *Server) batchWait(ctx context.Context, e *entry, a action.Action) (*checkData, string, error) {
	wo := assertion.WaitOptions{Timeout: assertion.DefaultWaitTimeout, Poll: assertion.DefaultPoll}
	if a.TimeoutMs != nil {
		wo.Timeout = time.Duration(*a.TimeoutMs) * time.Millisecond
	}
	if a.PollMs != nil {
		wo.Poll = time.Duration(*a.PollMs) * time.Millisecond
	}
	if a.StableForMs != nil {
		wo.StableFor = time.Duration(*a.StableForMs) * time.Millisecond
	}
	start := s.cfg.Now()
	check, snap, err := s.absenceWait(ctx, e, *a.Predicate, wo)
	s.journalCheck(e, compiler.KindWait, a, check, snap, s.cfg.Now().Sub(start), err)
	if err != nil {
		return nil, snapID(snap), hintWaitErr(err, check, snap, e.secretValues())
	}
	c := checkOf(check, e.secretValues())
	return &c, snapID(snap), nil
}

func (s *Server) batchAssert(ctx context.Context, e *entry, a action.Action) (*checkData, string, error) {
	snap, err := s.observeFor(ctx, e, nil, *a.Predicate)
	if err != nil {
		return nil, "", err
	}
	start := s.cfg.Now()
	var check assertion.Check
	err = s.absenceFront(e, *a.Predicate, snap)
	if err == nil {
		check, err = assertion.Evaluate(*a.Predicate, snap, assertion.Options{AllowsApp: s.actionPolicy().AllowsApp, Overflow: e.sess.OverflowFunc()})
	}
	s.journalCheck(e, compiler.KindAssert, a, check, snap, s.cfg.Now().Sub(start), err)
	if err != nil {
		return nil, snap.SnapshotID, err
	}
	c := checkOf(check, e.secretValues())
	if !check.Satisfied {
		return nil, snap.SnapshotID, failure(errcode.AssertionFailed, "assertion failed: "+c.Message+assertion.HintFor(check, snap)+detailLines(check, e.secretValues()))
	}
	return &c, snap.SnapshotID, nil
}

// batchDo runs one device action. A driver error keeps the error's own outcome; a non-catalog error means
// dispatch may have started.
func (s *Server) batchDo(ctx context.Context, e *entry, a action.Action) (string, error) {
	start := s.cfg.Now()
	run := a // the journal keeps the files as given; the driver gets the confined folder and relative names
	if a.Op == action.OpAddMedia {
		mediaRoot, files, err := s.mediaPaths(a.Files)
		if err != nil {
			return "", err
		}
		run.MediaRoot, run.Files = mediaRoot, files
	}
	res, after, sub, err := e.sess.DoSubject(ctx, run, s.actionPolicy())
	s.journalAction(e, a, s.cfg.Now().Sub(start), res, sub, after, err)
	id := snapID(after)
	if err != nil {
		return id, err
	}
	switch res.Outcome {
	case driver.OutcomeUnknown:
		return id, failure(errcode.UncertainOutcome, fmt.Sprintf("the %s may or may not have been performed", a.Op))
	case driver.OutcomeFailed:
		return id, errcode.New(errcode.DriverError, fmt.Sprintf("the %s failed", a.Op)).WithOutcome(errcode.Failed)
	}
	return id, nil
}
