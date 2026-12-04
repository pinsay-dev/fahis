package android

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// maxProofOutput bounds what a port-owner proof reads from lsof, netstat or a /proc/net table.
const maxProofOutput = 16 << 20

// portProver proves that a process listens on the TCP endpoint 127.0.0.1:<port>: the OS-backed association between a recorded
// emulator process and the console port its serial names. The zero value uses the host OS's tools.
type portProver struct {
	// goos selects the method; "" -> runtime.GOOS. darwin: lsof; linux: /proc; windows: netstat. Anything else is
	// unverifiable.
	goos string
	// run executes a tool and returns its stdout; nil -> os/exec with the tool's absolute path.
	run func(ctx context.Context, name string, args []string) ([]byte, error)
	// procRoot is the proc filesystem root on linux; "" -> /proc.
	procRoot string
}

// verify returns nil only when process pid is proven to listen on 127.0.0.1:port (darwin and linux: or on the IPv4
// wildcard 0.0.0.0:port, which serves 127.0.0.1 too). Anything else, including a listener on another address or IP
// family and a proof that cannot be made, is POLICY_DENIED (a cancelled ctx is returned as is).
func (p portProver) verify(ctx context.Context, pid int32, port int) error {
	if pid <= 0 || port <= 0 || port > 65535 {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("cannot prove pid %d listens on port %d", pid, port))
	}
	goos := p.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	var err error
	switch goos {
	case "darwin":
		err = p.verifyLsof(ctx, pid, port)
	case "linux":
		err = p.verifyProc(pid, port)
	case "windows":
		err = p.verifyNetstat(ctx, pid, port)
	default:
		err = fmt.Errorf("no port-owner proof on %s", goos)
	}
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("emulator pid %d is not proven to listen on console port %d", pid, port), err)
}

func (p portProver) runTool(ctx context.Context, name string, args []string) ([]byte, error) {
	if p.run != nil {
		return p.run(ctx, name, args)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout limitedBuffer
	stdout.max = maxProofOutput
	cmd.Stdout = &stdout
	err := cmd.Run()
	if stdout.over {
		return nil, fmt.Errorf("%s output exceeds %d bytes", filepath.Base(name), maxProofOutput)
	}
	return stdout.Bytes(), err
}

// verifyLsof (macOS): `lsof -nP -a -p <pid> -iTCP:<port> -sTCP:LISTEN -F ptn` lists that process's listening TCP
// sockets on port as machine-readable fields: one "p<pid>" line, then per socket "f<fd>", "t<IPv4|IPv6>" and
// "n<local endpoint>". The port selector does not constrain the address, so each socket's endpoint is checked: only
// an IPv4 socket on 127.0.0.1:<port> or on the IPv4 wildcard *:<port> proves the console endpoint. The emulator
// console binds 127.0.0.1; the IPv4 wildcard also accepts connections to 127.0.0.1, so it serves that endpoint too.
// lsof prints the IPv6 wildcard as *:<port> as well, which is why the type must be IPv4: an IPv6 socket (::1, ::,
// or anything else) and an IPv4 socket on any other address (127.0.0.2, 10.0.0.2) are refused.
func (p portProver) verifyLsof(ctx context.Context, pid int32, port int) error {
	out, err := p.runTool(ctx, "/usr/sbin/lsof", []string{"-nP", "-a", "-p", strconv.Itoa(int(pid)), "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-F", "ptn"})
	if err != nil {
		return fmt.Errorf("lsof: no listener: %w", err)
	}
	return lsofProves(out, pid, port)
}

// lsofProves checks `lsof -F ptn` output (see verifyLsof). Any line it does not expect is refused.
func lsofProves(out []byte, pid int32, port int) error {
	wantPID := "p" + strconv.Itoa(int(pid))
	p := strconv.Itoa(port)
	loopback, wildcard := "127.0.0.1:"+p, "*:"+p
	var (
		seenPID, inFile, proven bool
		typ, name               string
		sockets                 int
	)
	closeFile := func() {
		if inFile && typ == "IPv4" && (name == loopback || name == wildcard) {
			proven = true
		}
		inFile, typ, name = false, "", ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			if line != wantPID || seenPID {
				return fmt.Errorf("lsof reported process %q", line)
			}
			seenPID = true
		case 'f':
			if !seenPID {
				return fmt.Errorf("lsof reported %q before the process", line)
			}
			closeFile()
			inFile = true
			sockets++
		case 't', 'n':
			if !inFile {
				return fmt.Errorf("lsof reported %q outside a file", line)
			}
			if line[0] == 't' {
				typ = line[1:]
			} else {
				name = line[1:]
			}
		default:
			return fmt.Errorf("lsof reported unexpected field %q", line)
		}
	}
	closeFile()
	if proven {
		return nil
	}
	if sockets == 0 {
		return errors.New("lsof reported no listener")
	}
	return fmt.Errorf("lsof reported no IPv4 listener on %s or %s", loopback, wildcard)
}

