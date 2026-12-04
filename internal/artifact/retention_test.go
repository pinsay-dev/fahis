package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

var fakeNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func pol() Policy {
	return Policy{OlderThan: 7 * 24 * time.Hour, Now: func() time.Time { return fakeNow }}
}

type fixture struct {
	t     *testing.T
	roots Roots
}

func newFixture(t *testing.T) *fixture {
	d := t.TempDir()
	return &fixture{t: t, roots: Roots{
		Artifacts: filepath.Join(d, ".fahis", "artifacts"), Runs: filepath.Join(d, ".fahis", "runs"),
		Baselines: filepath.Join(d, ".fahis", "baselines"), Cache: filepath.Join(d, "home", "cache"),
		Leases: filepath.Join(d, "home", "run", "leases"),
	}}
}

func (f *fixture) write(path, body string, age time.Duration) string {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
	mt := fakeNow.Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		f.t.Fatal(err)
	}
	return path
}

func (f *fixture) sessionArt(sid, name string, age time.Duration) string {
	return f.write(filepath.Join(f.roots.Artifacts, "sessions", sid, name), "png-"+name, age)
}

const day = 24 * time.Hour

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func states(t *testing.T, f *fixture) map[string]string {
	es, err := Scan(f.roots, pol())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, e := range es {
		m[e.Root+"/"+e.Path] = e.State
	}
	return m
}

func TestRule1Cutoff(t *testing.T) {
	f := newFixture(t)
	f.sessionArt("s1", "art_0000000000000001.png", 7*day)           // exactly at cutoff -> expired
	f.sessionArt("s1", "art_0000000000000002.png", 7*day-time.Hour) // younger -> kept
	m := states(t, f)
	if m["artifacts/sessions/s1/art_0000000000000001.png"] != EntryExpired || m["artifacts/sessions/s1/art_0000000000000002.png"] != EntryKept {
		t.Fatalf("%v", m)
	}
}

