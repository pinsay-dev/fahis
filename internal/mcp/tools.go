package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/pinsay-dev/fahis/internal/redact"
	"image/png"
	"os"
	"strings"
	"time"

	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/docs"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/mcp/schema"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/shotmask"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/strictjson"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	maxRequestBytes = 1 << 20
	pageElements    = snapshot.MaxPageElements
)

type toolHandler = server.ToolHandlerFunc

// handle adapts a typed tool body into an MCP tool handler: it validates the arguments against the generated
// input schema, decodes them strictly into T, runs fn, and wraps the outcome in the SPEC §10.2 envelope.
func handle[T any](s *Server, name string, fn func(ctx context.Context, owner string, in *T) (any, *toolFailure)) toolHandler {
	return func(ctx context.Context, req gomcp.CallToolRequest) (*gomcp.CallToolResult, error) {
		strict := func(raw []byte) error {
			// Unknown members are left to the schema check below, which names their location; duplicates and
			// case-confusable members are refused here, before it.
			var in T
			return strictjson.Decode(raw, &in, strictjson.Options{MaxBytes: maxRequestBytes, AllowUnknownFields: true})
		}
		res := s.call(ctx, name, req, strict, func(ctx context.Context, owner string, raw []byte) (any, *toolFailure) {
			var in T
			if err := strictjson.Decode(raw, &in, strictjson.Options{MaxBytes: maxRequestBytes}); err != nil {
				return nil, &toolFailure{err: err}
			}
			return fn(ctx, owner, &in)
		})
		return res, nil
	}
}

func (s *Server) call(ctx context.Context, name string, req gomcp.CallToolRequest, strict func(raw []byte) error, run func(ctx context.Context, owner string, raw []byte) (any, *toolFailure)) *gomcp.CallToolResult {
	owner, ok := clientFrom(ctx)
	if !ok {
		return s.failResult(toolFailure{err: failure(errcode.PolicyDenied, "request carries no client identity")})
	}
	var raw []byte
	if args := req.GetRawArguments(); args == nil {
		raw = []byte("{}")
	} else {
		b, err := json.Marshal(args)
		if err != nil {
			return s.failResult(toolFailure{err: failure(errcode.InvalidInput, "arguments are not JSON")})
		}
		raw = b
	}
	if len(raw) > maxRequestBytes {
		return s.failResult(toolFailure{err: failure(errcode.InvalidInput, "request exceeds 1 MiB")})
	}
	// Strict JSON (duplicate and case-confusable members) comes before schema validation and before dedup, so a
	// refused request reserves and stores nothing.
	var whole json.RawMessage // nesting depth first: nothing below walks arguments that are too deep
	if err := strictjson.Decode(raw, &whole, strictjson.Options{MaxBytes: maxRequestBytes}); err != nil {
		return s.failResult(toolFailure{err: err})
	}
	strictErr, schemaErr := strict(raw), validateInput(name, raw)
	// The strict decoders of predicates, actions and selectors refuse an unknown field too, and their messages may
	// name a field as the caller wrote it: then the schema check answers (inputMessage).
	if schemaErr != nil && (strictjson.IsUnknownMember(strictErr) || hasCallerName(raw)) {
		return s.failResult(toolFailure{err: schemaErr})
	}
	if err := cmp.Or(strictErr, schemaErr); err != nil {
		return s.failResult(toolFailure{err: err})
	}
	exec := func() *gomcp.CallToolResult {
		data, tf := run(ctx, owner, raw)
		if tf != nil {
			s.endGoneSession(ctx, owner, raw, tf)
			s.log.Printf("tool %s failed: %s", name, codeOf(tf.err))
			return s.failResult(*tf)
		}
		return okResult(data)
	}
	if dedupTools[name] {
		return s.dedupCall(owner, name, raw, exec)
	}
	return exec()
}

// failResult is the result of a failure, without the allowed secret values.
func (s *Server) failResult(f toolFailure) *gomcp.CallToolResult {
	return failResult(s.scrubFailure(f))
}

// scrubFailure replaces the allowed secret values in the failure's message. A session scrubs its own errors; this also
// covers the errors without one, such as a target that could not be opened. The old error stays as the cause.
func (s *Server) scrubFailure(f toolFailure) toolFailure {
	e, ok := errcode.As(f.err)
	if !ok {
		return f // failResult prints a fixed message for it
	}
	msg := scrubText(e.Message, envSecrets(s.config().AllowedSecretEnv))
	if msg != e.Message {
		f.err = &errcode.Error{Code: e.Code, Message: msg, Outcome: e.Outcome, Cause: f.err}
	}
	return f
}

