// Package ecr reads, validates and hashes Explore-Compile-Replay traces (schema ecr.trace/0,
// https://github.com/pierridotite/explore-compile-replay) for the mobile vocabulary.
package ecr

import "encoding/json"

// SchemaV0 is the only trace schema this package reads.
const SchemaV0 = "ecr.trace/0"

// Trace is a decoded ecr.trace/0 trace. Optional strings are pointers: ECR's hash tells an absent key from an
// empty string.
type Trace struct {
	File       string // the file the trace was read from, for messages; not part of the trace or its hash
	Schema     string
	ID         string
	Adapter    Adapter
	Persona    Persona
	Params     []Param
	Invariants []Oracle
	Steps      []Step
	Evidence   json.RawMessage // a JSON object as written; nil when absent
	Provenance Provenance
}

// Adapter names the adapter a trace was written for.
type Adapter struct {
	ID      string
	Version *string
}

// Persona is who explored and what they tried to do.
type Persona struct {
	ID      string
	Profile string
	Goal    string
	Locale  *string
	Context json.RawMessage // a JSON object as written; nil when absent
}

// Param is a value supplied at replay time.
type Param struct {
	Name        string
	Secret      bool
	Description *string
}

// Step is one action and the oracles that must hold right after it.
type Step struct {
	ID          string
	Intent      *string
	Action      Action
	Checkpoints []Oracle
	Evidence    json.RawMessage // a JSON object as written; nil when absent
}

// Oracle is a deterministic check. Observed is "held" or "failed" when present.
type Oracle struct {
	ID       string
	Check    Check
	Observed *string
}

// Provenance records how the trace was produced.
type Provenance struct {
	ExploredAt string
	Agent      *string
	Model      *string
}

// Action is one entry of the mobile action vocabulary. Raw is the JSON as written (used for hashing).
type Action struct {
	Kind       string          `json:"kind"`
	AppID      string          `json:"appId,omitempty"`
	ClearState *bool           `json:"clearState,omitempty"`
	Target     *Target         `json:"target,omitempty"`
	At         *string         `json:"at,omitempty"`
	Text       *Text           `json:"text,omitempty"`
	Characters *int            `json:"characters,omitempty"`
	Key        string          `json:"key,omitempty"`
	Direction  string          `json:"direction,omitempty"`
	From       *string         `json:"from,omitempty"`
	To         *string         `json:"to,omitempty"`
	Raw        json.RawMessage `json:"-"`
}

// Check is one entry of the mobile oracle vocabulary (visible, notVisible). Raw is the JSON as written.
type Check struct {
	Kind   string          `json:"kind"`
	Target *Target         `json:"target,omitempty"`
	Raw    json.RawMessage `json:"-"`
}

// Target is exactly one of {ID[,Index]}, {Text[,Index]}, {Point}.
type Target struct {
	Text  *Text  `json:"text,omitempty"`
	ID    string `json:"id,omitempty"`
	Index *int   `json:"index,omitempty"`
	Point string `json:"point,omitempty"`
}

// Text is a literal string or the name of a parameter supplied at replay time. In JSON it is a string or
// {"param": NAME}.
type Text struct {
	Value string
	Param string
}

// IsParam reports whether the text is a parameter reference.
func (t Text) IsParam() bool { return t.Param != "" }

// MarshalJSON writes a literal as a string and a reference as {"param": NAME}.
func (t Text) MarshalJSON() ([]byte, error) {
	if t.Param != "" {
		return json.Marshal(map[string]string{"param": t.Param})
	}
	return json.Marshal(t.Value)
}