func TestRule2OnlyArtifactFilesAreEntries(t *testing.T) {
	f := newFixture(t)
	run := filepath.Join(f.roots.Runs, "run_1")
	f.write(filepath.Join(run, "run.json"), "{}", 30*day)
	f.write(filepath.Join(run, "junit.xml"), "<x/>", 30*day)
	f.write(filepath.Join(run, "stray.png"), "p", 30*day)
	f.write(filepath.Join(run, "candidates", "x", "1", "a.png"), "p", 30*day)
	f.write(filepath.Join(run, "candidates", "x", "1", "a.json"), "{}", 30*day)
	f.sessionArt("s1", "journal.jsonl", 30*day)
	f.sessionArt("s1", "notes.png", 30*day)
	out, err := Prune(f.roots, pol(), false)
	if err != nil || len(out) != 1 || out[0].Path != "run_1/candidates/x/1/a.png" || out[0].Kind != KindBaselineCandidate {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	for _, p := range []string{"run.json", "junit.xml", "stray.png", "candidates/x/1/a.json"} {
		if !exists(filepath.Join(run, filepath.FromSlash(p))) {
			t.Errorf("%s deleted", p)
		}
	}
	if !exists(filepath.Join(f.roots.Artifacts, "sessions", "s1", "journal.jsonl")) || !exists(filepath.Join(f.roots.Artifacts, "sessions", "s1", "notes.png")) {
		t.Error("non-artifact session file deleted")
	}
}

func TestRule3ActiveSessions(t *testing.T) {
	f := newFixture(t)
	const art = "art_00000000000000aa.png"
	// lease record naming the session
	p1 := f.sessionArt("lease", art, 30*day)
	f.write(filepath.Join(f.roots.Leases, "emulator-5580.lock"), `{"sessionId":"lease"}`, 0)
	f.write(filepath.Join(f.roots.Leases, "empty.lock"), "", 0)
	f.write(filepath.Join(f.roots.Leases, "bad.lock"), "not json", 0)
	// open journal modified 1h ago
	p2 := f.sessionArt("open", art, 30*day)
	f.write(filepath.Join(f.roots.Artifacts, "sessions", "open", "journal.jsonl"), `{"kind":"session_start"}`+"\n", time.Hour)
	// closed journal
	p3 := f.sessionArt("closed", art, 30*day)
	f.write(filepath.Join(f.roots.Artifacts, "sessions", "closed", "journal.jsonl"), `{"kind":"session_start"}`+"\n"+`{"kind":"session_end"}`+"\n", time.Hour)
	// open journal 3 days old
	p4 := f.sessionArt("stale", art, 30*day)
	f.write(filepath.Join(f.roots.Artifacts, "sessions", "stale", "journal.jsonl"), `{"kind":"session_start"}`+"\n", 3*day)
	m := states(t, f)
	if m["artifacts/sessions/lease/"+art] != EntryActive || m["artifacts/sessions/open/"+art] != EntryActive ||
		m["artifacts/sessions/closed/"+art] != EntryExpired || m["artifacts/sessions/stale/"+art] != EntryExpired {
		t.Fatalf("%v", m)
	}
	if _, err := Prune(f.roots, pol(), false); err != nil {
		t.Fatal(err)
	}
	if !exists(p1) || !exists(p2) || exists(p3) || exists(p4) {
		t.Fatalf("lease=%v open=%v closed=%v stale=%v", exists(p1), exists(p2), exists(p3), exists(p4))
	}
	ids, err := ActiveSessions(filepath.Join(f.roots.Leases, "missing"))
	if err != nil || len(ids) != 0 {
		t.Fatalf("missing dir: %v %v", ids, err)
	}
}

func TestRule4BaselinesNeverTouched(t *testing.T) {
	f := newFixture(t)
	f.roots.Baselines = filepath.Join(f.roots.Artifacts, "baselines")
	x := f.write(filepath.Join(f.roots.Baselines, "x.png"), "p", 90*day)
	y := f.write(filepath.Join(f.roots.Baselines, "sessions", "s", "art_00000000000000bb.png"), "p", 90*day)
	out, err := Prune(f.roots, pol(), false)
	if err != nil || len(out) != 0 || !exists(x) || !exists(y) {
		t.Fatalf("out=%v err=%v", out, err)
	}
	// baselines inside runs
	f.roots.Baselines = filepath.Join(f.roots.Runs, "run_1", "candidates")
	z := f.write(filepath.Join(f.roots.Baselines, "a.png"), "p", 90*day)
	out, _ = Prune(f.roots, pol(), false)
	if len(out) != 0 || !exists(z) {
		t.Fatalf("out=%v", out)
	}
}

func TestRule5SymlinksNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	f := newFixture(t)
	outside := f.write(filepath.Join(t.TempDir(), "file"), "secret", 90*day)
	dir := filepath.Join(f.roots.Artifacts, "sessions", "s1")
	_ = os.MkdirAll(dir, 0o700)
	if err := os.Symlink(outside, filepath.Join(dir, "art_00000000000000cc.png")); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	f.write(filepath.Join(outDir, "art_00000000000000dd.png"), "p", 90*day)
	if err := os.Symlink(outDir, filepath.Join(f.roots.Artifacts, "sessions", "s2")); err != nil {
		t.Fatal(err)
	}
	out, err := Prune(f.roots, pol(), false)
	if err != nil || len(out) != 0 || !exists(outside) || !exists(filepath.Join(outDir, "art_00000000000000dd.png")) {
		t.Fatalf("out=%v err=%v", out, err)
	}
}

func TestRule6DryRun(t *testing.T) {
	f := newFixture(t)
	p := f.sessionArt("s1", "art_00000000000000ee.png", 30*day)
	dry, err := Prune(f.roots, pol(), true)
	if err != nil || len(dry) != 1 || !exists(p) || exists(p+TombstoneSuffix) {
		t.Fatalf("dry=%v err=%v", dry, err)
	}
	real, err := Prune(f.roots, pol(), false)
	if err != nil || len(real) != 1 || real[0] != dry[0] {
		t.Fatalf("real=%v dry=%v", real, dry)
	}
}

