package android

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// lsofListener is one listening TCP socket as lsof -F reports it: its type (IPv4|IPv6) and local address.
type lsofListener struct {
	pid, port int
	typ, addr string // addr as lsof prints it: 127.0.0.1, *, [::1]
}

// lsofFake answers `lsof -nP -a -p <pid> -iTCP:<port> -sTCP:LISTEN -F ptn` the way macOS does: the selected
// process's listening sockets on port, whatever their address, as -F fields; exit status 1 and no output when there
// are none. Calls are recorded.
type lsofFake struct {
	listeners []lsofListener
	calls     [][]string
}

func (f *lsofFake) run(_ context.Context, name string, args []string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if name != "/usr/sbin/lsof" || len(args) != 8 || args[0] != "-nP" || args[1] != "-a" || args[2] != "-p" ||
		!strings.HasPrefix(args[4], "-iTCP:") || args[5] != "-sTCP:LISTEN" || args[6] != "-F" || args[7] != "ptn" {
		return nil, fmt.Errorf("unexpected lsof call %q", args)
	}
	pid, _ := strconv.Atoi(args[3])
	port, _ := strconv.Atoi(strings.TrimPrefix(args[4], "-iTCP:"))
	var b strings.Builder
	for i, l := range f.listeners {
		if l.pid == pid && l.port == port {
			if b.Len() == 0 {
				fmt.Fprintf(&b, "p%d\n", pid)
			}
			fmt.Fprintf(&b, "f%d\nt%s\nn%s:%d\n", i+3, l.typ, l.addr, port)
		}
	}
	if b.Len() == 0 {
		return nil, errors.New("exit status 1")
	}
	return []byte(b.String()), nil
}

// listensOn is a port prover (macOS method, fake lsof) under which only pid listens, on 127.0.0.1:port only.
func listensOn(pid, port int) portProver {
	return listensAt(pid, port, "IPv4", "127.0.0.1")
}

// listensAt is a port prover (macOS method, fake lsof) under which only pid listens, on addr:port only.
func listensAt(pid, port int, typ, addr string) portProver {
	f := &lsofFake{listeners: []lsofListener{{pid: pid, port: port, typ: typ, addr: addr}}}
	return portProver{goos: "darwin", run: f.run}
}

// procAddr spells addr:port as /proc/net/tcp{,6} does on this host: 32-bit words in native byte order.
func procAddr(addr string, port int) string {
	a := netip.MustParseAddr(addr)
	raw := a.AsSlice()
	var b strings.Builder
	for i := 0; i < len(raw); i += 4 {
		fmt.Fprintf(&b, "%08X", binary.NativeEndian.Uint32(raw[i:i+4]))
	}
	return fmt.Sprintf("%s:%04X", b.String(), port)
}

// procAddrSwapped spells addr:port in the opposite byte order to this host's: another address here.
func procAddrSwapped(addr string, port int) string {
	a := netip.MustParseAddr(addr)
	raw := a.AsSlice()
	var b strings.Builder
	for i := 0; i < len(raw); i += 4 {
		w := binary.NativeEndian.Uint32(raw[i : i+4])
		fmt.Fprintf(&b, "%08X", w>>24|(w>>8)&0xff00|(w<<8)&0xff0000|w<<24)
	}
	return fmt.Sprintf("%s:%04X", b.String(), port)
}

