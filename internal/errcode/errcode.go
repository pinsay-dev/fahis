// Package errcode defines the Fahis error catalog (SPEC §10.5) and CLI exit codes (SPEC §7.3).
// Codes and their fields are machine values and stay in English.
package errcode

import (
	"errors"
	"fmt"
)

// Code is a stable machine error code.
type Code string

// Error codes from SPEC §10.5, plus UnavailableFeature for later-phase commands (SPEC §7.1) and
// PrerequisiteMissing for the §7.3 "missing prerequisite" class (a host tool, SDK, device or helper is absent).
const (
	InvalidInput                 Code = "INVALID_INPUT"
	PolicyDenied                 Code = "POLICY_DENIED"
	UnsupportedCapability        Code = "UNSUPPORTED_CAPABILITY"
	SessionNotFound              Code = "SESSION_NOT_FOUND"
	SessionBusy                  Code = "SESSION_BUSY"
	StaleReference               Code = "STALE_REFERENCE"
	ElementNotFound              Code = "ELEMENT_NOT_FOUND"
	AmbiguousSelector            Code = "AMBIGUOUS_SELECTOR"
	PreconditionFailed           Code = "PRECONDITION_FAILED"
	AssertionFailed              Code = "ASSERTION_FAILED"
	WaitTimeout                  Code = "WAIT_TIMEOUT"
	ActionTimeout                Code = "ACTION_TIMEOUT"
	UncertainOutcome             Code = "UNCERTAIN_OUTCOME"
	InputVerificationUnavailable Code = "INPUT_VERIFICATION_UNAVAILABLE"
	BaselineNotFound             Code = "BASELINE_NOT_FOUND"
	RequestIDConflict            Code = "REQUEST_ID_CONFLICT"
	ResourceLimit                Code = "RESOURCE_LIMIT"
	DriverError                  Code = "DRIVER_ERROR"
	WorkerError                  Code = "WORKER_ERROR"
	UnavailableFeature           Code = "UNAVAILABLE_FEATURE"
	PrerequisiteMissing          Code = "PREREQUISITE_MISSING"
)

// Exit codes from SPEC §7.3.
const (
	ExitOK             = 0
	ExitTestFailure    = 1
	ExitInvalidInput   = 2
	ExitPrerequisite   = 3
	ExitInfrastructure = 4
	ExitSecurity       = 5
	ExitCancelled      = 130
)

type entry struct {
	retryable bool
	exit      int
}

var catalog = map[Code]entry{
	InvalidInput:                 {false, ExitInvalidInput},
	PolicyDenied:                 {false, ExitSecurity},
	UnsupportedCapability:        {false, ExitPrerequisite},
	SessionNotFound:              {false, ExitInfrastructure},
	SessionBusy:                  {true, ExitInfrastructure},
	StaleReference:               {false, ExitTestFailure},
	ElementNotFound:              {false, ExitTestFailure},
	AmbiguousSelector:            {false, ExitTestFailure},
	PreconditionFailed:           {false, ExitTestFailure},
	AssertionFailed:              {false, ExitTestFailure},
	WaitTimeout:                  {false, ExitTestFailure},
	ActionTimeout:                {false, ExitInfrastructure},
	UncertainOutcome:             {false, ExitInfrastructure},
	InputVerificationUnavailable: {false, ExitTestFailure},
	BaselineNotFound:             {false, ExitTestFailure},
	RequestIDConflict:            {false, ExitInvalidInput},
	ResourceLimit:                {true, ExitInfrastructure},
	DriverError:                  {false, ExitInfrastructure},
	WorkerError:                  {false, ExitInfrastructure},
	UnavailableFeature:           {false, ExitPrerequisite},
	PrerequisiteMissing:          {false, ExitPrerequisite},
}

// All returns every code in catalog order (stable, for tests and message catalogs).
func All() []Code {
	return []Code{
		InvalidInput, PolicyDenied, UnsupportedCapability, SessionNotFound, SessionBusy,
		StaleReference, ElementNotFound, AmbiguousSelector, PreconditionFailed, AssertionFailed,
		WaitTimeout, ActionTimeout, UncertainOutcome, InputVerificationUnavailable, BaselineNotFound,
		RequestIDConflict, ResourceLimit, DriverError, WorkerError, UnavailableFeature, PrerequisiteMissing,
	}
}

// Retryable reports whether a caller may retry an operation known not to have started.
// It never authorizes repeating an uncertain mutation.
func Retryable(c Code) bool { return catalog[c].retryable }

// ExitCode maps a code to its CLI exit code. Unknown codes map to infrastructure failure.
func ExitCode(c Code) int {
	if e, ok := catalog[c]; ok {
		return e.exit
	}
	return ExitInfrastructure
}

// Outcome states whether a mutation started.
type Outcome string

// Outcomes from SPEC §10.2.
const (
	NotStarted Outcome = "not_started"
	Failed     Outcome = "failed"
	Unknown    Outcome = "unknown"
)

// Error is a Fahis error with a catalog code.
type Error struct {
	Code    Code
	Message string
	Outcome Outcome
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Cause }

// New returns an error whose outcome defaults by code: unknown for UNCERTAIN_OUTCOME, not_started otherwise.
func New(c Code, msg string) *Error {
	o := NotStarted
	if c == UncertainOutcome {
		o = Unknown
	}
	return &Error{Code: c, Message: msg, Outcome: o}
}

// Wrap is New with a cause.
func Wrap(c Code, msg string, cause error) *Error {
	e := New(c, msg)
	e.Cause = cause
	return e
}

// WithOutcome returns a copy of e with the given outcome.
func (e *Error) WithOutcome(o Outcome) *Error {
	c := *e
	c.Outcome = o
	return &c
}

// As returns the first *Error in err's chain.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// CodeOf returns err's code, or DriverError for a non-nil error without one, or "" for nil.
func CodeOf(err error) Code {
	if err == nil {
		return ""
	}
	if e, ok := As(err); ok {
		return e.Code
	}
	return DriverError
}

// Aggregate combines exit codes with SPEC §7.3 precedence:
// cancellation, security, invalid input, infrastructure, prerequisites, test failure, success.
func Aggregate(codes []int) int {
	order := []int{ExitCancelled, ExitSecurity, ExitInvalidInput, ExitInfrastructure, ExitPrerequisite, ExitTestFailure}
	seen := map[int]bool{}
	for _, c := range codes {
		seen[c] = true
	}
	for _, c := range order {
		if seen[c] {
			return c
		}
	}
	return ExitOK
}
