package android

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// The Fahis Unicode IME (SPEC §13.3): package, service and token provider of android/unicode-ime.
const (
	IMEPackage = "dev.pinsay.fahis.ime"
	IMEService = "dev.pinsay.fahis.ime/.FahisInputMethodService"

	imeTokenURI   = "content://dev.pinsay.fahis.ime.session/token"
	imeTokenBytes = 32

	imeRegisterWait  = 15 * time.Second // install -> IME known to the input method manager
	imeAuthTimeout   = 10 * time.Second
	imeAckTimeout    = 15 * time.Second // the IME bounds an edit at 5 s
	imeSendTimeout   = 10 * time.Second
	imeIdleReconnect = 45 * time.Second // the IME closes a channel after 60 s without traffic
	imeBindWait      = 15 * time.Second // IME selected -> its service answers; slow after a first install on a device that just booted
	imeReconnectWait = 2 * time.Second  // the same for a keyboard that already ran in this session; a step's time limit is near
	imeLateBindWait  = 5 * time.Second  // the same at the first use of a pending keyboard, with the app under test in front
	imeRetryDelay    = 500 * time.Millisecond
	imeCleanupWait   = 10 * time.Second // forward removal, independent of the action's context
)

// IMEADB is the part of the adb wrapper (T09 ADB) the IME needs. Every call uses argument arrays; Shell quotes
// each argument for the device shell.
type IMEADB interface {
	Shell(ctx context.Context, serial string, args ...string) ([]byte, error)
	ShellStdin(ctx context.Context, serial string, stdin io.Reader, args ...string) ([]byte, error)
	Forward(ctx context.Context, serial, local, remote string) error
	RemoveForward(ctx context.Context, serial, local string) error
	Install(ctx context.Context, serial, apk string, replace, grant bool) error
}

// IME drives the Fahis IME on one device user: install, activation with recorded restore state, and one
// authenticated channel. Methods are safe for concurrent use; commands are serialized.
type IME struct {
	adb         IMEADB
	serial      string
	userID      int
	recoveryDir string

	mu       sync.Mutex
	conn     net.Conn
	local    string // owned forward spec, e.g. "tcp:51234"; kept until its removal succeeds
	lastUsed time.Time
	pending  bool // the service did not answer Connect; the next Ready or Commit tries again

	// Seams for tests.
	dial     func(ctx context.Context, addr string) (net.Conn, error)
	freePort func() (int, error)
	now      func() time.Time
	random   io.Reader
	sleep    func(ctx context.Context, d time.Duration) error
}

// NewIME returns an IME for serial and Android user userID. recoveryDir holds the activation records
// (<escaped serial>-u<userId>.json, 0600, one per device user) that Restore and RecoverIMEFor use.
func NewIME(adb IMEADB, serial string, userID int, recoveryDir string) *IME {
	return &IME{
		adb: adb, serial: serial, userID: userID, recoveryDir: recoveryDir,
		dial: func(ctx context.Context, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		},
		freePort: imeFreePort,
		now:      time.Now,
		random:   rand.Reader,
		sleep:    imeSleep,
	}
}

func imeFreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	return port, l.Close()
}

func imeSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// userArgs returns the qualified --user option for secondary users (omitted for user 0, which every Android
// version accepts without it).
func (m *IME) userArgs() []string {
	if m.userID == 0 {
		return nil
	}
	return []string{"--user", strconv.Itoa(m.userID)}
}

func (m *IME) socketName() string { return "fahis_ime_v1_" + strconv.Itoa(m.userID) }

