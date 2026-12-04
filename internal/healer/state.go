// Package healer ranks repair candidates for a locator failure (SPEC §12.5). It only proposes: it never
// accepts a candidate, never changes a run's outcome and never talks to a device.
package healer

import (
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// StateSchemaVersion is the only State schema version.
const StateSchemaVersion = 1

// maxStateBytes bounds a persisted State.
const maxStateBytes = 16 << 20

// State is the redacted screen a locator failure left behind. The runner records it (T49) as
// <run dir>/healing/<n>.json; `heal propose` ranks candidates from it, never from a live device.
type State struct {
	SchemaVersion int             `json:"schemaVersion"` // 1
	StepID        string          `json:"stepId"`
	ErrorCode     string          `json:"errorCode"` // ELEMENT_NOT_FOUND or AMBIGUOUS_SELECTOR
	Platform      driver.Platform `json:"platform"`
	AppID         string          `json:"appId"`
	Context       string          `json:"context"`
	Viewport      driver.Viewport `json:"viewport"`
	CapturedAt    time.Time       `json:"capturedAt"`
	Elements      []StateElement  `json:"elements"` // never nil; snapshot order
}

// StateElement keeps what scoring needs. Name/Text are the full values and are "" for sensitive elements;
// ResourceID/AccessibilityID are "" when the distiller redacted an ID (IDRedacted). ShortName is the distilled
// (truncated) name when it differs from Name: ancestor labels use it, exactly as the compiler recorded them.
type StateElement struct {
	Key             string        `json:"key"`
	Role            string        `json:"role"`
	Name            string        `json:"name,omitempty"`
	ShortName       string        `json:"shortName,omitempty"`
	Text            string        `json:"text,omitempty"`
	ResourceID      string        `json:"resourceId,omitempty"`
	AccessibilityID string        `json:"accessibilityId,omitempty"`
	IDRedacted      bool          `json:"idRedacted,omitempty"`
	Sensitive       bool          `json:"sensitive,omitempty"`
	Visible         bool          `json:"visible"`
	Enabled         bool          `json:"enabled"`
	Bounds          driver.Bounds `json:"bounds"`
	ParentIndex     int           `json:"parentIndex"` // -1 = none
}

// StateFrom copies a redacted snapshot (session.Observe output) into a State. Name/Text use FullName/FullText
// when set; sensitive elements get Name/Text ""; IDRedacted elements get both IDs "".
func StateFrom(snap *snapshot.Snapshot, stepID, errorCode string) *State {
	st := &State{
		SchemaVersion: StateSchemaVersion,
		StepID:        stepID,
		ErrorCode:     errorCode,
		Platform:      snap.Platform,
		AppID:         snap.AppID,
		Context:       snap.Context,
		Viewport:      snap.Viewport,
		CapturedAt:    snap.CapturedAt,
		Elements:      make([]StateElement, 0, len(snap.Elements)),
	}
	for _, el := range snap.Elements {
		se := StateElement{
			Key:         el.Key,
			Role:        string(el.Role),
			IDRedacted:  el.IDRedacted,
			Sensitive:   el.Sensitive,
			Visible:     el.Visible,
			Enabled:     el.Enabled,
			Bounds:      el.Bounds,
			ParentIndex: el.ParentIndex,
		}
		if !el.Sensitive {
			se.Name = fullOr(el.FullName, el.Name)
			se.Text = fullOr(el.FullText, el.Text)
			if el.Name != se.Name {
				se.ShortName = el.Name
			}
		}
		if !el.IDRedacted {
			se.ResourceID, se.AccessibilityID = el.ResourceID, el.AccessibilityID
		}
		st.Elements = append(st.Elements, se)
	}
	return st
}

func fullOr(full, short string) string {
	if full != "" {
		return full
	}
	return short
}

// DecodeState reads a State strictly (strictjson, MaxBytes 16 MiB, unknown members rejected);
// SchemaVersion must be 1, every ParentIndex in -1..len-1 and < its own index, else INVALID_INPUT.
func DecodeState(data []byte) (*State, error) {
	var st State
	if err := strictjson.Decode(data, &st, strictjson.Options{MaxBytes: maxStateBytes}); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "healing state", err)
	}
	if st.SchemaVersion != StateSchemaVersion {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("healing state: schemaVersion %d, want %d", st.SchemaVersion, StateSchemaVersion))
	}
	if st.Elements == nil {
		st.Elements = []StateElement{}
	}
	for i, el := range st.Elements {
		if el.ParentIndex < -1 || el.ParentIndex >= i {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("healing state: element %d has parentIndex %d", i, el.ParentIndex))
		}
	}
	return &st, nil
}

// DistillerElements converts the state to distiller elements (Ref "", Key, Role, Name, Text, IDs, Bounds,
// Visible, Enabled, Sensitive, IDRedacted, ParentIndex, FullName/FullText = Name/Text) so selector.Find works on
// it. Name is ShortName when set (the distilled value), FullName the full one.
func (s *State) DistillerElements() []distiller.Element {
	out := make([]distiller.Element, len(s.Elements))
	for i, el := range s.Elements {
		name := el.Name
		if el.ShortName != "" {
			name = el.ShortName
		}
		out[i] = distiller.Element{
			Key:             el.Key,
			Role:            distiller.Role(el.Role),
			Name:            name,
			Text:            el.Text,
			ResourceID:      el.ResourceID,
			AccessibilityID: el.AccessibilityID,
			Bounds:          el.Bounds,
			Visible:         el.Visible,
			Enabled:         el.Enabled,
			Sensitive:       el.Sensitive,
			IDRedacted:      el.IDRedacted,
			ParentIndex:     el.ParentIndex,
			FullName:        el.Name,
			FullText:        el.Text,
		}
	}
	return out
}
