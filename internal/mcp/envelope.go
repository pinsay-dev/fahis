package mcp

import (
	"bytes"
	"encoding/json"
	"errors"

	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// errBody is the SPEC §10.2 failure envelope's error member.
type errBody struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Retryable      bool   `json:"retryable"`
	Outcome        string `json:"outcome"`
	SnapshotID     string `json:"snapshotId,omitempty"`
	FailedIndex    *int   `json:"failedIndex,omitempty"`
	CompletedCount *int   `json:"completedCount,omitempty"`
}

type okEnvelope struct {
	OK   bool `json:"ok"`
	Data any  `json:"data"`
}

type failEnvelope struct {
	OK    bool    `json:"ok"`
	Error errBody `json:"error"`
}

// toolFailure is a tool-level failure carrying what the failure envelope needs besides the error itself.
type toolFailure struct {
	err        error
	snapshotID string
	// started reports that a device call may have started when err is not an errcode error.
	started bool
	// failedIndex and completedCount are the batch failure members (SPEC §10.2, §10.4).
	failedIndex    *int
	completedCount *int
}

// crashedResult is the envelope of a failure that carries driver.ErrAppCrashed, for a caller in this process
// (CallToolCrash): the envelope has no cause, and its message may have had a secret masked. As JSON it is the envelope.
type crashedResult struct{ json.RawMessage }

func compactJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func resultOf(envelope any, isError bool) *gomcp.CallToolResult {
	b, err := compactJSON(envelope)
	if err != nil {
		// Unreachable for the envelope types of this package; fail closed with a fixed envelope.
		b = []byte(`{"ok":false,"error":{"code":"DRIVER_ERROR","message":"result could not be encoded","retryable":false,"outcome":"unknown"}}`)
		isError = true
	}
	return &gomcp.CallToolResult{
		Content:           []gomcp.Content{gomcp.NewTextContent(string(b))},
		StructuredContent: json.RawMessage(b),
		IsError:           isError,
	}
}

// okResult builds the success result: structuredContent is the envelope, one text block carries the same JSON.
func okResult(data any) *gomcp.CallToolResult {
	return resultOf(okEnvelope{OK: true, Data: data}, false)
}

// failResult builds the failure result from any error. Messages come from errcode errors only; other errors
// become DRIVER_ERROR with a fixed message so no device or file text leaks.
func failResult(f toolFailure) *gomcp.CallToolResult {
	body := errBody{SnapshotID: f.snapshotID}
	if e, ok := errcode.As(f.err); ok {
		body.Code = string(e.Code)
		body.Message = e.Message
		body.Outcome = string(e.Outcome)
		if body.Outcome == "" {
			body.Outcome = string(errcode.NotStarted)
		}
	} else {
		body.Code = string(errcode.DriverError)
		body.Message = "driver call failed"
		body.Outcome = string(errcode.NotStarted)
		if f.started {
			body.Outcome = string(errcode.Unknown)
		}
	}
	body.FailedIndex, body.CompletedCount = f.failedIndex, f.completedCount
	body.Retryable = body.Outcome == string(errcode.NotStarted) && errcode.Retryable(errcode.Code(body.Code))
	res := resultOf(failEnvelope{OK: false, Error: body}, true)
	if raw, ok := res.StructuredContent.(json.RawMessage); ok && body.Code == string(errcode.PreconditionFailed) && errors.Is(f.err, driver.ErrAppCrashed) {
		res.StructuredContent = crashedResult{raw}
	}
	return res
}

func failure(code errcode.Code, msg string) *errcode.Error { return errcode.New(code, msg) }