// Ensure installs apkPath unless the same APK is already installed, then waits until the input method manager
// knows the IME. A signature mismatch (an APK from another checkout's debug key) uninstalls the old IME first.
func (m *IME) Ensure(ctx context.Context, apkPath string) error {
	data, err := os.ReadFile(apkPath)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "IME APK not readable (build it with android/unicode-ime/build.sh)", err)
	}
	sum := sha256.Sum256(data)
	want := hex.EncodeToString(sum[:])
	if !m.installedMatches(ctx, want) {
		if err := m.adb.Install(ctx, m.serial, apkPath, true, false); err != nil {
			if !strings.Contains(err.Error(), "INSTALL_FAILED_UPDATE_INCOMPATIBLE") {
				return errcode.Wrap(errcode.DriverError, "installing the IME failed", err)
			}
			if _, uerr := m.adb.Shell(ctx, m.serial, "pm", "uninstall", IMEPackage); uerr != nil {
				return errcode.Wrap(errcode.DriverError, "removing an IME signed with another key failed", uerr)
			}
			if err := m.adb.Install(ctx, m.serial, apkPath, true, false); err != nil {
				return errcode.Wrap(errcode.DriverError, "installing the IME failed", err)
			}
		}
	}
	deadline := m.now().Add(imeRegisterWait)
	for {
		ids, err := m.listIMEs(ctx, true)
		if err != nil {
			return err
		}
		if containsIME(ids, IMEService) {
			return nil
		}
		if m.now().After(deadline) {
			return errcode.New(errcode.DriverError, "the input method manager did not register the Fahis IME")
		}
		if err := m.sleep(ctx, 250*time.Millisecond); err != nil {
			return errcode.Wrap(errcode.DriverError, "waiting for IME registration", err)
		}
	}
}

func (m *IME) installedMatches(ctx context.Context, wantSHA256 string) bool {
	args := append([]string{"pm", "path"}, m.userArgs()...)
	out, err := m.adb.Shell(ctx, m.serial, append(args, IMEPackage)...)
	if err != nil {
		return false
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "package:"); ok && p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) != 1 {
		return false
	}
	out, err = m.adb.Shell(ctx, m.serial, "sha256sum", paths[0])
	if err != nil {
		return false
	}
	f := strings.Fields(string(out))
	return len(f) > 0 && strings.EqualFold(f[0], wantSHA256)
}

// Activate records the user's enabled IMEs and default IME to the recovery record (created 0600 before any
// change; an existing record is kept because it holds the state from before Fahis), then enables and selects
// the Fahis IME and verifies the selection.
func (m *IME) Activate(ctx context.Context) error {
	path, err := imeRecordPath(m.recoveryDir, m.serial, m.userID)
	if err != nil {
		return err
	}
	if rec, err := readIMERecord(path); err == nil {
		if err := m.ownsRecord(rec); err != nil {
			return err
		}
	} else {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		def, err := m.defaultIME(ctx)
		if err != nil {
			return err
		}
		enabled, err := m.listIMEs(ctx, false)
		if err != nil {
			return err
		}
		rec := imeRecord{
			V: 1, Serial: m.serial, UserID: m.userID, PreviousDefault: def, PreviousEnabled: enabled,
			RecordedAt: m.now().UTC().Format(time.RFC3339),
		}
		if err := writeIMERecord(path, rec); err != nil {
			return err
		}
	}
	if _, err := m.adb.Shell(ctx, m.serial, m.imeArgs("enable", IMEService)...); err != nil {
		return errcode.Wrap(errcode.DriverError, "enabling the IME failed", err)
	}
	if _, err := m.adb.Shell(ctx, m.serial, m.imeArgs("set", IMEService)...); err != nil {
		return errcode.Wrap(errcode.DriverError, "selecting the IME failed", err)
	}
	def, err := m.defaultIME(ctx)
	if err != nil {
		return err
	}
	if !sameIME(def, IMEService) {
		return errcode.New(errcode.DriverError, "the Fahis IME did not become the default input method")
	}
	return nil
}

// Restore validates the recovery record (if present), closes the channel, restores the recorded IME state
// and deletes the record. Without a record it only closes the channel. A mismatched or unreadable record
// leaves everything unchanged, including the channel and forward.
func (m *IME) Restore(ctx context.Context) error {
	path, err := imeRecordPath(m.recoveryDir, m.serial, m.userID)
	if err != nil {
		return err
	}
	rec, err := readIMERecord(path)
	hasRec := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if hasRec {
		if err := m.ownsRecord(rec); err != nil {
			return err
		}
	}
	cerr := m.Close(ctx)
	if !hasRec {
		return cerr
	}
	if err := restoreIMERecord(ctx, m.adb, rec); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return errcode.Wrap(errcode.DriverError, "removing the IME recovery record failed", err)
	}
	return cerr
}

