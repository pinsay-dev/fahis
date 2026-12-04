package webos

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type arMember struct {
	name string
	data []byte
}

// buildAR makes an ar archive; headers follow the 60-byte layout.
func buildAR(members []arMember) []byte {
	var b bytes.Buffer
	b.WriteString("!<arch>\n")
	for _, m := range members {
		fmt.Fprintf(&b, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name+"/", 0, 0, 0, "100644", len(m.data))
		b.Write(m.data)
		if len(m.data)%2 == 1 {
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

func tarGZ(files map[string]string, order ...string) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for _, name := range order {
		body := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}); err != nil {
			panic(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			panic(err)
		}
	}
	if err := tw.Close(); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// demoAppID is the id the demo web app declares in its appinfo.json.
func demoAppID(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../../examples/demo-web/packaging/webos/appinfo.json")
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &info); err != nil || info.ID == "" {
		t.Fatalf("appinfo: %v %q", err, b)
	}
	return info.ID
}

func controlFile(pkg string) string {
	return "Package: " + pkg + "\nVersion: 0.1.0\nSection: misc\nPriority: optional\nArchitecture: all\nInstalled-Size: 4\nMaintainer: N/A <nobody@example.com>\nDescription: Fahis demo\n webOS app\n"
}

func defaultIPK(pkg string) []byte {
	ctl := tarGZ(map[string]string{"./control": controlFile(pkg)}, "./control")
	return buildAR([]arMember{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", ctl}, {"data.tar.gz", []byte("data")}})
}

func writeIPK(t *testing.T, dir, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIPKIdentityOK(t *testing.T) {
	id := demoAppID(t)
	p := writeIPK(t, t.TempDir(), "a.ipk", defaultIPK(id))
	got, err := ReadIPKIdentity(p)
	if err != nil || got != (IPKIdentity{Package: id, Version: "0.1.0"}) {
		t.Fatalf("got %+v err=%v", got, err)
	}
}

func TestIPKControlWithoutDotSlashAndOddSizes(t *testing.T) {
	ctl := tarGZ(map[string]string{"data/x": "1", "control": controlFile("dev.a.b")}, "data/x", "control")
	b := buildAR([]arMember{{"debian-binary", []byte("2.0\n")}, {"control.tar.gz", ctl}, {"data.tar.gz", []byte("odd")}})
	got, err := ReadIPKIdentity(writeIPK(t, t.TempDir(), "a.ipk", b))
	if err != nil || got.Package != "dev.a.b" {
		t.Fatalf("got %+v err=%v", got, err)
	}
}

func TestIPKRejections(t *testing.T) {
	ctlOK := tarGZ(map[string]string{"./control": controlFile("dev.a.b")}, "./control")
	members := func(ms ...arMember) []byte { return buildAR(ms) }
	deb := arMember{"debian-binary", []byte("2.0\n")}
	data := arMember{"data.tar.gz", []byte("d")}
	many := []arMember{deb, {"control.tar.gz", ctlOK}, data}
	for i := 0; i < 14; i++ {
		many = append(many, arMember{fmt.Sprintf("x%d", i), []byte("x")})
	}
	bigControl := tarGZ(map[string]string{"./control": controlFile("dev.a.b") + strings.Repeat("X-Pad: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", 20000)}, "./control")
	manyEntries := map[string]string{"./control": controlFile("dev.a.b")}
	order := []string{}
	for i := 0; i < 70; i++ {
		n := fmt.Sprintf("f%d", i)
		manyEntries[n] = "x"
		order = append(order, n)
	}
	order = append(order, "./control")
	valid := members(deb, arMember{"control.tar.gz", ctlOK}, data)
	oversize := append([]byte(nil), valid...)
	copy(oversize[8+48:8+58], fmt.Sprintf("%-10d", maxIPKMember+1)) // first member header claims 64 MiB + 1

	cases := []struct {
		name string
		data []byte
		code errcode.Code
	}{
		{"bad magic", append([]byte("!<arcg>\n"), valid[8:]...), errcode.InvalidInput},
		{"empty file", nil, errcode.InvalidInput},
		{"truncated header", valid[:8+30], errcode.InvalidInput},
		{"truncated member", valid[:len(valid)-10], errcode.InvalidInput},
		{"member over 64 MiB", oversize, errcode.ResourceLimit},
		{"too many members", members(many...), errcode.ResourceLimit},
		{"missing control.tar.gz", members(deb, data), errcode.InvalidInput},
		{"missing debian-binary", members(arMember{"control.tar.gz", ctlOK}, data), errcode.InvalidInput},
		{"missing data.tar.gz", members(deb, arMember{"control.tar.gz", ctlOK}), errcode.InvalidInput},
		{"control not gzip", members(deb, arMember{"control.tar.gz", []byte("plain")}, data), errcode.InvalidInput},
		{"no control file in tar", members(deb, arMember{"control.tar.gz", tarGZ(map[string]string{"./other": "x"}, "./other")}, data), errcode.InvalidInput},
		{"no Package field", members(deb, arMember{"control.tar.gz", tarGZ(map[string]string{"./control": "Version: 1.0.0\n"}, "./control")}, data), errcode.InvalidInput},
		{"no Version field", members(deb, arMember{"control.tar.gz", tarGZ(map[string]string{"./control": "Package: dev.a.b\n"}, "./control")}, data), errcode.InvalidInput},
		{"control over 1 MiB", members(deb, arMember{"control.tar.gz", bigControl}, data), errcode.ResourceLimit},
		{"more than 64 tar entries", members(deb, arMember{"control.tar.gz", tarGZ(manyEntries, order...)}, data), errcode.ResourceLimit},
		{"duplicate member", members(deb, deb, arMember{"control.tar.gz", ctlOK}, data), errcode.InvalidInput},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadIPKIdentity(writeIPK(t, t.TempDir(), "a.ipk", tc.data))
			wantCode(t, err, tc.code)
		})
	}
	if _, err := ReadIPKIdentity(filepath.Join(t.TempDir(), "missing.ipk")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("missing file: %v", err)
	}
}

func TestIPKFileOverCap(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.ipk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxIPKFile + 1); err != nil { // sparse
		t.Skip("sparse file unsupported:", err)
	}
	f.Close()
	_, err = ReadIPKIdentity(p)
	wantCode(t, err, errcode.ResourceLimit)
}

func TestParseControlFields(t *testing.T) {
	id, err := parseControl([]byte("package: dev.a.b\r\nDescription: x\n continued: Package: nope\nVERSION: 2.0.1\n\nPackage: ignored\n"))
	if err != nil || id != (IPKIdentity{"dev.a.b", "2.0.1"}) {
		t.Fatalf("%+v %v", id, err)
	}
	if _, err := parseControl([]byte("Package: a\nPackage: b\nVersion: 1\n")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("dup package: %v", err)
	}
	if _, err := parseControl([]byte("not a field\n")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("malformed: %v", err)
	}
}

func TestParseControlTarEntryLimit(t *testing.T) {
	for _, tc := range []struct {
		total int
		code  errcode.Code
	}{{63, ""}, {64, ""}, {65, errcode.ResourceLimit}} {
		files := map[string]string{"./control": controlFile("dev.a.b")}
		order := []string{"./control"}
		for i := 1; i < tc.total; i++ {
			n := fmt.Sprintf("f%d", i)
			files[n] = ""
			order = append(order, n)
		}
		_, err := parseControlTar(tarGZ(files, order...))
		if errcode.CodeOf(err) != tc.code {
			t.Errorf("%d entries: %v", tc.total, err)
		}
	}
}