// envSecrets is every non-empty value of the allowed secret environment variables.
func envSecrets(allowed []string) []string {
	var out []string
	for _, env := range allowed {
		if v := os.Getenv(env); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func codeOf(err error) string {
	if e, ok := errcode.As(err); ok {
		return string(e.Code)
	}
	return string(errcode.DriverError)
}

// validateInput checks raw against the tool's generated input schema; inputMessage says what the error tells.
func validateInput(name string, raw []byte) error {
	sch, err := schema.CompileInput(name)
	if err != nil {
		return failure(errcode.DriverError, "input schema unavailable")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return failure(errcode.InvalidInput, "arguments are not valid JSON")
	}
	if err := sch.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			return failure(errcode.InvalidInput, inputMessage(name, doc, ve))
		}
		return failure(errcode.InvalidInput, "invalid input")
	}
	return nil
}

func fail(err error) (any, *toolFailure) { return nil, &toolFailure{err: err} }

func failAt(err error, snapshotID string) (any, *toolFailure) {
	return nil, &toolFailure{err: err, snapshotID: snapshotID}
}

func (s *Server) handlers() map[string]toolHandler {
	return map[string]toolHandler{
		"start_session":       handle(s, "start_session", s.startSession),
		"get_screen":          handle(s, "get_screen", s.getScreen),
		"get_screen_diff":     handle(s, "get_screen_diff", s.getScreenDiff),
		"execute_batch":       handle(s, "execute_batch", s.executeBatch),
		"press_dpad":          handle(s, "press_dpad", s.pressDPad),
		"wait_for":            handle(s, "wait_for", s.waitFor),
		"assert_state":        handle(s, "assert_state", s.assertState),
		"get_focused_element": handle(s, "get_focused_element", s.getFocusedElement),
		"capture_screenshot":  handle(s, "capture_screenshot", s.captureScreenshot),
		"save_test":           handle(s, "save_test", s.saveTest),
		"end_session":         handle(s, "end_session", s.endSession),
		"get_docs":            handle(s, "get_docs", s.getDocs),
	}
}

func (s *Server) actionPolicy() action.Policy {
	return action.Policy{AllowedApps: s.config().AllowedApps, AllowedSecretEnv: s.config().AllowedSecretEnv}
}

func firstPage(sess *session.Session, snap *snapshot.Snapshot) (*snapshot.Snapshot, error) {
	return sess.Store.Page(snap.SnapshotID, "", pageElements)
}

// ---- start_session ----

type startInput struct {
	RequestID string `json:"requestId"`
	Target    string `json:"target"`
	Headed    bool   `json:"headed"`
	Launch    *bool  `json:"launch"`
	Locale    string `json:"locale"`
}

type startData struct {
	SessionID    string              `json:"sessionId"`
	Capabilities driver.Capabilities `json:"capabilities"`
	Snapshot     *snapshot.Snapshot  `json:"snapshot"`
}