// ownsRecord refuses a record that names another device or user than m (a misnamed or copied file): restoring
// it would change another user's IME state and delete the only record of it. Nothing is changed.
func (m *IME) ownsRecord(rec imeRecord) error {
	if rec.Serial != m.serial || rec.UserID != m.userID {
		return errcode.New(errcode.PolicyDenied, "the IME recovery record names another device or user; nothing was changed")
	}
	return nil
}

// RecoverIMEFor restores the leftover activation records of one device serial (a previous run that did not
// restore, e.g. after a crash) and deletes each restored record; a record whose device is unreachable is kept.
// The caller must hold that device's lease. Records of every other serial are never read, restored or deleted
// and no command names another serial: they may belong to a live session on another device. There is no
// recovery across all devices.
func RecoverIMEFor(ctx context.Context, adb IMEADB, recoveryDir, serial string) error {
	if serial == "" {
		return errcode.New(errcode.InvalidInput, "IME recovery needs a device serial")
	}
	name, err := imeRecordName(serial, 0)
	if err != nil {
		return err
	}
	prefix := strings.TrimSuffix(name, "0.json") // "<escaped serial>-u"
	entries, err := os.ReadDir(recoveryDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "reading the IME recovery directory failed", err)
	}
	var errs []error
	for _, e := range entries {
		// The serial is matched from the file name before the record is read, so a malformed record of
		// another serial is skipped, never reported.
		if e.IsDir() || !imeRecordOf(e.Name(), prefix) {
			continue
		}
		path := filepath.Join(recoveryDir, e.Name())
		rec, err := readIMERecord(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if want, err := imeRecordPath(recoveryDir, rec.Serial, rec.UserID); err != nil || want != path || rec.Serial != serial {
			errs = append(errs, errcode.New(errcode.DriverError, "IME recovery record "+e.Name()+" does not match its serial and user"))
			continue
		}
		if err := restoreIMERecord(ctx, adb, rec); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Remove(path); err != nil {
			errs = append(errs, errcode.Wrap(errcode.DriverError, "removing the IME recovery record failed", err))
		}
	}
	return errors.Join(errs...)
}

// imeRecordOf reports whether the file name is "<prefix><digits>.json", prefix being "<escaped serial>-u". The
// user ID is digits only, so the last "-u" of a record name separates the escaped serial, and escaping is
// one-to-one: another serial's record never matches (serial "a" does not match "a-u1-u0.json", serial "a-u1"'s).
func imeRecordOf(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return false
	}
	digits, ok := strings.CutSuffix(rest, ".json")
	if !ok || digits == "" {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return false
		}
	}
	return true
}

func restoreIMERecord(ctx context.Context, adb IMEADB, rec imeRecord) error {
	m := &IME{adb: adb, serial: rec.Serial, userID: rec.UserID}
	if rec.PreviousDefault != "" {
		if _, err := adb.Shell(ctx, rec.Serial, m.imeArgs("set", rec.PreviousDefault)...); err != nil {
			return errcode.Wrap(errcode.DriverError, "restoring the previous default IME failed", err)
		}
	}
	if !containsIME(rec.PreviousEnabled, IMEService) {
		if _, err := adb.Shell(ctx, rec.Serial, m.imeArgs("disable", IMEService)...); err != nil {
			return errcode.Wrap(errcode.DriverError, "disabling the Fahis IME failed", err)
		}
	}
	if rec.PreviousDefault != "" {
		def, err := m.defaultIME(ctx)
		if err != nil {
			return err
		}
		if !sameIME(def, rec.PreviousDefault) {
			return errcode.New(errcode.DriverError, "the previous default IME was not restored")
		}
	}
	return nil
}

func (m *IME) imeArgs(verb, id string) []string {
	args := append([]string{"ime", verb}, m.userArgs()...)
	return append(args, id)
}

func (m *IME) defaultIME(ctx context.Context) (string, error) {
	args := []string{"settings"}
	args = append(args, m.userArgs()...)
	args = append(args, "get", "secure", "default_input_method")
	out, err := m.adb.Shell(ctx, m.serial, args...)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "reading the default IME failed", err)
	}
	v := strings.TrimSpace(string(out))
	if v == "null" {
		v = ""
	}
	return v, nil
}

