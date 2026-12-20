package reporter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// The JSON record carries a tizen test's target mode and web engine, and drops neither field.
func TestRecordDeviceModeAndEngine(t *testing.T) {
	tr := passedT()
	tr.Device = &runner.Device{Serial: "http://127.0.0.1:9222", Mode: "devtools", Engine: "HeadlessChrome/159.0.8154.108"}
	rec := BuildRecord(run(tr))
	b, err := json.Marshal(rec.Tests[0].Device)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"serial":"http://127.0.0.1:9222","mode":"devtools","engine":"HeadlessChrome/159.0.8154.108"}`
	if string(b) != want {
		t.Fatalf("device = %s, want %s", b, want)
	}
	tr.Device = &runner.Device{Serial: "emulator-5580"}
	b, _ = json.Marshal(BuildRecord(run(tr)).Tests[0].Device)
	if strings.Contains(string(b), "mode") || strings.Contains(string(b), "engine") {
		t.Fatalf("empty mode and engine must be omitted: %s", b)
	}
}

// A secret value that shows up in the engine string is redacted in the record, like every other text field.
func TestRecordRedactsSecretInEngine(t *testing.T) {
	const secret = "engine-secret-7731"
	r := run(passedT())
	r.Tests[0].Device = &runner.Device{Serial: "http://127.0.0.1:9222", Mode: "devtools", Engine: "Chrome/63 " + secret}
	r.SecretValues = []string{secret}
	b, err := json.Marshal(BuildRecord(r).Tests[0].Device)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatalf("engine leaks the secret: %s", b)
	}
}