func (s *Server) startSession(ctx context.Context, owner string, in *startInput) (any, *toolFailure) {
	if s.cfg.Target != "" && in.Target != s.cfg.Target {
		return fail(failure(errcode.PolicyDenied, "target is fixed by the server's --target"))
	}
	if err := s.reloadConfig(); err != nil {
		return fail(err)
	}
	launch := true
	if in.Launch != nil {
		launch = *in.Launch
	}
	if s.cfg.ReadOnly && launch {
		return fail(failure(errcode.InvalidInput, "read-only mode requires launch:false"))
	}
	if s.cfg.ReadOnly && in.Locale != "" {
		return fail(failure(errcode.InvalidInput, "read-only mode does not allow locale"))
	}
	if err := s.reg.reserve(); err != nil {
		return fail(err)
	}
	committed := false
	defer func() {
		if !committed {
			s.reg.release()
		}
	}()

	id, err := newID("sess_")
	if err != nil {
		return fail(failure(errcode.DriverError, "session id could not be generated"))
	}
	cfg := s.config()
	opened, err := s.cfg.Opener.Open(ctx, target.Options{
		Config:     cfg,
		TargetName: in.Target,
		SessionID:  id,
		Headed:     in.Headed,
		Launch:     launch && in.Locale == "", // with a locale the app starts after it is set
		ReadOnly:   s.cfg.ReadOnly,
		Home:       s.cfg.Home,
		SDKRoot:    s.cfg.SDKRoot,
		Lock:       s.cfg.Lock,
	})
	if err != nil {
		return fail(s.busyNextStep(err, owner))
	}
	for _, w := range opened.Warnings {
		s.log.Printf("session %s: %s", id, w)
	}
	if in.Locale != "" {
		err := applyLocale(ctx, opened, in.Locale, launch)
		if err != nil {
			closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			_ = opened.Session.Close(closeCtx)
			cancel()
			return fail(err)
		}
	}
	if launch {
		opened.Session.MarkActed()
	}
	snap, err := opened.Session.Observe(ctx)
	var page *snapshot.Snapshot
	if err == nil {
		page, err = firstPage(opened.Session, snap)
	}
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_ = opened.Session.Close(closeCtx)
		cancel()
		return fail(err)
	}
	rec, err := s.startJournal(id, opened.Session, snap, opened.Capabilities, cfg.AllowedSecretEnv)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_ = opened.Session.Close(closeCtx)
		cancel()
		return fail(err)
	}
	s.reg.commit(&entry{id: id, owner: owner, sess: opened.Session, appID: string(opened.AppID), artifacts: map[string]artifactRecord{}, rec: rec})
	committed = true
	return startData{SessionID: id, Capabilities: opened.Capabilities, Snapshot: page}, nil
}

// applyLocale sets the app language on a session opened without launching, then launches the app when asked.
func applyLocale(ctx context.Context, o *target.Opened, locale string, launch bool) error {
	if o.SetLocale == nil {
		return errcode.New(errcode.UnsupportedCapability, "locale is not supported on this target")
	}
	if err := o.SetLocale(ctx, locale); err != nil {
		return err
	}
	if !launch {
		return nil
	}
	if o.Launch == nil {
		return errcode.New(errcode.UnsupportedCapability, "this target cannot launch the app")
	}
	return o.Launch(ctx)
}

// ---- get_screen, get_screen_diff ----

type getScreenInput struct {
	SessionID   string `json:"sessionId"`
	RequestID   string `json:"requestId"` // accepted and ignored (SPEC §10.4)
	Cursor      string `json:"cursor"`
	MaxElements *int   `json:"maxElements"`
}

func (s *Server) getScreen(ctx context.Context, owner string, in *getScreenInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	max := pageElements
	if in.MaxElements != nil {
		max = *in.MaxElements
	}
	if in.Cursor != "" {
		page, err := e.sess.Store.Page("", in.Cursor, max)
		if err != nil {
			return fail(err)
		}
		return page, nil
	}
	snap, err := e.sess.Observe(ctx)
	if err != nil {
		return fail(err)
	}
	page, err := e.sess.Store.Page(snap.SnapshotID, "", max)
	if err != nil {
		return fail(err)
	}
	return page, nil
}

type getDiffInput struct {
	SessionID      string `json:"sessionId"`
	RequestID      string `json:"requestId"` // accepted and ignored (SPEC §10.4)
	BaseSnapshotID string `json:"baseSnapshotId"`
}

func (s *Server) getScreenDiff(ctx context.Context, owner string, in *getDiffInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	if _, err := e.sess.Observe(ctx); err != nil {
		return fail(err)
	}
	d, err := e.sess.Store.Diff(in.BaseSnapshotID)
	if err != nil {
		return fail(err)
	}
	return d, nil
}

// ---- press_dpad ----

type pressInput struct {
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"`
	Key       string `json:"key"`
	Repeat    *int   `json:"repeat"`
}

func (s *Server) pressDPad(ctx context.Context, owner string, in *pressInput) (any, *toolFailure) {
	if s.cfg.ReadOnly {
		return fail(failure(errcode.PolicyDenied, "press_dpad is a mutation and is not allowed in read-only mode"))
	}
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	a := action.Action{Op: action.OpPressDPad, Key: in.Key, Repeat: in.Repeat}
	start := s.cfg.Now()
	res, after, sub, err := e.sess.DoSubject(ctx, a, s.actionPolicy())
	s.journalAction(e, a, s.cfg.Now().Sub(start), res, sub, after, err)
	if err != nil {
		return nil, &toolFailure{err: err, started: true}
	}
	switch res.Outcome {
	case driver.OutcomeUnknown:
		return fail(failure(errcode.UncertainOutcome, "the key press may or may not have been delivered"))
	case driver.OutcomeFailed:
		return fail(errcode.New(errcode.DriverError, "the key press failed").WithOutcome(errcode.Failed))
	}
	if after == nil {
		if after, err = e.sess.Observe(ctx); err != nil {
			// The key press was delivered; its result was not read (as in execute_batch).
			if ec, ok := errcode.As(err); ok {
				err = ec.WithOutcome(errcode.Unknown)
			}
			return nil, &toolFailure{err: err, started: true}
		}
	}
	page, err := firstPage(e.sess, after)
	if err != nil {
		return fail(err)
	}
	return page, nil
}

