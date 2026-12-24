package worker

import (
	"encoding/json"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// ProtocolVersion is the worker protocol version Info reports.
const ProtocolVersion = 1

// Protocol timing and size constants (SPEC §14, PLAN-P4 P4-8, P4-9, P4-10).
const (
	HeartbeatInterval = 15 * time.Second
	LeaseTTL          = 60 * time.Second
	ClockSkew         = 5 * time.Second
	MaxJSONBody       = 1 << 20
)

// TargetRef names the device and application a session is for.
type TargetRef struct {
	Platform string `json:"platform"`
	Device   string `json:"device"`
	App      string `json:"app"`
}

// CreateRequest is the body of POST /v1/sessions.
type CreateRequest struct {
	RequestID string    `json:"requestId"`
	Target    TargetRef `json:"target"`
	Headed    bool      `json:"headed"`
	Launch    *bool     `json:"launch,omitempty"`
	Deadline  string    `json:"deadline"`
}

// Command is one shared typed operation.
type Command struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// CommandRequest is the body of POST /v1/sessions/{id}/commands.
type CommandRequest struct {
	RequestID string  `json:"requestId"`
	Deadline  string  `json:"deadline"`
	Command   Command `json:"command"`
}

// Info is the data of GET /v1/info.
type Info struct {
	Protocol         int      `json:"protocol"`
	Version          string   `json:"version"`
	Commit           string   `json:"commit"`
	OS               string   `json:"os"`
	Arch             string   `json:"arch"`
	Platforms        []string `json:"platforms"`
	Operations       []string `json:"operations"`
	MaxSessions      int      `json:"maxSessions"`
	HeartbeatMs      int64    `json:"heartbeatMs"`
	LeaseMs          int64    `json:"leaseMs"`
	MaxDeadlineMs    int64    `json:"maxDeadlineMs"`
	MaxArtifactBytes int64    `json:"maxArtifactBytes"`
	Screenshots      string   `json:"screenshots"`
	Time             string   `json:"time"`
}

// DeviceState is one policy device and whether the worker can see it (available, unavailable or unknown).
type DeviceState struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	State    string `json:"state"`
}

// Devices is the data of GET /v1/devices.
type Devices struct {
	Devices []DeviceState `json:"devices"`
}

// Heartbeat is the data of POST /v1/sessions/{id}/heartbeat.
type Heartbeat struct {
	ExpiresInMs int64 `json:"expiresInMs"`
}

// Upload is the data of PUT /v1/artifacts/{sha256}.
type Upload struct {
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	AppID    string `json:"appId"`
	Platform string `json:"platform"`
}

// Envelope is the §10.2 envelope as the client reads it.
type Envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error *EnvelopeError  `json:"error,omitempty"`

	appCrashed bool // the answer carried crashHeader
}

// EnvelopeError is the failure member of an Envelope.
type EnvelopeError struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Retryable      bool   `json:"retryable"`
	Outcome        string `json:"outcome"`
	SnapshotID     string `json:"snapshotId,omitempty"`
	FailedIndex    *int   `json:"failedIndex,omitempty"`
	CompletedCount *int   `json:"completedCount,omitempty"`
}

// StatusFor maps an error code to its HTTP status (PLAN-P4 P4-10). An empty code (success) is 200 and so is
// any code the table does not list: a test or tool failure is not a transport failure.
func StatusFor(code string) int {
	switch code {
	case "":
		return 200
	case string(errcode.InvalidInput):
		return 400
	case string(errcode.PolicyDenied):
		return 403
	case string(errcode.SessionNotFound):
		return 404
	case string(errcode.ActionTimeout):
		return 408
	case string(errcode.RequestIDConflict), string(errcode.SessionBusy):
		return 409
	case string(errcode.ResourceLimit):
		return 429
	}
	return 200
}
