package healer

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// PatchSchemaVersion is the only Patch schema version.
const PatchSchemaVersion = 1

// MaxPatchBytes bounds a patch file.
const MaxPatchBytes = 1 << 20

const (
	maxProposals     = 500
	maxStepIDBytes   = 128
	maxEvidenceItems = 10
	maxEvidenceBytes = 200
)

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Patch is the repair patch of SPEC §12.4 (patch.v1). It can only replace a step's target selector.
type Patch struct {
	SchemaVersion int        `json:"schemaVersion"` // 1
	SourcePath    string     `json:"sourcePath"`    // slash-separated, relative to the working directory
	SourceSha256  string     `json:"sourceSha256"`  // 64 lowercase hex
	Proposals     []Proposal `json:"proposals"`
}

// Proposal is one candidate replacement of one step's target selector.
type Proposal struct {
	StepID      string            `json:"stepId"`
	OldSelector selector.Selector `json:"oldSelector"`
	NewSelector selector.Selector `json:"newSelector"`
	Score       float64           `json:"score"`
	Confidence  Confidence        `json:"confidence"` // "high" | "low"
	Evidence    []string          `json:"evidence"`   // never nil
}

// DecodePatch reads a patch strictly (unknown, duplicate and case-confusable members are rejected) and validates it.
func DecodePatch(data []byte) (*Patch, error) {
	var p Patch
	if err := strictjson.Decode(data, &p, strictjson.Options{MaxBytes: MaxPatchBytes}); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "patch", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks every patch.v1 rule.
func (p *Patch) Validate() error {
	bad := func(format string, args ...any) error {
		return errcode.New(errcode.InvalidInput, "patch: "+fmt.Sprintf(format, args...))
	}
	if p.SchemaVersion != PatchSchemaVersion {
		return bad("schemaVersion %d, want %d", p.SchemaVersion, PatchSchemaVersion)
	}
	sp := p.SourcePath
	switch {
	case sp == "":
		return bad("sourcePath is required")
	case filepath.IsAbs(sp) || strings.HasPrefix(sp, "/") || (len(sp) >= 2 && sp[1] == ':'):
		return bad("sourcePath must be relative")
	case strings.Contains(sp, `\`):
		return bad("sourcePath must use slashes")
	case path.Clean(sp) != sp:
		return bad("sourcePath must be a clean path")
	case !strings.HasSuffix(sp, ".fahis.yaml") && !strings.HasSuffix(sp, ".fahis.yml"):
		return bad("sourcePath must end in .fahis.yaml or .fahis.yml")
	}
	for _, seg := range strings.Split(sp, "/") {
		if seg == ".." {
			return bad("sourcePath must not leave the working directory")
		}
	}
	if !sha256Pattern.MatchString(p.SourceSha256) {
		return bad("sourceSha256 must be 64 lowercase hex digits")
	}
	if n := len(p.Proposals); n < 1 || n > maxProposals {
		return bad("proposals must hold 1..%d items (got %d)", maxProposals, n)
	}
	for i, pr := range p.Proposals {
		if n := len(pr.StepID); n < 1 || n > maxStepIDBytes {
			return bad("proposal %d: stepId must be 1..%d bytes", i+1, maxStepIDBytes)
		}
		if err := pr.OldSelector.Validate(); err != nil {
			return bad("proposal %d: oldSelector: %s", i+1, errMessage(err))
		}
		if err := pr.NewSelector.Validate(); err != nil {
			return bad("proposal %d: newSelector: %s", i+1, errMessage(err))
		}
		if !(pr.Score >= 0 && pr.Score <= 1) {
			return bad("proposal %d: score must be within 0..1", i+1)
		}
		if pr.Confidence != High && pr.Confidence != Low {
			return bad("proposal %d: confidence must be high or low", i+1)
		}
		if pr.Evidence == nil {
			return bad("proposal %d: evidence is required", i+1)
		}
		if len(pr.Evidence) > maxEvidenceItems {
			return bad("proposal %d: at most %d evidence items", i+1, maxEvidenceItems)
		}
		for _, e := range pr.Evidence {
			if len(e) > maxEvidenceBytes {
				return bad("proposal %d: evidence item longer than %d bytes", i+1, maxEvidenceBytes)
			}
		}
	}
	return nil
}

// Encode renders the patch as indented JSON with a trailing newline.
func (p *Patch) Encode() ([]byte, error) {
	for i := range p.Proposals {
		if p.Proposals[i].Evidence == nil {
			p.Proposals[i].Evidence = []string{}
		}
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot encode the patch", err)
	}
	return append(b, '\n'), nil
}

func errMessage(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}