// ---- wait_for, assert_state ----

// checkData is the SPEC §10.1 Check.
type checkData struct {
	Passed   bool   `json:"passed"`
	Kind     string `json:"kind"`
	Message  string `json:"message"`
	Observed any    `json:"observed,omitempty"`
	Match    string `json:"match,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// checkOf builds the response check; Observed, Match and Detail are scrubbed of the session's secret values.
func checkOf(c assertion.Check, secrets []string) checkData {
	msg := string(c.Kind) + " satisfied"
	if !c.Satisfied {
		reason := c.Reason
		if reason == "" {
			reason = "mismatch"
		}
		msg = fmt.Sprintf("%s not satisfied: %s (%d matching)", c.Kind, reason, c.Count)
	}
	d := checkData{Passed: c.Satisfied, Kind: string(c.Kind), Message: msg}
	if c.Observed != "" {
		d.Observed = scrubText(c.Observed, secrets)
	}
	d.Match = c.Match
	d.Detail = scrubText(c.Detail, secrets)
	return d
}

func scrubText(s string, secrets []string) string {
	if s == "" || len(secrets) == 0 {
		return s
	}
	return redact.Text(s, redact.Policy{SecretValues: secrets})
}

// detailLines is the check's scrubbed Detail on a new line of an error message, as YAML replay prints it.
func detailLines(c assertion.Check, secrets []string) string {
	if d := scrubText(c.Detail, secrets); d != "" {
		return "\n" + d
	}
	return ""
}

// inheritMatch gives every omitted match profile of a tool call's predicate the project's textMatch.
func (s *Server) inheritMatch(p *assertion.Predicate) {
	a := action.Action{Predicate: p}
	a.InheritMatch(s.config().MatchProfile())
}

type waitInput struct {
	SessionID   string              `json:"sessionId"`
	RequestID   string              `json:"requestId"` // accepted and ignored (SPEC §10.4)
	Predicate   assertion.Predicate `json:"predicate"`
	TimeoutMs   *int                `json:"timeoutMs"`
	PollMs      *int                `json:"pollMs"`
	StableForMs *int                `json:"stableForMs"`
}

type waitData struct {
	Check    checkData          `json:"check"`
	Snapshot *snapshot.Snapshot `json:"snapshot"`
}

func (s *Server) waitFor(ctx context.Context, owner string, in *waitInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	wo := assertion.WaitOptions{Timeout: assertion.DefaultWaitTimeout}
	if in.TimeoutMs != nil {
		wo.Timeout = time.Duration(*in.TimeoutMs) * time.Millisecond
	}
	if in.PollMs != nil {
		wo.Poll = time.Duration(*in.PollMs) * time.Millisecond
	}
	if in.StableForMs != nil {
		wo.StableFor = time.Duration(*in.StableForMs) * time.Millisecond
	}
	s.inheritMatch(&in.Predicate)
	start := s.cfg.Now()
	check, snap, err := s.absenceWait(ctx, e, in.Predicate, wo)
	s.journalCheck(e, compiler.KindWait, waitAction(in.Predicate, in.TimeoutMs, in.PollMs, in.StableForMs), check, snap, s.cfg.Now().Sub(start), err)
	if err != nil {
		id := ""
		if snap != nil {
			id = snap.SnapshotID
		}
		return failAt(hintWaitErr(err, check, snap, e.secretValues()), id)
	}
	page, err := firstPage(e.sess, snap)
	if err != nil {
		return fail(err)
	}
	return waitData{Check: checkOf(check, e.secretValues()), Snapshot: page}, nil
}

type assertInput struct {
	SessionID string              `json:"sessionId"`
	RequestID string              `json:"requestId"` // accepted and ignored (SPEC §10.4)
	Predicate assertion.Predicate `json:"predicate"`
}

func (s *Server) assertState(ctx context.Context, owner string, in *assertInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	s.inheritMatch(&in.Predicate)
	snap, err := s.observeFor(ctx, e, nil, in.Predicate)
	if err != nil {
		return fail(err)
	}
	start := s.cfg.Now()
	var check assertion.Check
	if _, err = in.Predicate.Normalize(); err == nil { // an invalid predicate is INVALID_INPUT on any screen
		err = s.absenceFront(e, in.Predicate, snap)
	}
	if err == nil {
		check, err = assertion.Evaluate(in.Predicate, snap, assertion.Options{AllowsApp: s.actionPolicy().AllowsApp, Overflow: e.sess.OverflowFunc()})
	}
	pred, _ := in.Predicate.Normalize()
	s.journalCheck(e, compiler.KindAssert, action.Action{Op: action.OpAssert, Predicate: &pred}, check, snap, s.cfg.Now().Sub(start), err)
	if err != nil {
		return failAt(err, snap.SnapshotID)
	}
	if !check.Satisfied {
		return failAt(failure(errcode.AssertionFailed, "assertion failed: "+checkOf(check, e.secretValues()).Message+assertion.HintFor(check, snap)+detailLines(check, e.secretValues())), snap.SnapshotID)
	}
	return checkOf(check, e.secretValues()), nil
}

// ---- get_focused_element ----

// maxFocusedTexts bounds get_focused_element's texts: the focused element may be a whole list.
const maxFocusedTexts = 20

// focusedTexts returns the visible texts (an element's name when it has no text) of els[at] and of the elements inside
// it, in element order (parents come before their children), without sensitive elements and without a value that
// repeats the one before it.
func focusedTexts(els []distiller.Element, at int) []string {
	texts := []string{}
	inside := map[string]bool{els[at].Key: true}
	for i := at; i < len(els) && len(texts) < maxFocusedTexts; i++ {
		el := els[i]
		if i > at && !inside[el.ParentKey] {
			continue
		}
		inside[el.Key] = true
		if el.Sensitive || !el.Visible {
			continue
		}
		v := el.Text
		if v == "" {
			v = el.Name
		}
		if v == "" || (len(texts) > 0 && texts[len(texts)-1] == v) {
			continue
		}
		texts = append(texts, v)
	}
	return texts
}

type sessionInput struct {
	SessionID string `json:"sessionId"`
	RequestID string `json:"requestId"` // accepted and ignored (SPEC §10.4)
}

func (s *Server) getFocusedElement(ctx context.Context, owner string, in *sessionInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	snap, err := e.sess.Observe(ctx)
	if err != nil {
		return fail(err)
	}
	var focused []int
	for i, el := range snap.Elements {
		if el.Focused != nil && *el.Focused {
			focused = append(focused, i)
		}
	}
	switch len(focused) {
	case 0:
		return failAt(failure(errcode.ElementNotFound, "no element has focus"), snap.SnapshotID)
	case 1:
		return struct {
			SnapshotID string   `json:"snapshotId"`
			Element    any      `json:"element"`
			Texts      []string `json:"texts"`
		}{snap.SnapshotID, snap.Elements[focused[0]], focusedTexts(snap.Elements, focused[0])}, nil
	}
	return failAt(failure(errcode.DriverError, "multiple focused elements"+assertion.ManyFocusedHint), snap.SnapshotID)
}

// ---- capture_screenshot ----

func (s *Server) captureScreenshot(ctx context.Context, owner string, in *sessionInput) (any, *toolFailure) {
	e, err := s.reg.get(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	// The policy is configuration only; no tool argument reaches it.
	var data []byte
	switch s.config().Privacy.Screenshots {
	case "explicit":
		img, err := e.sess.Screenshot(ctx)
		if err != nil {
			return fail(err)
		}
		data = img.PNG
		if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
			return fail(failure(errcode.DriverError, "the driver returned an image that is not a PNG"))
		}
	case "masked":
		data, _, err = e.sess.MaskedScreenshot(ctx, shotmask.Mask)
		if err != nil {
			return fail(err)
		}
	default:
		return fail(failure(errcode.PolicyDenied, "screenshots are off by privacy.screenshots policy"))
	}
	art, err := s.storeArtifact(e, data)
	if err != nil {
		return fail(err)
	}
	return art, nil
}

// ---- end_session ----

type endData struct {
	Closed   bool     `json:"closed"`
	Warnings []string `json:"warnings"`
}

func (s *Server) endSession(ctx context.Context, owner string, in *sessionInput) (any, *toolFailure) {
	e, already, err := s.reg.remove(in.SessionID, owner)
	if err != nil {
		return fail(err)
	}
	if already {
		return endData{Closed: true, Warnings: []string{"already closed"}}, nil
	}
	return endData{Closed: true, Warnings: s.closeEntry(ctx, e)}, nil
}

// closeEntry releases a removed session's journal, driver and lease and returns the close warnings.
func (s *Server) closeEntry(ctx context.Context, e *entry) []string {
	// Cleanup outlives a cancelled request but never the caller's own deadline (worker shutdown budgets).
	closeBudget := 30 * time.Second
	if d, ok := ctx.Deadline(); ok {
		closeBudget = min(closeBudget, time.Until(d))
	}
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeBudget)
	defer cancel()
	warnings := []string{}
	s.endJournal(e)
	if err := e.sess.Close(closeCtx); err != nil {
		s.log.Printf("session %s: close: %v", e.id, err)
		code := errcode.CodeOf(err)
		if code == "" {
			code = errcode.DriverError
		}
		warnings = append(warnings, "the driver reported an error while closing: "+string(code))
	}
	return warnings
}

// endGoneSession ends the session a failed tool call named when the failure says its device is gone, and
// tells the caller so in the failure's message.
func (s *Server) endGoneSession(ctx context.Context, owner string, raw []byte, tf *toolFailure) {
	if !errors.Is(tf.err, driver.ErrDeviceGone) {
		return
	}
	var in struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(raw, &in) != nil || in.SessionID == "" {
		return
	}
	e, already, err := s.reg.remove(in.SessionID, owner)
	if err != nil || already {
		return
	}
	s.closeEntry(ctx, e)
	if ee, ok := errcode.As(tf.err); ok {
		c := *ee
		c.Message += fmt.Sprintf(" Fahis ended session %s.", in.SessionID)
		tf.err = &c
	}
}

// waitAction is the wait request as the journal records it.
func waitAction(p assertion.Predicate, timeoutMs, pollMs, stableForMs *int) action.Action {
	a := action.Action{Op: action.OpWait, Predicate: &p, TimeoutMs: timeoutMs, PollMs: pollMs, StableForMs: stableForMs}
	if n, err := p.Normalize(); err == nil {
		a.Predicate = &n
	}
	if a.TimeoutMs == nil {
		d := int(assertion.DefaultWaitTimeout / time.Millisecond)
		a.TimeoutMs = &d
	}
	return a
}

// hintWaitErr appends the name hint to a wait timeout whose last check was a text mismatch on a nameful element.
// It also appends the check's scrubbed Detail on a new line to any wait timeout.
func hintWaitErr(err error, check assertion.Check, snap *snapshot.Snapshot, secrets []string) error {
	h := assertion.HintFor(check, snap) + detailLines(check, secrets)
	e, ok := errcode.As(err)
	if h == "" || !ok || e.Code != errcode.WaitTimeout {
		return err
	}
	c := *e
	c.Message += h
	return &c
}

// ---- get_docs ----

type docsInput struct {
	RequestID string `json:"requestId"` // accepted and ignored (SPEC §10.4)
	Topic     string `json:"topic"`
	Lang      string `json:"lang"`
}

func (s *Server) getDocs(_ context.Context, _ string, in *docsInput) (any, *toolFailure) {
	lang := in.Lang
	if lang == "" {
		lang = "en"
	}
	if s.cfg.Docs == nil {
		return fail(failure(errcode.UnavailableFeature, "docs are not available in this build"))
	}
	if in.Topic == "" {
		topics, err := docs.List(s.cfg.Docs, lang)
		if err != nil {
			return fail(err)
		}
		return map[string]any{"topics": topics}, nil
	}
	text, err := docs.Get(s.cfg.Docs, in.Topic, lang)
	if err != nil {
		return fail(err)
	}
	return map[string]any{"topic": in.Topic, "lang": lang, "text": docs.Body(text)}, nil
}

// busyNextStep adds the next step to a SESSION_BUSY error when this server holds sessions of the caller: the lease
// may be one of them. The code and outcome stay.
func (s *Server) busyNextStep(err error, owner string) error {
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.SessionBusy {
		return err
	}
	ids := s.reg.ids(owner)
	if len(ids) == 0 {
		return err
	}
	c := *e
	c.Message += "; if it is a session of this server, call end_session with one of: " + strings.Join(ids, ", ")
	return &c
}
