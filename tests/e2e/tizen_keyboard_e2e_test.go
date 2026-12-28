//go:build e2e && !windows

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// press_dpad sends Done (65376) and Cancel (65385), the keys of the Samsung TV keyboard, to the form page.
func TestTizenBrowserKeyboardKeys(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)

	// YAML: Done keeps the text, Cancel puts the kept text back.
	port := startEvidencePage(t, "mode=form")
	dir := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s := &tbSteps{}
	s.fill("name", "Layla")
	s.dpad("IME_DONE")
	s.assert(predText("status", "kept"))
	s.assert(predText("shown", "saved: Layla"))
	s.fill("name", "Omar")
	s.dpad("IME_CANCEL")
	s.assert(predText("status", "dropped"))
	s.assert(predText("shown", "saved: Layla"))
	s.assert(predText("name", "Layla"))
	file := writeEvidenceTest(t, dir, "keyboard.fahis.yaml", "keyboard keys", s, "")
	rig.runPasses(dir, file)

	// YAML: measure_response takes both keys; the page counts each press in #seen.
	port = startEvidencePage(t, "mode=form")
	dir = evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s = &tbSteps{}
	s.add("measure_response: {keys: [IME_DONE], presses: 5, in: {resourceId: seen}}")
	s.assert(predText("status", "kept"))
	file = writeEvidenceTest(t, dir, "measure.fahis.yaml", "keyboard measure", s, "")
	rig.runPasses(dir, file)

	// YAML that fails: the evidence lists the key with its repeat, confirmed.
	port = startEvidencePage(t, "mode=form")
	dir = evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s = &tbSteps{}
	s.dpadN("IME_DONE", 2)
	s.assert(predExists("missing-element"))
	file = writeEvidenceTest(t, dir, "fails.fahis.yaml", "keyboard fails", s, "")
	r := runEvidence(t, rig, dir, file)
	if r.res.code == 0 || r.rec.Tests[0].Result != runner.Failed {
		t.Fatalf("exit %d, result %s, want a failed run\n%s\n%s", r.res.code, r.rec.Tests[0].Result, r.res.stdout, r.res.stderr)
	}
	rows := r.evidence(t).Rows
	var row *runner.EvidenceRow
	for i := range rows {
		if rows[i].Kind == "key" && rows[i].Key == "IME_DONE" {
			row = &rows[i]
		}
	}
	if row == nil || row.Repeat != 2 || row.Confirmed == nil || !*row.Confirmed {
		t.Fatalf("no confirmed IME_DONE key row with repeat 2: %+v", rows)
	}

	// MCP: press_dpad, execute_batch, then a saved test that replays on a new browser.
	port = startEvidencePage(t, "mode=form")
	dir = evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "IME_DONE"})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("status", "kept")})
	m.ok("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
		map[string]any{"op": "press_dpad", "key": "IME_CANCEL"},
	}})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("status", "dropped")})
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "IME_DONE"})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("status", "kept")})
	m.ok("save_test", map[string]any{"sessionId": sid, "path": "saved.fahis.yaml", "name": "Saved keyboard keys"})
	m.ok("end_session", map[string]any{"sessionId": sid})
	saved, err := os.ReadFile(filepath.Join(dir, "saved.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "IME_DONE") {
		t.Fatalf("the saved test lacks IME_DONE:\n%s", saved)
	}

	port = startEvidencePage(t, "mode=form")
	dir2 := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	if err := os.WriteFile(filepath.Join(dir2, "saved.fahis.yaml"), saved, 0o644); err != nil {
		t.Fatal(err)
	}
	rig.runPasses(dir2, "saved.fahis.yaml")
	rig.noToolCalls()
}
