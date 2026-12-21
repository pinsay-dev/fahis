package docs_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// The sentences of docs/<lang>/yaml-tests.md that name platforms: the ones that run, the ones refused, and the ones picked
// when no --target is given. Each starts with its fixed words, so the test finds it whatever follows.
var replayPhrases = map[string]struct{ runs, refused, byDefault, byDefaultEnd string }{
	"en": {"Tests run on targets of these platforms:", "Not run yet:", "Without `--target`,", ";"},
	"ar": {"تعمل الاختبارات على أهداف هذه المنصات:", "لا تعمل بعد:", "بدون `--target`", "؛"},
}

var allPlatforms = []driver.Platform{driver.Android, driver.AndroidTV, driver.IOS, driver.TVOS, driver.Tizen, driver.WebOS}

// openRecorder stands in for a real opener: it notes that the platform was handed to it and opens nothing.
type openRecorder struct{ called *bool }

func (r openRecorder) Open(context.Context, target.Options) (*target.Opened, error) {
	*r.called = true
	return nil, errcode.New(errcode.DriverError, "recorder: nothing is opened")
}

// localPlatforms asks target.Local (the opener of fahis run, fahis ecr replay and fahis mcp) about a target of each
// platform. Every opener Local sets is swapped for a recorder, so a platform runs only when Local really serves it.
func localPlatforms(t *testing.T) (runs, refused []string) {
	t.Helper()
	for _, p := range allPlatforms {
		called := false
		b := target.Local()
		if b.Android != nil {
			b.Android = openRecorder{&called}
		}
		if b.Apple != nil {
			b.Apple = openRecorder{&called}
		}
		if b.Tizen != nil {
			b.Tizen = openRecorder{&called}
		}
		cfg := config.Config{AllowedApps: []string{"app"}, Targets: map[string]config.Target{"t": {Platform: string(p), App: "app"}}}
		_, err := b.Open(context.Background(), target.Options{Config: cfg, TargetName: "t"})
		switch {
		case called:
			runs = append(runs, string(p))
		case errcode.CodeOf(err) == errcode.UnsupportedCapability:
			refused = append(refused, string(p))
		default:
			t.Fatalf("platform %s: neither opened nor refused with UNSUPPORTED_CAPABILITY: %v", p, err)
		}
		if target.Selectable(p) != called {
			t.Errorf("target.Selectable(%s) = %v, but the local opener runs it: %v", p, target.Selectable(p), called)
		}
	}
	return runs, refused
}

// platformsIn returns the platform names written as code spans in s, sorted.
func platformsIn(s string) []string {
	var out []string
	parts := strings.Split(s, "`")
	for i := 1; i < len(parts); i += 2 {
		if driver.Platform(parts[i]).Valid() {
			out = append(out, parts[i])
		}
	}
	slices.Sort(out)
	return out
}

// lineWith returns the one line of text that contains phrase; none or several fail the test.
func lineWith(t *testing.T, page, text, phrase string) string {
	t.Helper()
	var found []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, phrase) {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: %d lines contain %q, want 1", page, len(found), phrase)
	}
	return found[0]
}

// TestYAMLTestsPagesNameThePlatformsThatRun fails when docs/<lang>/yaml-tests.md names other platforms than the code
// runs, refuses or picks without --target.
func TestYAMLTestsPagesNameThePlatformsThatRun(t *testing.T) {
	runs, refused := localPlatforms(t)
	slices.Sort(runs)
	slices.Sort(refused)
	for lang, ph := range replayPhrases {
		page := filepath.Join("docs", lang, "yaml-tests.md")
		raw, err := os.ReadFile(filepath.Join("..", "..", page))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if got := platformsIn(lineWith(t, page, text, ph.runs)); !slices.Equal(got, runs) {
			t.Errorf("%s: %q names %v, the code runs %v", page, ph.runs, got, runs)
		}
		if got := platformsIn(lineWith(t, page, text, ph.refused)); !slices.Equal(got, refused) {
			t.Errorf("%s: %q names %v, the code refuses %v", page, ph.refused, got, refused)
		}
		line := lineWith(t, page, text, ph.byDefault)
		sentence := line[strings.Index(line, ph.byDefault):]
		if end := strings.Index(sentence, ph.byDefaultEnd); end >= 0 {
			sentence = sentence[:end]
		}
		if got := platformsIn(sentence); !slices.Equal(got, runs) {
			t.Errorf("%s: %q names %v, without --target the code picks %v", page, ph.byDefault, got, runs)
		}
	}
}
