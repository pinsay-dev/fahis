package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// SidecarSchemaVersion is the schemaVersion of a baseline sidecar.
const SidecarSchemaVersion = 1

const (
	maxBaselinePNG     = 32 << 20
	maxBaselineSidecar = 64 << 10
)

// SidecarViewport is the viewport the baseline was captured in.
type SidecarViewport struct {
	Width    int     `json:"width"` // viewport of the whole screen (snapshot Viewport), not the crop
	Height   int     `json:"height"`
	Scale    float64 `json:"scale"`    // screenshot px per viewport px, rounded to 4 decimals
	Rotation int     `json:"rotation"` // 0, 90, 180, 270
}

// SidecarApp identifies the app build a baseline was captured from.
type SidecarApp struct {
	ID    string `json:"id"`
	Build string `json:"build"` // "" when the driver does not report it
}

// Sidecar is <baseline>.json (SPEC §11.5).
type Sidecar struct {
	SchemaVersion    int             `json:"schemaVersion"`
	PNGSHA256        string          `json:"pngSha256"`
	Platform         string          `json:"platform"`
	OS               string          `json:"os"` // "" when unknown
	Viewport         SidecarViewport `json:"viewport"`
	Locale           string          `json:"locale"`
	LayoutDirection  string          `json:"layoutDirection"`
	App              SidecarApp      `json:"app"`
	ScreenshotPolicy string          `json:"screenshotPolicy"` // "masked" | "explicit"
}

// Compatible returns nil when capture c may be compared with baseline b, else an error naming the first differing
// field as "<field>: baseline <b>, capture <c>". Must be equal: Platform, Viewport.Width, Viewport.Height,
// Viewport.Rotation, Viewport.Scale (|diff| <= 0.0001), Locale, LayoutDirection, App.ID, ScreenshotPolicy; then OS
// and App.Build, compared only when both are non-empty.
func (b Sidecar) Compatible(c Sidecar) error {
	diff := func(field string, bv, cv any) error {
		return fmt.Errorf("%s: baseline %v, capture %v", field, bv, cv)
	}
	switch {
	case b.Platform != c.Platform:
		return diff("platform", b.Platform, c.Platform)
	case b.Viewport.Width != c.Viewport.Width:
		return diff("viewport.width", b.Viewport.Width, c.Viewport.Width)
	case b.Viewport.Height != c.Viewport.Height:
		return diff("viewport.height", b.Viewport.Height, c.Viewport.Height)
	case b.Viewport.Rotation != c.Viewport.Rotation:
		return diff("viewport.rotation", b.Viewport.Rotation, c.Viewport.Rotation)
	case math.Abs(b.Viewport.Scale-c.Viewport.Scale) > 0.0001:
		return diff("viewport.scale", b.Viewport.Scale, c.Viewport.Scale)
	case b.Locale != c.Locale:
		return diff("locale", b.Locale, c.Locale)
	case b.LayoutDirection != c.LayoutDirection:
		return diff("layoutDirection", b.LayoutDirection, c.LayoutDirection)
	case b.App.ID != c.App.ID:
		return diff("app.id", b.App.ID, c.App.ID)
	case b.ScreenshotPolicy != c.ScreenshotPolicy:
		return diff("screenshotPolicy", b.ScreenshotPolicy, c.ScreenshotPolicy)
	case b.OS != "" && c.OS != "" && b.OS != c.OS:
		return diff("os", b.OS, c.OS)
	case b.App.Build != "" && c.App.Build != "" && b.App.Build != c.App.Build:
		return diff("app.build", b.App.Build, c.App.Build)
	}
	return nil
}

// SidecarRel maps "dir/name.png" to "dir/name.json".
func SidecarRel(pngRel string) string { return strings.TrimSuffix(pngRel, ".png") + ".json" }

// ValidBaselineRel checks that rel follows Confine's lexical rules and ends in ".png"; else INVALID_INPUT.
func ValidBaselineRel(rel string) error {
	bad := func(why string) error {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("baseline path %q is not allowed: %s", rel, why))
	}
	switch {
	case rel == "":
		return bad("empty")
	case len(rel) > 256:
		return bad("too long")
	case filepath.IsAbs(rel) || strings.HasPrefix(rel, "/"):
		return bad("absolute")
	case filepath.VolumeName(rel) != "":
		return bad("volume name")
	case strings.ContainsRune(rel, '\\'):
		return bad("backslash")
	case strings.ContainsRune(rel, 0):
		return bad("NUL")
	case !strings.HasSuffix(rel, ".png"):
		return bad("must end in .png")
	}
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case "":
			return bad("empty segment")
		case ".", "..":
			return bad("dot segment")
		}
	}
	if strings.TrimSuffix(rel, ".png") == "" || strings.HasSuffix(strings.TrimSuffix(rel, ".png"), "/") {
		return bad("empty name")
	}
	return nil
}