// fakeProcRoot builds a /proc tree: each pid holds the given socket inodes; tcp lists rows "inode port state".
func fakeProcRoot(t *testing.T, fds map[int][]string, tcp, tcp6 []string) string {
	t.Helper()
	root := t.TempDir()
	for pid, inodes := range fds {
		dir := filepath.Join(root, strconv.Itoa(pid), "fd")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/dev/null", filepath.Join(dir, "0")); err != nil {
			t.Skipf("symlink: %v", err)
		}
		for i, ino := range inodes {
			if err := os.Symlink("socket:["+ino+"]", filepath.Join(dir, strconv.Itoa(i+3))); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(name string, rows []string) {
		var b strings.Builder
		b.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
		for i, r := range rows {
			f := strings.Fields(r) // local inode state
			fmt.Fprintf(&b, "   %d: %s 00000000:0000 %s 00000000:00000000 00:00000000 00000000  1000        0 %s 1 0000000000000000 100 0 0 10 0\n", i, f[0], f[2], f[1])
		}
		if err := os.MkdirAll(filepath.Join(root, "net"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "net", name), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("tcp", tcp)
	write("tcp6", tcp6)
	return root
}

func netstatFake(rows string) func(context.Context, string, []string) ([]byte, error) {
	return func(_ context.Context, name string, args []string) ([]byte, error) {
		if !strings.HasSuffix(name, "netstat.exe") || !reflect.DeepEqual(args, []string{"-ano", "-p", "TCP"}) {
			return nil, fmt.Errorf("unexpected netstat call %s %q", name, args)
		}
		return []byte("\r\nActive Connections\r\n\r\n  Proto  Local Address          Foreign Address        State           PID\r\n" + rows), nil
	}
}

// Each OS method: the good case passes; an unrelated pid, the right pid on a competing port, a listener on another
// address or IP family, and non-listening sockets are refused with POLICY_DENIED.
func TestPortProverMethods(t *testing.T) {
	const pid, other, port, competing = 4242, 777, 5558, 5560
	darwin := func(ls ...lsofListener) portProver {
		f := &lsofFake{listeners: ls}
		return portProver{goos: "darwin", run: f.run}
	}
	lsofOut := func(out string) portProver {
		return portProver{goos: "darwin", run: func(context.Context, string, []string) ([]byte, error) { return []byte(out), nil }}
	}
	v4 := func(p, port int, addr string) lsofListener {
		return lsofListener{pid: p, port: port, typ: "IPv4", addr: addr}
	}
	v6 := func(p, port int, addr string) lsofListener {
		return lsofListener{pid: p, port: port, typ: "IPv6", addr: addr}
	}

	linux := func(tcp, tcp6 []string) portProver {
		return portProver{goos: "linux", procRoot: fakeProcRoot(t, map[int][]string{pid: {"100", "101"}, other: {"200"}}, tcp, tcp6)}
	}
	row := func(local, inode string) []string { return []string{local + " " + inode + " 0A"} }

	good := "  TCP    127.0.0.1:5558         0.0.0.0:0              LISTENING       4242\r\n"
	for _, tc := range []struct {
		name string
		p    portProver
		ok   bool
	}{
		{"darwin good", darwin(v4(pid, port, "127.0.0.1")), true},
		{"darwin IPv4 wildcard", darwin(v4(pid, port, "*")), true},
		{"darwin good among other addresses", darwin(v6(pid, port, "[::1]"), v4(pid, port, "127.0.0.2"), v4(pid, port, "127.0.0.1")), true},
		{"darwin unrelated pid or competing port", darwin(v4(pid, competing, "127.0.0.1"), v4(other, port, "127.0.0.1")), false},
		{"darwin other address", darwin(v4(pid, port, "127.0.0.2")), false},
		{"darwin IPv6 loopback only", darwin(v6(pid, port, "[::1]")), false},
		{"darwin IPv6 wildcard only", darwin(v6(pid, port, "*")), false},
		{"darwin v4-mapped in IPv6 socket", darwin(v6(pid, port, "[::ffff:127.0.0.1]")), false},
		{"darwin other pid in output", lsofOut("p4242\nf3\ntIPv4\nn127.0.0.1:5558\np777\nf3\ntIPv4\nn127.0.0.1:5558\n"), false},
		{"darwin wrong pid", lsofOut("p777\nf3\ntIPv4\nn127.0.0.1:5558\n"), false},
		{"darwin no pid line", lsofOut("f3\ntIPv4\nn127.0.0.1:5558\n"), false},
		{"darwin bare pid (-t style)", lsofOut("4242\n"), false},
		{"darwin no type", lsofOut("p4242\nf3\nn127.0.0.1:5558\n"), false},
		{"darwin other port", lsofOut("p4242\nf3\ntIPv4\nn127.0.0.1:55580\n"), false},
		{"darwin unexpected field", lsofOut("p4242\nf3\ntIPv4\nn127.0.0.1:5558\nTST=LISTEN\n"), false},
		{"linux good", linux(row(procAddr("127.0.0.1", port), "100"), nil), true},
		{"linux IPv4 wildcard", linux(row(procAddr("0.0.0.0", port), "100"), nil), true},
		{"linux good tcp6 v4-mapped", linux(nil, row(procAddr("::ffff:127.0.0.1", port), "100")), true},
		{"linux opposite-endian 127.0.0.1", linux(row(procAddrSwapped("127.0.0.1", port), "100"), nil), false},
		{"linux opposite-endian tcp6 v4-mapped", linux(nil, row(procAddrSwapped("::ffff:127.0.0.1", port), "100")), false},
		{"linux other address", linux(row(procAddr("127.0.0.2", port), "100"), nil), false},
		{"linux IPv6 loopback", linux(nil, row(procAddr("::1", port), "100")), false},
		{"linux IPv6 wildcard", linux(nil, row(procAddr("::", port), "100")), false},
		{"linux v4-mapped other address", linux(nil, row(procAddr("::ffff:127.0.0.2", port), "100")), false},
		{"linux competing port, other pid on port", linux(append(row(procAddr("127.0.0.1", competing), "100"), row(procAddr("127.0.0.1", port), "200")...), nil), false},
		{"linux not listening", linux([]string{procAddr("127.0.0.1", port) + " 100 01"}, nil), false},
		{"linux no sockets", portProver{goos: "linux", procRoot: fakeProcRoot(t, map[int][]string{pid: nil}, row(procAddr("127.0.0.1", port), "100"), nil)}, false},
		{"linux missing pid", portProver{goos: "linux", procRoot: t.TempDir()}, false},
		{"windows good", portProver{goos: "windows", run: netstatFake(good)}, true},
		{"windows other pid", portProver{goos: "windows", run: netstatFake(strings.Replace(good, "4242", "777", 1))}, false},
		{"windows competing port", portProver{goos: "windows", run: netstatFake(strings.Replace(good, "5558", "5560", 1))}, false},
		{"windows not listening", portProver{goos: "windows", run: netstatFake(strings.Replace(good, "LISTENING", "ESTABLISHED", 1))}, false},
		{"windows other address", portProver{goos: "windows", run: netstatFake(strings.Replace(good, "127.0.0.1", "10.0.0.2", 1))}, false},
		{"unsupported os", portProver{goos: "plan9"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.p.verify(context.Background(), pid, port)
			if tc.ok && err != nil {
				t.Fatalf("good case refused: %v", err)
			}
			if !tc.ok && errcode.CodeOf(err) != errcode.PolicyDenied {
				t.Fatalf("want POLICY_DENIED, got %v", err)
			}
		})
	}
}

// Finding 22's controls on a fixed byte order: on a little-endian host /proc prints 127.0.0.1 as 0100007F and
// 7F000001 is 1.0.0.127; on a big-endian host the reverse. Exactly one spelling is accepted.
func TestProcLocalAddrNativeOrder(t *testing.T) {
	var probe [4]byte
	binary.NativeEndian.PutUint32(probe[:], 0x7F000001)
	little := probe == [4]byte{1, 0, 0, 127}
	native, foreign := "7F000001", "0100007F"
	if little {
		native, foreign = foreign, native
	}
	for _, tc := range []struct {
		hex  string
		v6   bool
		want bool
	}{
		{native + ":15B6", false, true},
		{foreign + ":15B6", false, false},
		{"0000000000000000" + map[bool]string{true: "FFFF0000", false: "0000FFFF"}[little] + native + ":15B6", true, true},
		{"0000000000000000" + map[bool]string{true: "0000FFFF", false: "FFFF0000"}[little] + foreign + ":15B6", true, false},
	} {
		addr, port, ok := procLocalAddr(tc.hex, tc.v6)
		if got := ok && port == 5558 && consoleAddr(addr, tc.v6); got != tc.want {
			t.Errorf("%s (v6=%v) decoded %v:%d ok=%v; accepted=%v, want %v", tc.hex, tc.v6, addr, port, ok, got, tc.want)
		}
	}
	for _, bad := range []string{"", "0100007F", "0100007F:15B", "0100007G:15B6", "100007F:15B6", "0100007F:15B6:00"} {
		if _, _, ok := procLocalAddr(bad, false); ok {
			t.Errorf("procLocalAddr(%q) accepted", bad)
		}
	}
}

// Finding 18, the fix-pass reviewer's probe, on the host OS's real tools: a record whose process is a live but
// unrelated process (this test binary, listening on nothing) and whose AVD name matches must not authorize
// "emu kill".
func TestEmulatorStopRefusesUnrelatedLivePID(t *testing.T) {
	self, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	store := session.OwnershipStore{Dir: t.TempDir()}
	rec := session.Ownership{Kind: emulatorOwnershipKind, Resource: "emulator-5558", Name: "fahis-api-34", ConsolePort: 5558, Process: self, Owner: self, StartedAt: time.Now()}
	if err := store.Put(rec); err != nil {
		t.Fatal(err)
	}
	fake := &emuFakeRunner{fn: func(context.Context, []string) ([]byte, []byte, error) {
		return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
	}}
	emu := &Emulator{ADB: NewADB("fake-only", fake), Store: store, stopTimeout: time.Millisecond, stopPoll: time.Millisecond}
	err = emu.StopDevice(context.Background(), rec.Resource, false)
	if fake.called([]string{"-s", rec.Resource, "emu", "kill"}) {
		t.Fatalf("authorized kill for unrelated live pid %d; err=%v", self.PID, err)
	}
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if _, ok, _ := store.Get(emulatorOwnershipKind, rec.Resource); !ok {
		t.Fatal("record deleted on a refused stop")
	}
}

// Findings 18, 21 and 22 at StopDevice, for every OS method: an unrelated live pid with the matching AVD, the
// recorded pid listening on a competing port, on another address (127.0.0.2) or only on IPv6 (::1) are all refused
// without "emu kill"; the proven pid on 127.0.0.1 (darwin and linux: also the IPv4 wildcard) gets the kill.
func TestEmulatorStopBindingByPortOwner(t *testing.T) {
	const serial, port, competing = "emulator-5558", 5558, 5560
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, tc := range []struct {
			name      string
			listenPID func(child int) int // who listens
			listenOn  int
			addr      string // 127.0.0.1, 127.0.0.2, ::1, or 0.0.0.0 (IPv4 wildcard)
			wantKill  bool
		}{
			{"unrelated live pid with matching AVD", func(int) int { return os.Getpid() }, port, "127.0.0.1", false},
			{"same AVD on a competing port", func(c int) int { return c }, competing, "127.0.0.1", false},
			{"recorded pid on another address", func(c int) int { return c }, port, "127.0.0.2", false},
			{"recorded pid on IPv6 only", func(c int) int { return c }, port, "::1", false},
			{"recorded pid on the console port", func(c int) int { return c }, port, "127.0.0.1", true},
			{"recorded pid on the IPv4 wildcard", func(c int) int { return c }, port, "0.0.0.0", goos != "windows"},
		} {
			t.Run(goos+"/"+tc.name, func(t *testing.T) {
				store := session.OwnershipStore{Dir: t.TempDir()}
				child := startHelperChild(t)
				putLiveRecord(t, store, serial, "fahis-api-34", port, child)
				who := tc.listenPID(child.Pid)
				v6 := strings.Contains(tc.addr, ":")
				var prover portProver
				switch goos {
				case "darwin":
					typ, addr := "IPv4", tc.addr
					switch {
					case v6:
						typ, addr = "IPv6", "["+tc.addr+"]"
					case tc.addr == "0.0.0.0":
						addr = "*"
					}
					prover = listensAt(who, tc.listenOn, typ, addr)
				case "linux":
					rows := []string{procAddr(tc.addr, tc.listenOn) + " 300 0A"}
					if v6 {
						prover = portProver{goos: "linux", procRoot: fakeProcRoot(t, map[int][]string{who: {"300"}}, nil, rows)}
					} else {
						prover = portProver{goos: "linux", procRoot: fakeProcRoot(t, map[int][]string{who: {"300"}}, rows, nil)}
					}
				case "windows":
					local := netip.AddrPortFrom(netip.MustParseAddr(tc.addr), uint16(tc.listenOn)).String()
					prover = portProver{goos: "windows", run: netstatFake(fmt.Sprintf("  TCP    %s         0.0.0.0:0              LISTENING       %d\r\n", local, who))}
				}
				fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
					if argsHave(args, "avd", "name") {
						return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
					}
					if isEmuKill(args) {
						_ = child.Kill()
					}
					return []byte("OK\r\n"), nil, nil
				}}
				emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, ports: prover,
					stopTimeout: 5 * time.Second, stopPoll: 5 * time.Millisecond}
				err := emu.StopDevice(context.Background(), serial, false)
				killed := fake.called([]string{"-s", serial, "emu", "kill"})
				if tc.wantKill {
					if err != nil || !killed {
						t.Fatalf("proven stop: killed=%v err=%v", killed, err)
					}
					assertNoRecordOrClaim(t, store, serial)
					return
				}
				if killed {
					t.Fatalf("emu kill sent without a proven port owner (err=%v)", err)
				}
				if errcode.CodeOf(err) != errcode.PolicyDenied {
					t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
				}
				if _, ok, _ := store.Get(emulatorOwnershipKind, serial); !ok {
					t.Fatal("record deleted on a refused stop")
				}
			})
		}
	}
}

// Finding 18 at boot: the launched child reports the right AVD and boot_completed, but the console port is held by
// another process (the same AVD started elsewhere). Boot success is refused, no "emu kill" goes to that console,
// and the child is killed through its own handle.
func TestEmulatorStartRefusesUnprovenPortOwner(t *testing.T) {
	wantPort := firstFreeEvenPort(t)
	serial := fmt.Sprintf("emulator-%d", wantPort)
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("fahis-api-34\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			return devicesBelow(wantPort), nil, nil
		case argsHave(args, "getprop"):
			return []byte("1\n"), nil, nil
		case argsHave(args, "avd", "name"):
			return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, pollInterval: time.Millisecond,
		stopTimeout: 2 * time.Second, stopPoll: 5 * time.Millisecond,
		ports:  listensOn(os.Getpid(), wantPort), // someone else owns the console port
		Launch: func(string, []string, []string) (*os.Process, error) { return child, nil }}
	_, err := emu.StartAVD(context.Background(), "fahis-api-34", false, 5*time.Second)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if fake.count(isEmuKill) != 0 {
		t.Fatalf("emu kill sent to a console the child is not proven to own: %v", fake.snapshot())
	}
	assertChildGone(t, child)
	assertNoRecordOrClaim(t, store, serial)
}