// listIMEs lists the enabled IMEs (or all with all=true) of the user.
func (m *IME) listIMEs(ctx context.Context, all bool) ([]string, error) {
	args := []string{"ime", "list", "-s"}
	if all {
		args = append(args, "-a")
	}
	args = append(args, m.userArgs()...)
	out, err := m.adb.Shell(ctx, m.serial, args...)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "listing input methods failed", err)
	}
	ids := []string{}
	for _, line := range strings.Split(string(out), "\n") {
		if l := strings.TrimSpace(line); l != "" {
			ids = append(ids, l)
		}
	}
	return ids, nil
}

// expandIME expands a short component name ("pkg/.Cls") to its full form ("pkg/pkg.Cls").
func expandIME(id string) string {
	pkg, cls, ok := strings.Cut(id, "/")
	if ok && strings.HasPrefix(cls, ".") {
		return pkg + "/" + pkg + cls
	}
	return id
}

func sameIME(a, b string) bool { return a != "" && expandIME(a) == expandIME(b) }

func containsIME(ids []string, id string) bool {
	for _, x := range ids {
		if sameIME(x, id) {
			return true
		}
	}
	return false
}

// errIMENotReady: the socket closed before the IME answered the authentication frame (service not bound yet,
// or the connection was refused by the peer-credential check). Connect retries it with a fresh token.
var errIMENotReady = errors.New("IME socket closed before authentication")

// Connect provisions a fresh 32-byte token (crypto/rand) through adb stdin, opens an owned forward to the IME's
// abstract socket and authenticates. Any previous channel is closed first. The token never appears in argv,
// logs or errors, and is wiped from memory after use.
//
// Android starts the IME's service only when the app in front asks for its new input method. While that app does not
// respond (for example the launcher of a device that just booted), no wait is long enough; the service starts when
// another app comes to the front. An IME that did not answer is therefore left pending.
func (m *IME) Connect(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connectLocked(ctx, imeBindWait)
}

// Pending reports whether the IME is selected but its service has not answered yet: the next Ready or Commit connects.
func (m *IME) Pending() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending
}

// Ready makes sure the channel is open: it connects a pending IME and renews an idle channel. It can take seconds, so call
// it before reading anything a later Commit relies on (input focus, the cursor) and before clearing a field for one.
func (m *IME) Ready(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.readyLocked(ctx)
}

func (m *IME) readyLocked(ctx context.Context) error {
	wait := imeLateBindWait
	switch {
	case m.conn != nil && m.now().Sub(m.lastUsed) <= imeIdleReconnect:
		return nil
	case m.conn != nil:
		// The IME closes idle channels after 60 s; reconnect before sending rather than discover it after.
		wait = imeReconnectWait
	case !m.pending:
		return errcode.New(errcode.DriverError, "the IME is not connected")
	}
	err := m.connectLocked(ctx, wait)
	// Only a refusal is final. A step that ended while connecting, or a failed adb call, must not lose the keyboard.
	m.pending = err != nil && errcode.CodeOf(err) != errcode.PolicyDenied
	return err
}

// connectLocked refuses to start while an earlier forward's removal is outstanding: it retries that cleanup first
// and returns its error if it fails again, so a new forward never replaces one Fahis still owns. It retries for wait
// while the IME's service does not answer.
func (m *IME) connectLocked(ctx context.Context, wait time.Duration) error {
	if err := m.closeLocked(); err != nil {
		return err
	}
	deadline := m.now().Add(wait)
	for {
		token := make([]byte, imeTokenBytes)
		if _, rerr := io.ReadFull(m.random, token); rerr != nil {
			return errcode.Wrap(errcode.DriverError, "generating the IME token failed", rerr)
		}
		err := m.connectWith(ctx, token, token)
		clear(token)
		m.pending = errors.Is(err, errIMENotReady)
		if !m.pending {
			return err
		}
		if !m.now().Before(deadline) {
			return errcode.Wrap(errcode.DriverError, "the Fahis IME is not reachable; is it the active input method?", err)
		}
		if serr := m.sleep(ctx, imeRetryDelay); serr != nil {
			return errcode.Wrap(errcode.DriverError, "connecting to the IME was cancelled", serr)
		}
	}
}