func notFound(rel string) error {
	return errcode.New(errcode.BaselineNotFound, fmt.Sprintf("baseline %s not found", rel))
}

func readLimited(path string, max int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, os.ErrNotExist
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("too large")
	}
	return data, nil
}

// LoadBaseline reads <baselinesDir>/<rel> (max 32 MiB) and its sidecar (max 64 KiB, strict JSON). A missing PNG
// or sidecar is BASELINE_NOT_FOUND "baseline <rel> not found"; a sidecar that is invalid, has another
// schemaVersion or whose PNGSHA256 differs from the PNG is BASELINE_NOT_FOUND "baseline <rel> sidecar does not
// match its PNG". Paths go through Confine (symlink escapes are INVALID_INPUT).
func LoadBaseline(baselinesDir, rel string) (pngData []byte, sc Sidecar, err error) {
	if err := ValidBaselineRel(rel); err != nil {
		return nil, Sidecar{}, err
	}
	if _, serr := os.Stat(baselinesDir); serr != nil {
		return nil, Sidecar{}, notFound(rel)
	}
	pngPath, err := Confine(baselinesDir, rel)
	if err != nil {
		return nil, Sidecar{}, err
	}
	scPath, err := Confine(baselinesDir, SidecarRel(rel))
	if err != nil {
		return nil, Sidecar{}, err
	}
	pngData, err = readLimited(pngPath, maxBaselinePNG)
	if err != nil {
		return nil, Sidecar{}, notFound(rel)
	}
	raw, err := readLimited(scPath, maxBaselineSidecar)
	if err != nil {
		return nil, Sidecar{}, notFound(rel)
	}
	mismatch := errcode.New(errcode.BaselineNotFound, fmt.Sprintf("baseline %s sidecar does not match its PNG", rel))
	if err := strictjson.Decode(raw, &sc, strictjson.Options{MaxBytes: maxBaselineSidecar}); err != nil {
		return nil, Sidecar{}, mismatch
	}
	sum := sha256.Sum256(pngData)
	if sc.SchemaVersion != SidecarSchemaVersion || sc.PNGSHA256 != hex.EncodeToString(sum[:]) {
		return nil, Sidecar{}, mismatch
	}
	return pngData, sc, nil
}

// WriteCandidate writes <runsDir>/<runID>/<candDir>/<rel> (the crop PNG) and its sidecar
// <runsDir>/<runID>/<candDir>/<SidecarRel(rel)> (indented JSON + "\n"), exclusively, through a handle on the
// configured runs directory: runID is a relative component below that root, so a <runID> (or any deeper
// component) that is a symlink leaving runsDir is refused, never followed (SPEC §17.4). It returns the PNG path
// relative to the run directory (slash), its sha256 and its size.
func WriteCandidate(runsDir, runID, candDir, rel string, pngData []byte, sc Sidecar) (relPath, sha string, size int64, err error) {
	if err := ValidBaselineRel(rel); err != nil {
		return "", "", 0, err
	}
	if runID == "" || strings.ContainsAny(runID, "/\\") || runID == "." || runID == ".." {
		return "", "", 0, errcode.New(errcode.InvalidInput, fmt.Sprintf("run id %q is not allowed", runID))
	}
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		return "", "", 0, errcode.New(errcode.DriverError, "artifact directory could not be created")
	}
	relPath = strings.TrimSuffix(candDir, "/") + "/" + rel
	inRuns := runID + "/" + relPath
	// Confine validates the names (and fails early on an escape it can see); publication goes through the handle
	// on runsDir, so a component swapped after the check still cannot redirect the write.
	if _, err := Confine(runsDir, inRuns); err != nil {
		return "", "", 0, err
	}
	if _, err := Confine(runsDir, SidecarRel(inRuns)); err != nil {
		return "", "", 0, err
	}
	root, err := safefs.Open(runsDir)
	if err != nil {
		return "", "", 0, errcode.New(errcode.DriverError, "artifact directory could not be created")
	}
	defer root.Close()
	js, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return "", "", 0, errStore()
	}
	if err := writeExclusiveIn(root, inRuns, pngData); err != nil {
		return "", "", 0, errStore()
	}
	if err := writeExclusiveIn(root, SidecarRel(inRuns), append(js, '\n')); err != nil {
		_ = root.Remove(inRuns)
		return "", "", 0, errStore()
	}
	sum := sha256.Sum256(pngData)
	return relPath, hex.EncodeToString(sum[:]), int64(len(pngData)), nil
}
