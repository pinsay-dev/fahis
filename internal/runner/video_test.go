package runner

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// fakeRecorder records Start and Stop calls and writes a small file on Stop.
type fakeRecorder struct {
	mu       sync.Mutex
	starts   []string
	stops    int
	startErr error
	stopErr  error
	forbid   *testing.T // when set, Start fails the test
}

func (f *fakeRecorder) Start(_ context.Context, name string) (driver.VideoRecording, error) {
	if f.forbid != nil {
		f.forbid.Error("Start called although privacy.video is false")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, name)
	if f.startErr != nil {
		return nil, f.startErr
	}
	return &fakeRecording{f: f}, nil
}

type fakeRecording struct{ f *fakeRecorder }

func (r *fakeRecording) Stop(_ context.Context, dst string) error {
	r.f.mu.Lock()
	r.f.stops++
	err := r.f.stopErr
	r.f.mu.Unlock()
	if err != nil {
		return err
	}
	return os.WriteFile(dst, []byte("\x00\x00\x00\x18ftypmp42"), 0o600)
}

// videoOpener gives every opened target the recorder (nil leaves the target unable to record).
type videoOpener struct {
	inner target.Opener
	rec   driver.VideoRecorder
}

func (o videoOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := o.inner.Open(ctx, opt)
	if err == nil {
		op.Video = o.rec
	}
	return op, err
}

func videoRun(t *testing.T, video bool, rec driver.VideoRecorder) (*RunResult, *TestResult, Options) {
	t.Helper()
	o := testOptions(videoOpener{inner: newOpener(staticScene(titleNode)), rec: rec})
	o.Config.Privacy.Video = video
	o.RunsDir = t.TempDir()
	p := writeTest(t, t.TempDir(), "v.fahis.yaml", "", assertTitle+stopApp)
	res, err := Run(t.Context(), []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	return res, &res.Tests[0], o
}

func TestVideoRecordsOneArtifactPerAttempt(t *testing.T) {
	rec := &fakeRecorder{}
	res, tr, o := videoRun(t, true, rec)
	if tr.Result != Passed || res.ExitCode != 0 {
		t.Fatalf("result = %s exit %d", tr.Result, res.ExitCode)
	}
	if len(rec.starts) != 1 || rec.stops != 1 {
		t.Fatalf("starts %v stops %d", rec.starts, rec.stops)
	}
	if strings.HasPrefix(rec.starts[0], "run_") || !strings.Contains(rec.starts[0], strings.TrimPrefix(res.RunID, "run_")) {
		t.Fatalf("name = %q for run %s", rec.starts[0], res.RunID)
	}
	var vids []Artifact
	for _, a := range tr.Artifacts {
		if a.Kind == "video" {
			vids = append(vids, a)
		}
	}
	if len(vids) != 1 {
		t.Fatalf("artifacts = %+v", tr.Artifacts)
	}
	a := vids[0]
	if a.MimeType != "video/mp4" || a.Size == 0 || len(a.SHA256) != 64 || !artifactIDOK(a.ArtifactID) {
		t.Fatalf("artifact = %+v", a)
	}
	if _, err := os.Stat(filepath.Join(o.RunsDir, res.RunID, filepath.FromSlash(a.Path))); err != nil {
		t.Fatal(err)
	}
}

func TestVideoOffNeverStarts(t *testing.T) {
	rec := &fakeRecorder{forbid: t}
	_, tr, _ := videoRun(t, false, rec)
	if tr.Result != Passed || len(rec.starts) != 0 {
		t.Fatalf("result %s starts %v", tr.Result, rec.starts)
	}
	for _, a := range tr.Artifacts {
		if a.Kind == "video" {
			t.Fatal("no video artifact when privacy.video is false")
		}
	}
	if stepByID(lastAttempt(tr), "video") != nil {
		t.Fatal("no video step when privacy.video is false")
	}
}

func TestVideoUnsupportedTargetIsSkippedNotFailed(t *testing.T) {
	res, tr, _ := videoRun(t, true, nil)
	s := stepByID(lastAttempt(tr), "video")
	if s == nil || s.Status != StepSkipped || s.ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("video step = %+v", s)
	}
	if tr.Result != Passed || lastAttempt(tr).Result != Passed || res.ExitCode != 0 {
		t.Fatalf("a skipped video must leave the test passed: test %s attempt %s exit %d", tr.Result, lastAttempt(tr).Result, res.ExitCode)
	}
}

func TestVideoStartFailureNeverFailsTheTest(t *testing.T) {
	rec := &fakeRecorder{startErr: errcode.New(errcode.DriverError, "no screenrecord")}
	res, tr, _ := videoRun(t, true, rec)
	s := stepByID(lastAttempt(tr), "video")
	if s == nil || s.Status != StepSkipped || s.ErrorCode != string(errcode.DriverError) {
		t.Fatalf("video step = %+v", s)
	}
	if tr.Result != Passed || lastAttempt(tr).Result != Passed || res.ExitCode != 0 {
		t.Fatalf("result %s attempt %s exit %d", tr.Result, lastAttempt(tr).Result, res.ExitCode)
	}
	if rec.stops != 0 {
		t.Fatal("Stop must not run without a recording")
	}
}

func TestVideoStopFailureNeverFailsTheTest(t *testing.T) {
	rec := &fakeRecorder{stopErr: errors.New("pull failed")}
	res, tr, _ := videoRun(t, true, rec)
	s := stepByID(lastAttempt(tr), "video")
	if s == nil || s.Status != StepSkipped || !strings.Contains(s.Message, "not saved") {
		t.Fatalf("video step = %+v", s)
	}
	if tr.Result != Passed || res.ExitCode != 0 {
		t.Fatalf("result %s exit %d", tr.Result, res.ExitCode)
	}
	for _, a := range tr.Artifacts {
		if a.Kind == "video" {
			t.Fatal("no artifact for a video that was not saved")
		}
	}
}

// TestVideoDirectorySymlink: a <runId>/videos or <runId> directory that is a symlink to elsewhere is refused with
// DRIVER_ERROR, nothing lands outside the runs directory, and the recording is still stopped (security finding 4,
// reproduction (b)).
func TestVideoDirectorySymlink(t *testing.T) {
	for _, linked := range []string{"run_review/videos", "run_review"} {
		t.Run(linked, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "run_review"), 0o700); err != nil {
				t.Fatal(err)
			}
			if linked == "run_review" {
				if err := os.Remove(filepath.Join(root, "run_review")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(outside, filepath.Join(root, filepath.FromSlash(linked))); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("creating symlinks needs privileges here: %v", err)
				}
				t.Fatal(err)
			}
			fr := &fakeRecorder{}
			r := &runCtx{o: Options{RunsDir: root}, runID: "run_review"}
			_, err := r.stopVideo(context.Background(), &fakeRecording{f: fr}, 1)
			if errcode.CodeOf(err) != errcode.DriverError {
				t.Fatalf("err = %v, want DRIVER_ERROR", err)
			}
			if fr.stops != 1 {
				t.Errorf("recording stopped %d times, want 1", fr.stops)
			}
			var found []string
			_ = filepath.WalkDir(outside, func(p string, d fs.DirEntry, err error) error {
				if err == nil && p != outside {
					found = append(found, p)
				}
				return nil
			})
			if len(found) != 0 {
				t.Fatalf("video written outside the runs directory: %v", found)
			}
		})
	}
}
