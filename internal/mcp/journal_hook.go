package mcp

import (
	"context"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// recorder writes one session's journal (SPEC §12.1). A failed write marks the journal incomplete: it stays
// readable, but save_test refuses to export a trace that lost entries.
type recorder struct {
	j   *compiler.Journal
	now func() time.Time
	// secrets returns the session's effective secret values: its redaction policy's explicit values (with the
	// secretEnv values it resolved) and every non-empty allowlisted environment value.
	secrets func() []string

	mu      sync.Mutex
	broken  bool
	ended   bool
	app     string
	context string
}

func (r *recorder) append(e compiler.Entry, snap *snapshot.Snapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended || r.broken {
		return
	}
	e.At = r.now().UTC()
	if snap != nil {
		if e.Kind == compiler.KindSessionStart {
			e.Platform = snap.Platform
		}
		if snap.AppID != r.app {
			e.AppID, r.app = snap.AppID, snap.AppID
		}
		if snap.Context != r.context {
			e.Context, r.context = snap.Context, snap.Context
		}
	}
	// The one choke point: no entry reaches the file before every secret value is scrubbed from it (SPEC §17.2).
	if r.secrets != nil {
		e, _ = compiler.SanitizeEntry(e, r.secrets())
	}
	if err := r.j.Append(e); err != nil {
		r.broken = true
	}
}

func (r *recorder) incomplete() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.broken
}

// end appends session_end once and closes the file.
func (r *recorder) end() {
	r.append(compiler.Entry{Kind: compiler.KindSessionEnd, Outcome: compiler.OutcomeConfirmed}, nil)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.ended {
		r.ended = true
		_ = r.j.Close()
	}
}

