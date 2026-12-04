//go:build live

// Live test of the Fahis IME on a running device (FAHIS_LIVE_SERIAL is required; the AVD guard refuses any device not on the Fahis allowlist). Build both APKs first:
//
//	sh android/unicode-ime/build.sh && sh android/unicode-ime/build.sh probe
//	FAHIS_LIVE_SERIAL=emulator-5580 go test -tags live -run TestIMELive -v ./internal/driver/android/
package android

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

// imeLiveADB is a minimal exec-based IMEADB for this test only (T09's ADB is the product implementation).
type imeLiveADB struct{ path string }

var imeLiveSafeArg = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

func imeLiveQuote(a string) string {
	if imeLiveSafeArg.MatchString(a) {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

func (a *imeLiveADB) run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, a.path, args...)
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("adb %s: %w: %s", args[2], err, strings.TrimSpace(errb.String()+out.String()))
	}
	// content(1) reports provider exceptions on stderr with exit 0; surface them like T09's ShellStdin output.
	return append(out.Bytes(), errb.Bytes()...), nil
}

func (a *imeLiveADB) shellArgs(serial string, args []string) []string {
	q := make([]string, len(args))
	for i, s := range args {
		q[i] = imeLiveQuote(s)
	}
	return []string{"-s", serial, "shell", strings.Join(q, " ")}
}

func (a *imeLiveADB) Shell(ctx context.Context, serial string, args ...string) ([]byte, error) {
	return a.run(ctx, nil, a.shellArgs(serial, args)...)
}

func (a *imeLiveADB) ShellStdin(ctx context.Context, serial string, stdin io.Reader, args ...string) ([]byte, error) {
	return a.run(ctx, stdin, a.shellArgs(serial, args)...)
}

func (a *imeLiveADB) Forward(ctx context.Context, serial, local, remote string) error {
	_, err := a.run(ctx, nil, "-s", serial, "forward", local, remote)
	return err
}

func (a *imeLiveADB) RemoveForward(ctx context.Context, serial, local string) error {
	_, err := a.run(ctx, nil, "-s", serial, "forward", "--remove", local)
	return err
}

func (a *imeLiveADB) Install(ctx context.Context, serial, apk string, replace, grant bool) error {
	args := []string{"-s", serial, "install"}
	if replace {
		args = append(args, "-r")
	}
	if grant {
		args = append(args, "-g")
	}
	out, err := a.run(ctx, nil, append(args, apk)...)
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "Success") {
		return errors.New("adb install: " + strings.TrimSpace(string(out)))
	}
	return nil
}

func imeLiveSetup(t *testing.T) (*imeLiveADB, string, string) {
	t.Helper()
	serial := strings.TrimSpace(os.Getenv("FAHIS_LIVE_SERIAL"))
	if serial == "" {
		t.Skip("FAHIS_LIVE_SERIAL not set (an allowlisted emulator, e.g. emulator-5580)")
	}
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		home, _ := os.UserHomeDir()
		sdk = filepath.Join(home, "Library", "Android", "sdk")
	}
	adbPath := filepath.Join(sdk, "platform-tools", "adb")
	if _, err := os.Stat(adbPath); err != nil {
		t.Fatalf("adb not found at %s", adbPath)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	avdguard.RequireSerial(t, adbPath, serial)
	return &imeLiveADB{path: adbPath}, serial, filepath.Join(root, "android", "unicode-ime", "build")
}

// editTexts returns the text of every EditText in a uiautomator dump.
func imeLiveEditTexts(ctx context.Context, adb *imeLiveADB, serial string) ([]string, error) {
	const dump = "/data/local/tmp/fahis-ime-live.xml"
	var lastErr error
	for try := 0; try < 5; try++ {
		if _, err := adb.Shell(ctx, serial, "uiautomator", "dump", dump); err != nil {
			lastErr = err
			time.Sleep(time.Second)
			continue
		}
		out, err := adb.Shell(ctx, serial, "cat", dump)
		_, _ = adb.Shell(ctx, serial, "rm", "-f", dump)
		if err != nil {
			lastErr = err
			continue
		}
		var texts []string
		dec := xml.NewDecoder(bytes.NewReader(out))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "node" {
				var class, text string
				for _, a := range se.Attr {
					switch a.Name.Local {
					case "class":
						class = a.Value
					case "text":
						text = a.Value
					}
				}
				if strings.HasSuffix(class, "EditText") || strings.HasSuffix(class, "AutoCompleteTextView") {
					texts = append(texts, text)
				}
			}
		}
		return texts, nil
	}
	return nil, lastErr
}

