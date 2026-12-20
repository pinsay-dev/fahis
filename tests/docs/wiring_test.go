package docs_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// The words a support-matrix notes cell uses when a platform's driver passed its tests but fahis run and MCP refuse
// the platform's targets (the tvOS simulator row is the model).
const (
	enNotWired = "`fahis run` and MCP are not yet wired"
	arNotWired = "لم يُربط `fahis run` وMCP"
)

// Column positions of a support-matrix row not named in claims_test.go.
const (
	colPlatform = 0
	colSurface  = 1
	colNotes    = 4
)

// matrixPlatforms maps the start of an English support-matrix platform cell to the config platform of its targets.
// An empty platform marks the worker rows, which are not about one device platform. A row that
// matches no prefix fails TestSupportMatrixStatesRunAndMCPRefusals: add its prefix here.
var matrixPlatforms = []struct {
	prefix   string
	platform driver.Platform
}{
	{"Android TV", driver.AndroidTV},
	{"Android phone", driver.Android},
	{"iOS", driver.IOS},
	{"tvOS", driver.TVOS},
	{"Samsung Tizen", driver.Tizen},
	{"LG webOS", driver.WebOS},
	{"Worker", ""},
}

// matrixPlatform returns the platform of a row's English platform cell, and false when no prefix matches.
func matrixPlatform(cell string) (driver.Platform, bool) {
	for _, m := range matrixPlatforms {
		if strings.HasPrefix(cell, m.prefix) {
			return m.platform, true
		}
	}
	return "", false
}

var errReachedOpener = errors.New("reached the platform's opener")

// reachedOpener stands in for a real platform opener: reaching it means the platform is wired.
type reachedOpener struct{}

func (reachedOpener) Open(context.Context, target.Options) (*target.Opened, error) {
	return nil, errReachedOpener
}

// runAndMCPOpener is target.Local(), the local opener fahis run and fahis mcp both use (internal/cli/run.go,
// internal/cli/mcp.go), with every opener it sets replaced by a reachedOpener: the platforms it serves are exactly
// the ones Local() serves, so a platform wired in one place is seen here without editing this test.
func runAndMCPOpener(t *testing.T) target.Opener {
	t.Helper()
	l := target.Local()
	v := reflect.ValueOf(&l).Elem()
	openerType := reflect.TypeFor[target.Opener]()
	stubs := 0
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Type() == openerType && !f.IsNil() {
			f.Set(reflect.ValueOf(target.Opener(reachedOpener{})))
			stubs++
		}
	}
	if stubs == 0 {
		t.Fatal("target.Local() sets no opener")
	}
	return l
}

// runAndMCPOpen reports whether fahis run and fahis mcp open a local target of platform p: a platform that reaches
// one of Local()'s openers is wired, a platform refused as "not supported yet" is not.
func runAndMCPOpen(t *testing.T, p driver.Platform) bool {
	t.Helper()
	cfg := config.Config{
		AllowedApps: []string{"com.example.app"},
		Targets:     map[string]config.Target{"t": {Platform: string(p), Device: "device-1", App: "com.example.app"}},
	}
	opener := runAndMCPOpener(t)
	_, err := opener.Open(context.Background(), target.Options{Config: cfg, TargetName: "t"})
	switch {
	case errors.Is(err, errReachedOpener):
		return true
	case errcode.CodeOf(err) == errcode.UnsupportedCapability && strings.Contains(err.Error(), "not supported yet"):
		return false
	default:
		t.Fatalf("platform %s: unexpected result from target.Local(): %v", p, err)
		return false
	}
}

// TestSupportMatrixStatesRunAndMCPRefusals checks that a qualified row of a platform whose targets fahis run and MCP
// refuse says so in its notes, in English and Arabic, and that no row of a platform they open still says it is not
// wired.
func TestSupportMatrixStatesRunAndMCPRefusals(t *testing.T) {
	en := readMatrix(t, "en")
	ar := readMatrix(t, "ar")
	if len(en) != len(ar) {
		t.Fatalf("support matrix rows: en %d, ar %d", len(en), len(ar))
	}
	opens := map[driver.Platform]bool{}
	for i, e := range en {
		a := ar[i]
		name := e.cells[colPlatform] + " / " + e.cells[colSurface]
		p, ok := matrixPlatform(e.cells[colPlatform])
		if !ok {
			t.Errorf("row %d (%s): no platform for this row; add its prefix to matrixPlatforms", i+1, name)
			continue
		}
		if p == "" {
			continue
		}
		if _, seen := opens[p]; !seen {
			opens[p] = runAndMCPOpen(t, p)
		}
		enSays := strings.Contains(e.cells[colNotes], enNotWired)
		arSays := strings.Contains(a.cells[colNotes], arNotWired)
		if opens[p] {
			if enSays {
				t.Errorf("row %d (%s): fahis run and MCP open %s targets, but the English notes still say %q", i+1, name, p, enNotWired)
			}
			if arSays {
				t.Errorf("row %d (%s): fahis run and MCP open %s targets, but the Arabic notes still say %q", i+1, name, p, arNotWired)
			}
			continue
		}
		if !strings.HasPrefix(e.cells[colLevel], enQualified) {
			continue // the row claims no qualification
		}
		if !enSays {
			t.Errorf("row %d (%s) is %q, but fahis run and MCP refuse %s targets and the English notes do not say %q", i+1, name, e.cells[colLevel], p, enNotWired)
		}
		if !arSays {
			t.Errorf("row %d (%s) is %q, but fahis run and MCP refuse %s targets and the Arabic notes do not say %q", i+1, name, e.cells[colLevel], p, arNotWired)
		}
	}
}