// startJournal creates the session's journal under <artifactsDir>/sessions/<id> and records session_start.
func (s *Server) startJournal(id string, sess *session.Session, snap *snapshot.Snapshot, caps driver.Capabilities, allowedEnv []string) (*recorder, error) {
	j, err := compiler.Create(s.cfg.Config.ArtifactsDir, "sessions/"+id)
	if err != nil {
		return nil, err
	}
	r := &recorder{j: j, now: s.cfg.Now}
	r.secrets = func() []string {
		out := sess.RedactPolicy().SecretValues
		for _, env := range allowedEnv {
			if v := os.Getenv(env); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	var names []string
	for n, c := range caps {
		if c.Status != driver.StatusUnsupported {
			names = append(names, string(n))
		}
	}
	slices.Sort(names)
	r.append(compiler.Entry{Kind: compiler.KindSessionStart, Outcome: compiler.OutcomeConfirmed, Capabilities: names,
		SnapshotID: snap.SnapshotID}, snap)
	return r, nil
}

// secretValues is every value that must never be journaled as typed text.
// It is the same list the recorder scrubs every entry with.
func (e *entry) secretValues() []string {
	if e.rec != nil && e.rec.secrets != nil {
		return e.rec.secrets()
	}
	return e.sess.RedactPolicy().SecretValues
}

// outcomeOf maps a mutation's result to a journal outcome.
func outcomeOf(res driver.ActionResult, err error) (outcome, code string) {
	if err != nil {
		if ec, ok := errcode.As(err); ok {
			code = string(ec.Code)
			switch ec.Outcome {
			case errcode.Failed:
				return compiler.OutcomeFailed, code
			case errcode.Unknown:
				return compiler.OutcomeUncertain, code
			}
			switch res.Outcome {
			case driver.OutcomeConfirmed, driver.OutcomeUnknown:
				// The driver dispatched it: an executed mutation is never dropped as not started (SPEC §12.2).
				return compiler.OutcomeUncertain, code
			case driver.OutcomeFailed:
				// The driver ran it and it failed: kept for review as a failed mutation (SPEC §12.2).
				return compiler.OutcomeFailed, code
			}
			return compiler.OutcomeNotStarted, code
		}
		return compiler.OutcomeUncertain, string(errcode.DriverError)
	}
	switch res.Outcome {
	case driver.OutcomeUnknown:
		return compiler.OutcomeUncertain, string(errcode.UncertainOutcome)
	case driver.OutcomeFailed:
		return compiler.OutcomeFailed, string(errcode.DriverError)
	}
	return compiler.OutcomeConfirmed, ""
}

// journalAction records one dispatched (or refused) device action with the element it resolved to.
func (s *Server) journalAction(e *entry, a action.Action, d time.Duration, res driver.ActionResult, sub *session.Subject, after *snapshot.Snapshot, err error) {
	if e.rec == nil {
		return
	}
	outcome, code := outcomeOf(res, err)
	// A fill whose subject is unknown cannot be shown to be nonsensitive: its text is never kept.
	sensitive := a.Op == action.OpFill && sub == nil
	var ev *compiler.Evidence
	snap := after
	if sub != nil {
		x := compiler.EvidenceOf(sub.Snapshot, sub.Index, compiler.ProfileOf(a), "")
		ev, sensitive = &x, sensitive || x.Sensitive
		if snap == nil {
			snap = sub.Snapshot
		}
	}
	red, secretRef, unresolved := compiler.RedactAction(a, sensitive, e.secretValues())
	ent := compiler.Entry{
		Kind: compiler.KindAction, Op: a.Op, Action: &red, Subject: ev, Outcome: outcome, ErrorCode: code,
		DurationMs: max(0, d.Milliseconds()), SecretRef: secretRef, UnresolvedSecret: unresolved,
	}
	if after != nil {
		ent.SnapshotID = after.SnapshotID
	}
	e.rec.append(ent, snap)
}

// journalCheck records a wait or an assertion. Any error or unsatisfied check is a failed entry.
func (s *Server) journalCheck(e *entry, kind string, a action.Action, check assertion.Check, snap *snapshot.Snapshot, d time.Duration, err error) {
	if e.rec == nil {
		return
	}
	outcome, code := compiler.OutcomeConfirmed, ""
	if err != nil || !check.Satisfied {
		outcome, code = compiler.OutcomeFailed, string(errcode.AssertionFailed)
		if err != nil {
			code = codeOf(err)
		}
	}
	ent := compiler.Entry{Kind: kind, Op: a.Op, Action: &a, Outcome: outcome, ErrorCode: code, DurationMs: max(0, d.Milliseconds())}
	if check.Kind != "" {
		c := check
		ent.Check = &c
		if snap != nil && check.Subject != "" {
			for i := range snap.Elements {
				if snap.Elements[i].Ref == check.Subject {
					x := compiler.EvidenceOf(snap, i, predicateProfile(a), "")
					ent.Subject = &x
					break
				}
			}
		}
	}
	if snap != nil {
		ent.SnapshotID = snap.SnapshotID
	}
	e.rec.append(ent, snap)
}

func (s *Server) endJournal(e *entry) {
	if e.rec != nil {
		e.rec.end()
	}
}

func predicateProfile(a action.Action) arabic.Profile {
	if a.Predicate == nil {
		return ""
	}
	return a.Predicate.Match
}

type saveInput struct {
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Format    string `json:"format"`
	Overwrite bool   `json:"overwrite"`
}

type saveData struct {
	Path     string   `json:"path"`
	Status   string   `json:"status"`
	Warnings []string `json:"warnings"`
}

// saveTest compiles the live session's journal into a test file inside the project (SPEC §12.2).
func (s *Server) saveTest(ctx context.Context, owner string, in *saveInput) (any, *toolFailure) {
	if s.cfg.ReadOnly {
		return fail(failure(errcode.PolicyDenied, "exports are not allowed in read-only mode"))
	}
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	if e.rec == nil || e.rec.incomplete() {
		return fail(failure(errcode.DriverError, "the session journal is incomplete"))
	}
	root := s.cfg.ProjectRoot
	if root == "" {
		if root, err = os.Getwd(); err != nil {
			return fail(failure(errcode.DriverError, "the project root is unknown"))
		}
	}
	res, err := compiler.Save(compiler.SaveOptions{
		JournalPath: e.rec.j.Path(), Out: in.Path, BaseDir: root, ProjectRoot: root, Name: in.Name,
		Format: in.Format, Overwrite: in.Overwrite, AllowedSecretEnv: s.cfg.Config.AllowedSecretEnv,
	})
	if err != nil {
		return fail(err)
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return saveData{Path: res.Path, Status: string(res.Status), Warnings: warnings}, nil
}
