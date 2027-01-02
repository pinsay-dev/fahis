package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	// maxDedupRecords is the number of request records one server keeps (SPEC §10.4).
	maxDedupRecords = 10000
	// dedupRetention is how long a record outlives its session (or, for a request without one, its result).
	dedupRetention = 10 * time.Minute
)

// dedupTools are the tools whose requests carry a requestId and are never repeated (SPEC §10.4).
var dedupTools = map[string]bool{"start_session": true, "execute_batch": true, "press_dpad": true, "save_test": true}

type dedupKey struct{ client, session, tool, requestID string }

const (
	inProgress = iota
	done
)

type dedupRecord struct {
	hash    [32]byte
	state   int
	result  *gomcp.CallToolResult
	expires time.Time // zero while bound to a live session
	bound   string    // session whose end (plus retention) ends the record; "" when time-only
}

type dedupStore struct {
	now  func() time.Time
	cap  int
	fail func(toolFailure) *gomcp.CallToolResult // builds the results of refused requests

	mu      sync.Mutex
	records map[dedupKey]*dedupRecord
}

func newDedupStore(now func() time.Time, fail func(toolFailure) *gomcp.CallToolResult) *dedupStore {
	return &dedupStore{now: now, cap: maxDedupRecords, fail: fail, records: map[dedupKey]*dedupRecord{}}
}

// canonicalHash is the sha256 of the arguments without requestId as canonical JSON: sorted keys, no spaces,
// numbers kept as written.
func canonicalHash(raw []byte) ([32]byte, string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		return [32]byte{}, "", err
	}
	id, _ := v["requestId"].(string)
	delete(v, "requestId")
	b, err := json.Marshal(v) // map keys are sorted
	if err != nil {
		return [32]byte{}, "", err
	}
	return sha256.Sum256(b), id, nil
}

// begin registers a request. It returns nil when the caller must dispatch (the record is now in progress), or
// the result to return instead: the stored one, SESSION_BUSY, REQUEST_ID_CONFLICT or RESOURCE_LIMIT.
func (d *dedupStore) begin(reg *registry, k dedupKey, hash [32]byte) *gomcp.CallToolResult {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pruneLocked(reg)
	if r, ok := d.records[k]; ok {
		switch {
		case r.hash != hash:
			return d.fail(toolFailure{err: failure(errcode.RequestIDConflict, "request "+k.requestID+" was already used with a different payload")})
		case r.state == inProgress:
			return d.fail(toolFailure{err: failure(errcode.SessionBusy, "request "+k.requestID+" is in progress")})
		}
		return r.result
	}
	if len(d.records) >= d.cap {
		return d.fail(toolFailure{err: failure(errcode.ResourceLimit, "too many retained requests")})
	}
	d.records[k] = &dedupRecord{hash: hash, state: inProgress}
	return nil
}

// finish stores the result of a dispatched request. A result that never reached the device and that a caller
// may simply send again (busy, limit, unknown session) leaves no record.
func (d *dedupStore) finish(reg *registry, k dedupKey, res *gomcp.CallToolResult, bound string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, ok := d.records[k]
	if !ok {
		return
	}
	if resendable(res) {
		delete(d.records, k)
		return
	}
	r.state, r.result = done, res
	if bound != "" && reg.live(bound) {
		r.bound = bound
		return
	}
	r.expires = d.now().Add(dedupRetention)
}

// resendable reports a failure that is known not to have started and that is safe to repeat as it was sent.
func resendable(res *gomcp.CallToolResult) bool {
	if !res.IsError {
		return false
	}
	var env struct {
		Error errBody `json:"error"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	if json.Unmarshal(b, &env) != nil {
		return false
	}
	if env.Error.Outcome != string(errcode.NotStarted) {
		return false
	}
	return resendableCode(errcode.Code(env.Error.Code))
}

func resendableCode(c errcode.Code) bool {
	switch c {
	case errcode.SessionBusy, errcode.ResourceLimit, errcode.SessionNotFound:
		return true
	}
	return false
}

// pruneLocked drops records past their expiry. A record bound to a session lives while it is active and for
// ten minutes after it ends (the registry's tombstone).
func (d *dedupStore) pruneLocked(reg *registry) {
	now := d.now()
	for k, r := range d.records {
		if r.state != done {
			continue
		}
		if r.bound != "" {
			live, until := reg.lifetime(r.bound)
			if live {
				continue
			}
			r.bound = ""
			r.expires = until
		}
		if !now.Before(r.expires) {
			delete(d.records, k)
		}
	}
}

// abandon turns an in-progress record whose handler did not finish (a panic) into a stored unknown outcome.
func (d *dedupStore) abandon(reg *registry, k dedupKey) {
	res := failResult(toolFailure{err: failure(errcode.DriverError, "request ended unexpectedly").WithOutcome(errcode.Unknown)})
	d.finish(reg, k, res, "")
}

// dedupCall runs run once per (client, session, tool, requestId): repeats return the stored result.
func (s *Server) dedupCall(owner, name string, raw []byte, run func() *gomcp.CallToolResult) *gomcp.CallToolResult {
	hash, requestID, err := canonicalHash(raw)
	if err != nil || requestID == "" {
		return run()
	}
	var in struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(raw, &in)
	k := dedupKey{client: owner, session: in.SessionID, tool: name, requestID: requestID}
	if name == "start_session" {
		k.session = ""
	}
	if res := s.dedup.begin(s.reg, k, hash); res != nil {
		return res
	}
	finished := false
	defer func() {
		if !finished {
			s.dedup.abandon(s.reg, k)
		}
	}()
	res := run()
	finished = true
	bound := in.SessionID
	if name == "start_session" {
		bound = createdSession(res)
	}
	s.dedup.finish(s.reg, k, res, bound)
	return res
}

// createdSession returns the sessionId of a successful start_session result.
func createdSession(res *gomcp.CallToolResult) string {
	var env struct {
		Data struct {
			SessionID string `json:"sessionId"`
		} `json:"data"`
	}
	b, _ := json.Marshal(res.StructuredContent)
	_ = json.Unmarshal(b, &env)
	return env.Data.SessionID
}