// connectWith provisions provision (unless nil) and authenticates with auth. Separate arguments let tests prove
// that a wrong token is refused. The forward is owned (m.local) from the moment adb creates it; on failure its
// removal is attempted with a bounded context of its own, and ownership is kept if that removal fails, so a later
// Close or Connect retries it.
func (m *IME) connectWith(ctx context.Context, provision, auth []byte) error {
	if err := m.closeLocked(); err != nil {
		return err
	}
	if provision != nil {
		if err := m.provision(ctx, provision); err != nil {
			return err
		}
	}
	port, err := m.freePort()
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "no free local port for the IME forward", err)
	}
	local := "tcp:" + strconv.Itoa(port)
	if err := m.adb.Forward(ctx, m.serial, local, "localabstract:"+m.socketName()); err != nil {
		return errcode.Wrap(errcode.DriverError, "forwarding to the IME socket failed", err)
	}
	m.local = local
	conn, err := m.dial(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		_ = m.removeForwardLocked() // on failure ownership is kept; Close and Connect retry it and report it
		return errcode.Wrap(errcode.DriverError, "connecting to the IME forward failed", err)
	}
	fail := func(e error) error {
		_ = conn.Close()
		_ = m.removeForwardLocked()
		return e
	}
	payload := imeAuthPayload(auth)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	_ = conn.SetDeadline(imeDeadline(ctx, time.Now(), imeAuthTimeout))
	_, werr := imeWriteFrame(conn, payload)
	clear(payload)
	if werr != nil {
		return fail(errIMENotReady)
	}
	resp, rerr := imeReadFrame(conn)
	if rerr != nil {
		if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) || imeConnReset(rerr) {
			return fail(errIMENotReady)
		}
		return fail(errcode.Wrap(errcode.DriverError, "reading the IME authentication response failed", rerr))
	}
	r, derr := imeDecodeResponse(resp)
	if derr != nil || r.ID != "" {
		return fail(errcode.New(errcode.DriverError, "malformed IME authentication response"))
	}
	switch r.Status {
	case imeStatusOK:
	case imeStatusError:
		return fail(errcode.New(errcode.PolicyDenied,
			"the IME refused the session token (not provisioned by the adb shell, expired, already used, or wrong)"))
	default:
		return fail(errcode.New(errcode.DriverError, "unexpected IME authentication status"))
	}
	_ = conn.SetDeadline(time.Time{})
	m.conn, m.lastUsed = conn, m.now()
	return nil
}

// provision writes the token to the IME's token provider through adb stdin. Only the URI is in argv.
//
// A failure returns a fixed message with only the exit code: the subprocess's output and error are dropped, never
// wrapped or quoted, because a device or adb that echoes its stdin would put the token in them.
func (m *IME) provision(ctx context.Context, token []byte) error {
	args := []string{"content", "write"}
	args = append(args, m.userArgs()...)
	args = append(args, "--uri", imeTokenURI)
	out, err := m.adb.ShellStdin(ctx, m.serial, bytes.NewReader(token), args...)
	if err != nil {
		return imeProvisionFailed(imeExitCode(err))
	}
	// content(1) exits 0 even when the provider throws; it prints the exception instead.
	if len(bytes.TrimSpace(out)) != 0 {
		clear(out)
		return imeProvisionFailed("0")
	}
	return nil
}

func imeProvisionFailed(exit string) error {
	return errcode.New(errcode.DriverError, "IME token provisioning failed (exit "+exit+")")
}

// imeExitCode returns the process exit code in err's chain, or "unknown". Nothing else of err is kept.
func imeExitCode(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return strconv.Itoa(ee.ExitCode())
	}
	return "unknown"
}

func imeConnReset(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && !op.Timeout()
}

func imeDeadline(ctx context.Context, now time.Time, d time.Duration) time.Time {
	t := now.Add(d)
	if cd, ok := ctx.Deadline(); ok && cd.Before(t) {
		return cd
	}
	return t
}