// verifyNetstat (Windows): a `netstat -ano -p TCP` row "TCP 127.0.0.1:<port> <remote> LISTENING <pid>".
func (p portProver) verifyNetstat(ctx context.Context, pid int32, port int) error {
	root := os.Getenv("SystemRoot")
	if p.run == nil && root == "" {
		return errors.New("SystemRoot is not set")
	}
	out, err := p.runTool(ctx, filepath.Join(root, "System32", "netstat.exe"), []string{"-ano", "-p", "TCP"})
	if err != nil {
		return fmt.Errorf("netstat: %w", err)
	}
	local := "127.0.0.1:" + strconv.Itoa(port)
	want := strconv.Itoa(int(pid))
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 5 && strings.EqualFold(f[0], "TCP") && f[1] == local && f[3] == "LISTENING" && f[4] == want {
			return nil
		}
	}
	return fmt.Errorf("netstat lists no LISTENING row for %s with pid %d", local, pid)
}

// verifyProc (Linux): a socket inode held open by <procRoot>/<pid>/fd that <procRoot>/net/tcp or tcp6 lists in
// LISTEN state (0A) on the console endpoint. The kernel prints each local address as 32-bit words in the host's
// byte order, so they are decoded with binary.NativeEndian (one word for tcp, four for tcp6) and the decoded address
// compared; the opposite-endian spelling of 127.0.0.1 is another address and never accepted. tcp accepts 127.0.0.1
// and the IPv4 wildcard 0.0.0.0 (it also accepts connections to 127.0.0.1; same rule as macOS). tcp6 accepts only
// the v4-mapped ::ffff:127.0.0.1: an IPv6 wildcard (::) serves 127.0.0.1 only when IPV6_V6ONLY is off, which
// /proc does not show, so it is refused.
func (p portProver) verifyProc(pid int32, port int) error {
	root := p.procRoot
	if root == "" {
		root = "/proc"
	}
	fdDir := filepath.Join(root, strconv.Itoa(int(pid)), "fd")
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return fmt.Errorf("read %s: %w", fdDir, err)
	}
	inodes := make(map[string]bool)
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, e.Name()))
		if err != nil {
			continue // closed since the listing
		}
		if ino, ok := strings.CutPrefix(target, "socket:["); ok && strings.HasSuffix(ino, "]") {
			inodes[strings.TrimSuffix(ino, "]")] = true
		}
	}
	if len(inodes) == 0 {
		return fmt.Errorf("pid %d holds no sockets", pid)
	}
	for _, table := range []string{"tcp", "tcp6"} {
		found, err := procTableListens(filepath.Join(root, "net", table), table == "tcp6", port, inodes)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if found {
			return nil
		}
	}
	return fmt.Errorf("pid %d has no socket listening on 127.0.0.1:%d", pid, port)
}

// procTableListens reports whether a /proc/net/tcp{,6} table has a LISTEN row on the console endpoint (see
// verifyProc) whose inode is in inodes. Columns: sl local_address rem_address st tx_queue:rx_queue tr:tm->when
// retrnsmt uid timeout inode.
func procTableListens(path string, v6 bool, port int, inodes map[string]bool) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxProofOutput))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue // header
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 || fields[3] != "0A" || !inodes[fields[9]] {
			continue
		}
		addr, p, ok := procLocalAddr(fields[1], v6)
		if ok && p == port && consoleAddr(addr, v6) {
			return true, nil
		}
	}
	return false, sc.Err()
}

// procLocalAddr decodes a /proc/net/tcp{,6} local_address "<hex words>:<hex port>": the address is 1 (tcp) or 4
// (tcp6) 32-bit words printed in host byte order, the port a 16-bit number.
func procLocalAddr(s string, v6 bool) (netip.Addr, int, bool) {
	hexAddr, hexPort, ok := strings.Cut(s, ":")
	words := 1
	if v6 {
		words = 4
	}
	if !ok || len(hexAddr) != 8*words || len(hexPort) != 4 {
		return netip.Addr{}, 0, false
	}
	port, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	var raw [16]byte
	for i := 0; i < words; i++ {
		w, err := strconv.ParseUint(hexAddr[8*i:8*i+8], 16, 32)
		if err != nil {
			return netip.Addr{}, 0, false
		}
		binary.NativeEndian.PutUint32(raw[4*i:], uint32(w))
	}
	if v6 {
		return netip.AddrFrom16(raw), int(port), true
	}
	return netip.AddrFrom4([4]byte(raw[:4])), int(port), true
}

// consoleAddr reports whether a decoded listening address serves 127.0.0.1 (see verifyProc).
func consoleAddr(a netip.Addr, v6 bool) bool {
	loopback := netip.AddrFrom4([4]byte{127, 0, 0, 1})
	if v6 {
		return a.Is4In6() && a.Unmap() == loopback
	}
	return a == loopback || a == netip.IPv4Unspecified()
}

// limitedBuffer keeps at most max bytes and records that more were written.
type limitedBuffer struct {
	bytes.Buffer
	max  int
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.over = true
		return 0, errors.New("output limit exceeded")
	}
	return b.Buffer.Write(p)
}
