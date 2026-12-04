package mcp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// echoBounds is the label of echoScene that repeats the password field's value.
var echoBounds = driver.Bounds{80, 1000, 1000, 1100}

// echoScene is loginScene plus a label showing the password field's value inside a longer string.
func echoScene() driver.RawObservation {
	obs := loginScene(0)()
	echo := &driver.RawNode{Class: "android.widget.TextView", Package: "dev.pinsay.fahis.demo", Text: "typed: hunter2",
		Bounds: echoBounds, Index: 3, Enabled: true, Displayed: bptr(true)}
	obs.Root.Children = append(obs.Root.Children, echo)
	return obs
}

// Security finding 2 (T70f): a value learned from the password field is scrubbed inside a longer visible string,
// with no explicit secret configured, and the echo's bounds join the masked screenshot regions.
func TestSecureValueEmbeddedEcho(t *testing.T) {
	h := newHarness(t, echoScene, func(c *Config) { c.Config.Privacy.Screenshots = "masked" })
	env := h.call("start_session", map[string]any{"requestId": "r-echo", "target": "tv"})
	if !env.OK {
		t.Fatalf("start_session failed: %+v", env.Error)
	}
	raw, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "hunter2") {
		t.Fatalf("start_session result exposes the password value: %s", raw)
	}
	var d struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(env.Data, &d); err != nil {
		t.Fatal(err)
	}

	var art artifactData
	if err := json.Unmarshal(h.mustOK("capture_screenshot", map[string]any{"sessionId": d.SessionID}), &art); err != nil {
		t.Fatal(err)
	}
	img := decodeShot(t, filepath.Join(h.dir, "artifacts", "sessions", d.SessionID, art.ArtifactID+".png"))
	// The screenshot is 540x1200 for a 1080x2400 viewport: bounds scale by 0.5.
	// Password field {80,600,1000,700} -> {40,300,500,350}; echo {80,1000,1000,1100} -> {40,500,500,550}.
	for _, p := range [][2]int{{40, 300}, {270, 325}, {40, 500}, {270, 525}, {499, 549}} {
		if !isBlack(img.At(p[0], p[1])) {
			t.Errorf("pixel %v inside a sensitive region is not black: %v", p, img.At(p[0], p[1]))
		}
	}
	for _, p := range [][2]int{{270, 250}, {270, 425}, {270, 499}, {270, 550}, {10, 10}} {
		if isBlack(img.At(p[0], p[1])) {
			t.Errorf("pixel %v outside the sensitive regions was painted", p)
		}
	}
}