// Commit sends text to the focused editor: replace=true replaces the whole content, false inserts at the cursor.
// It returns the code points the IME submitted. Errors:
//   - INVALID_INPUT: bad request ID, text not UTF-8, over 64 KiB, or a frame over 128 KiB (nothing sent);
//   - INPUT_VERIFICATION_UNAVAILABLE: replace requested but the editor cannot be cleared safely (nothing committed);
//   - PRECONDITION_FAILED: no editor is focused (nothing committed);
//   - UNCERTAIN_OUTCOME: the command was sent but no valid acknowledgement arrived, or the IME reported an
//     error; the command is never re-sent.
func (m *IME) Commit(ctx context.Context, requestID, text string, replace bool) (int, error) {
	if !imeValidRequestID(requestID) {
		return 0, errcode.New(errcode.InvalidInput, "IME request ID must be 1-64 characters of [A-Za-z0-9._:-]")
	}
	payload, err := imeCommandPayload(requestID, text, replace)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.readyLocked(ctx); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, errcode.Wrap(errcode.ActionTimeout, "IME command cancelled before sending", err)
	}
	conn := m.conn
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	_ = conn.SetWriteDeadline(imeDeadline(ctx, time.Now(), imeSendTimeout))
	n, werr := imeWriteFrame(conn, payload)
	if werr != nil {
		_ = m.closeLocked()
		if n == 0 {
			return 0, errcode.Wrap(errcode.DriverError, "sending to the IME failed before any byte was written", werr)
		}
		return 0, imeUncertain("the IME command was partly sent; it is not re-sent", werr)
	}
	_ = conn.SetReadDeadline(imeDeadline(ctx, time.Now(), imeAckTimeout))
	resp, rerr := imeReadFrame(conn)
	if rerr != nil {
		_ = m.closeLocked()
		return 0, imeUncertain("the IME acknowledgement was lost; the command is not re-sent", rerr)
	}
	_ = conn.SetDeadline(time.Time{})
	r, derr := imeDecodeResponse(resp)
	if derr != nil || r.ID != requestID {
		_ = m.closeLocked()
		return 0, imeUncertain("the IME acknowledgement did not match the request; it is not re-sent", derr)
	}
	m.lastUsed = m.now()
	switch r.Status {
	case imeStatusOK:
		if want := utf8.RuneCountInString(text); r.CodePoints != want {
			_ = m.closeLocked()
			return r.CodePoints, imeUncertain(fmt.Sprintf("the IME submitted %d code points, expected %d", r.CodePoints, want), nil)
		}
		return r.CodePoints, nil
	case imeStatusUnsupported:
		return 0, errcode.New(errcode.InputVerificationUnavailable,
			"the editor cannot be cleared and verified through the IME; nothing was committed")
	case imeStatusNoEditor:
		return 0, errcode.New(errcode.PreconditionFailed, "no editor is focused for the IME; nothing was committed")
	default:
		_ = m.closeLocked()
		return 0, imeUncertain("the IME reported an error during the edit; the command is not re-sent", nil)
	}
}

func imeUncertain(msg string, cause error) error {
	if cause != nil {
		return errcode.Wrap(errcode.UncertainOutcome, msg, cause)
	}
	return errcode.New(errcode.UncertainOutcome, msg)
}

// Close closes the channel and removes the owned forward. It is safe to call more than once. If the removal
// fails, the forward stays owned and Close returns the error; a later Close (or Connect) retries it. The context is not
// used for the removal: cleanup runs with its own 10 s bound even when the action was cancelled.
func (m *IME) Close(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = false
	return m.closeLocked()
}

func (m *IME) closeLocked() error {
	if m.conn != nil {
		_ = m.conn.Close()
		m.conn = nil
	}
	return m.removeForwardLocked()
}

// removeForwardLocked removes the owned forward and forgets it only when the removal succeeded.
func (m *IME) removeForwardLocked() error {
	if m.local == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), imeCleanupWait)
	defer cancel()
	if err := m.adb.RemoveForward(ctx, m.serial, m.local); err != nil {
		return errcode.Wrap(errcode.DriverError, "removing the IME forward failed; it is still owned and retried on the next Close or Connect", err)
	}
	m.local = ""
	return nil
}