func imeLiveWaitText(t *testing.T, ctx context.Context, adb *imeLiveADB, serial, want string) {
	t.Helper()
	var got []string
	for i := 0; i < 10; i++ {
		texts, err := imeLiveEditTexts(ctx, adb, serial)
		if err == nil {
			got = texts
			for _, x := range texts {
				if x == want {
					t.Logf("readback (uiautomator dump): EditText text=%q", x)
					return
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("readback: no EditText with text %q; EditTexts = %q", want, got)
}

func imeLiveOpenSearch(t *testing.T, ctx context.Context, adb *imeLiveADB, serial string) {
	t.Helper()
	if _, err := adb.Shell(ctx, serial, "am", "start", "-W", "-a", "com.android.settings.action.SETTINGS_SEARCH"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
}

func imeLiveCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if errcode.CodeOf(err) != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
	t.Logf("as expected: %v", err)
}

func TestIMELive(t *testing.T) {
	adb, serial, build := imeLiveSetup(t)
	apk := filepath.Join(build, "fahis-ime.apk")
	probeAPK := filepath.Join(build, "fahis-ime-probe.apk")
	for _, f := range []string{apk, probeAPK} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s missing: run sh android/unicode-ime/build.sh and build.sh probe", f)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	dir := t.TempDir()

	if err := RecoverIMEFor(ctx, adb, dir, serial); err != nil {
		t.Fatal(err)
	}
	m := NewIME(adb, serial, 0, dir)
	before, err := m.defaultIME(ctx)
	if err != nil {
		t.Fatal(err)
	}
	enabledBefore, err := m.listIMEs(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("before: default %q, enabled %q", before, enabledBefore)

	if err := m.Ensure(ctx, apk); err != nil {
		t.Fatal(err)
	}
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	restored := false
	t.Cleanup(func() {
		if !restored {
			_ = m.Restore(context.Background())
		}
	})
	recPath, _ := imeRecordPath(dir, serial, m.userID)
	rec, err := readIMERecord(recPath)
	if err == nil {
		t.Logf("recovery record: default %q, enabled %q", rec.PreviousDefault, rec.PreviousEnabled)
	}

	// 1. Connect, then let an ordinary app UID (the probe) try the provider and the socket.
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := adb.Install(ctx, serial, probeAPK, true, false); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = adb.Shell(context.Background(), serial, "pm", "uninstall", "dev.pinsay.fahis.imeprobe") }()
	nb := make([]byte, 8)
	_, _ = rand.Read(nb)
	nonce := hex.EncodeToString(nb)
	if _, err := adb.Shell(ctx, serial, "am", "start", "-W", "-n", "dev.pinsay.fahis.imeprobe/.ProbeActivity", "--es", "nonce", nonce); err != nil {
		t.Fatal(err)
	}
	var probeLine string
	for i := 0; i < 30 && probeLine == ""; i++ {
		out, _ := adb.Shell(ctx, serial, "logcat", "-d", "-s", "FahisImeProbe:I")
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, nonce) {
				probeLine = strings.TrimSpace(l)
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	if probeLine == "" {
		t.Fatal("probe did not report")
	}
	t.Logf("probe (app UID): %s", probeLine)
	if !strings.Contains(probeLine, "provider=denied") {
		t.Fatalf("provider did not deny the app UID: %s", probeLine)
	}
	if strings.Contains(probeLine, "socket=responded") {
		t.Fatalf("socket answered an app UID: %s", probeLine)
	}

	// 2. The probe's attempts neither rotated the token nor closed the authenticated channel: commit Arabic on it.
	imeLiveOpenSearch(t, ctx, adb, serial)
	cp, err := m.Commit(ctx, "live-1", imeArabic, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("commit %q replace=true: %d code points", imeArabic, cp)
	if cp != 17 {
		t.Fatalf("code points = %d", cp)
	}
	imeLiveWaitText(t, ctx, adb, serial, imeArabic)

	// 3. Replacement clears the previous value; append inserts at the cursor.
	if _, err := m.Commit(ctx, "live-2", "Fahis", true); err != nil {
		t.Fatal(err)
	}
	imeLiveWaitText(t, ctx, adb, serial, "Fahis")
	if _, err := m.Commit(ctx, "live-3", " ١٢٣", false); err != nil {
		t.Fatal(err)
	}
	imeLiveWaitText(t, ctx, adb, serial, "Fahis ١٢٣")

	// 4. A wrong token is refused (POLICY_DENIED). Provisioning the new token rotated the IME's token, which
	// closes m's authenticated channel: m's next command is not applied.
	other := NewIME(adb, serial, 0, t.TempDir())
	right := make([]byte, 32)
	wrong := make([]byte, 32)
	_, _ = rand.Read(right)
	_, _ = rand.Read(wrong)
	imeLiveCode(t, other.connectWith(ctx, right, wrong), errcode.PolicyDenied)
	_, err = m.Commit(ctx, "live-4", "SHOULD-NOT-APPEAR", true)
	if err == nil {
		t.Fatal("commit on a channel closed by rotation succeeded")
	}
	t.Logf("old channel after rotation: %v", err)
	imeLiveWaitText(t, ctx, adb, serial, "Fahis ١٢٣")

	// 5. A token is single use: the right token, after one successful authentication, is refused.
	if err := other.connectWith(ctx, right, right); err != nil {
		t.Fatal(err)
	}
	other2 := NewIME(adb, serial, 0, t.TempDir())
	imeLiveCode(t, other2.connectWith(ctx, nil, right), errcode.PolicyDenied)
	_ = other.Close(ctx)

	// 6. A fresh Connect works again; forwards are removed on Close.
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	local := m.local
	if _, err := m.Commit(ctx, "live-5", imeArabic, true); err != nil {
		t.Fatal(err)
	}
	imeLiveWaitText(t, ctx, adb, serial, imeArabic)
	if err := m.Close(ctx); err != nil {
		t.Fatal(err)
	}
	fw, _ := adb.run(ctx, nil, "-s", serial, "forward", "--list")
	if strings.Contains(string(fw), local+" ") {
		t.Fatalf("forward %s left: %s", local, fw)
	}

	// 7. Restore puts the previous IME state back and deletes the record.
	if err := m.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	restored = true
	after, _ := m.defaultIME(ctx)
	enabledAfter, _ := m.listIMEs(ctx, false)
	t.Logf("after restore: default %q, enabled %q", after, enabledAfter)
	if after != before || strings.Join(enabledAfter, ",") != strings.Join(enabledBefore, ",") {
		t.Fatalf("state not restored: default %q (was %q), enabled %q (was %q)", after, before, enabledAfter, enabledBefore)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("records left: %v", entries)
	}
	_, _ = adb.Shell(ctx, serial, "input", "keyevent", "BACK")
}