func TestRule7TombstoneAndSecondPrune(t *testing.T) {
	f := newFixture(t)
	p := f.sessionArt("s1", "art_00000000000000ff.png", 30*day)
	if _, err := Prune(f.roots, pol(), false); err != nil {
		t.Fatal(err)
	}
	if exists(p) {
		t.Fatal("binary remains")
	}
	data, err := os.ReadFile(p + TombstoneSuffix)
	if err != nil {
		t.Fatal(err)
	}
	var ts Tombstone
	if err := json.Unmarshal(data, &ts); err != nil {
		t.Fatal(err)
	}
	if ts.Size != int64(len("png-art_00000000000000ff.png")) || len(ts.SHA256) != 64 || ts.Reason != "retention" || !ts.ExpiredAt.Equal(fakeNow) {
		t.Fatalf("%+v", ts)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(p + TombstoneSuffix); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	if StateOf(filepath.Join(f.roots.Artifacts, "sessions", "s1"), "art_00000000000000ff.png") != StateExpired {
		t.Fatal("state")
	}
	out, err := Prune(f.roots, pol(), false)
	if err != nil || len(out) != 0 {
		t.Fatalf("second prune: %v %v", out, err)
	}
}

func TestRule8InvalidAge(t *testing.T) {
	f := newFixture(t)
	for _, d := range []time.Duration{0, -time.Hour} {
		if _, err := Scan(f.roots, Policy{OlderThan: d}); err == nil {
			t.Error("scan accepted")
		}
		if _, err := Prune(f.roots, Policy{OlderThan: d}, true); err == nil {
			t.Error("prune accepted")
		}
	}
}

func TestToolCacheProtectedAndMissingRoots(t *testing.T) {
	f := newFixture(t)
	if es, err := Scan(f.roots, pol()); err != nil || len(es) != 0 {
		t.Fatalf("missing roots: %v %v", es, err)
	}
	tool := f.write(filepath.Join(f.roots.Cache, "uia2", "server.apk"), "apk", 90*day)
	out, err := Prune(f.roots, pol(), false)
	if err != nil || len(out) != 0 || !exists(tool) {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if m := states(t, f); m["cache/uia2/server.apk"] != EntryProtected {
		t.Fatalf("%v", m)
	}
}

func TestPruneSkipsBaselinesThroughSymlinkedRoots(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	for _, reverse := range []bool{false, true} {
		f := newFixture(t)
		d := t.TempDir()
		real := filepath.Join(d, "real")
		link := filepath.Join(d, "link")
		if err := os.MkdirAll(real, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		f.roots.Artifacts, f.roots.Baselines = link, filepath.Join(real, "sessions", "base")
		if reverse {
			f.roots.Artifacts, f.roots.Baselines = real, filepath.Join(link, "sessions", "base")
		}
		inBase := f.write(filepath.Join(real, "sessions", "base", "s1", "art_00000000000000aa.png"), "p", 90*day)
		expired := f.write(filepath.Join(real, "sessions", "s2", "art_00000000000000bb.png"), "p", 90*day)
		out, err := Prune(f.roots, pol(), false)
		if err != nil || len(out) != 1 || !exists(inBase) || exists(expired) {
			t.Fatalf("reverse=%v out=%v err=%v", reverse, out, err)
		}
	}
}

// The run directory is swapped for a symlink leaving the runs root after Prune scanned and read the candidate (the
// clock callback runs between the read and the tombstone): Prune reports a failure, writes no tombstone outside
// and deletes nothing outside; the scanned file stays where it was.
func TestPruneDirectorySwap(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	runs := filepath.Join(root, "runs")
	run := filepath.Join(runs, "r1")
	rel := "candidates/a0001/login.png"
	f := filepath.Join(run, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte("synthetic crop"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(f, old, old); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var swapErr error
	clock := func() time.Time {
		calls++
		if calls == 2 && swapErr == nil {
			outFile := filepath.Join(outside, filepath.FromSlash(rel))
			if e := os.MkdirAll(filepath.Dir(outFile), 0o700); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(outFile, []byte("outside must survive"), 0o600); e != nil {
				t.Fatal(e)
			}
			if e := os.Rename(run, run+".original"); e != nil {
				t.Fatal(e)
			}
			swapErr = os.Symlink(outside, run)
		}
		return now
	}
	done, err := Prune(Roots{Runs: runs}, Policy{OlderThan: time.Hour, Now: clock}, false)
	if swapErr != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink: %v", swapErr)
		}
		t.Fatal(swapErr)
	}
	if calls < 2 {
		t.Fatalf("the clock ran %d times; the swap never happened", calls)
	}
	if err == nil || len(done) != 0 {
		t.Fatalf("Prune succeeded through a swapped run directory: done=%v err=%v", done, err)
	}
	if b, ferr := os.ReadFile(filepath.Join(outside, filepath.FromSlash(rel))); ferr != nil || string(b) != "outside must survive" {
		t.Fatalf("outside file deleted or changed: %q %v", b, ferr)
	}
	if _, terr := os.Lstat(filepath.Join(outside, filepath.FromSlash(rel)+TombstoneSuffix)); terr == nil {
		t.Fatal("tombstone written outside the runs root")
	}
	if _, serr := os.Stat(filepath.Join(run+".original", filepath.FromSlash(rel))); serr != nil {
		t.Fatalf("scanned file lost: %v", serr)
	}
}
