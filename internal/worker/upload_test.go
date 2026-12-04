package worker

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// testAPK builds a minimal APK (a zip holding a binary AndroidManifest.xml) for package pkg.
func testAPK(t *testing.T, pkg string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(testAXML(pkg)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const (
	axmlPool      = 0x0001
	axmlXML       = 0x0003
	axmlStartNS   = 0x0100
	axmlEndNS     = 0x0101
	axmlStartElem = 0x0102
	axmlEndElem   = 0x0103
	axmlResMap    = 0x0180
	axmlNull      = 0xFFFFFFFF
)

func le(buf *bytes.Buffer, v ...any) {
	for _, x := range v {
		_ = binary.Write(buf, binary.LittleEndian, x)
	}
}

func chunk(typ, header uint16, size uint32) *bytes.Buffer {
	b := &bytes.Buffer{}
	le(b, typ, header, size)
	return b
}

// testAXML is a manifest element with package, versionName and versionCode attributes (UTF-16 string pool).
func testAXML(pkg string) []byte {
	strs := []string{"android", "http://schemas.android.com/apk/res/android", "manifest", "package", "versionName", "versionCode", pkg, "1.0"}
	var data bytes.Buffer
	offs := make([]uint32, len(strs))
	for i, s := range strs {
		offs[i] = uint32(data.Len())
		u := utf16.Encode([]rune(s))
		le(&data, uint16(len(u)))
		for _, c := range u {
			le(&data, c)
		}
		le(&data, uint16(0))
	}
	for data.Len()%4 != 0 {
		data.WriteByte(0)
	}
	start := uint32(28 + len(strs)*4)
	pool := chunk(axmlPool, 28, start+uint32(data.Len()))
	le(pool, uint32(len(strs)), uint32(0), uint32(0), start, uint32(0))
	for _, o := range offs {
		le(pool, o)
	}
	pool.Write(data.Bytes())

	resmap := chunk(axmlResMap, 8, 8+8)
	le(resmap, uint32(0x0101021b), uint32(0x0101021c))
	ns := func(typ uint16) []byte {
		b := chunk(typ, 16, 24)
		le(b, uint32(1), uint32(axmlNull), uint32(0), uint32(1))
		return b.Bytes()
	}
	type attr struct {
		ns, name, raw uint32
		typ           uint8
		data          uint32
	}
	attrs := []attr{
		{axmlNull, 3, 6, 0x03, 6},
		{1, 4, 7, 0x03, 7},
		{1, 5, axmlNull, 0x10, 1},
	}
	elem := chunk(axmlStartElem, 16, uint32(16+20+len(attrs)*20))
	le(elem, uint32(1), uint32(axmlNull), uint32(axmlNull), uint32(2), uint16(20), uint16(20), uint16(len(attrs)), uint16(0), uint16(0), uint16(0))
	for _, a := range attrs {
		le(elem, a.ns, a.name, a.raw, uint16(8), uint8(0), a.typ, a.data)
	}
	end := chunk(axmlEndElem, 16, 24)
	le(end, uint32(1), uint32(axmlNull), uint32(axmlNull), uint32(2))

	parts := [][]byte{pool.Bytes(), resmap.Bytes(), ns(axmlStartNS), elem.Bytes(), end.Bytes(), ns(axmlEndNS)}
	total := 8
	for _, p := range parts {
		total += len(p)
	}
	out := chunk(axmlXML, 8, uint32(total))
	for _, p := range parts {
		out.Write(p)
	}
	return out.Bytes()
}

func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (e *testEnv) put(c *http.Client, sha string, body []byte) (int, Envelope) {
	return e.do(c, "PUT", "/v1/artifacts/"+sha, body)
}

func TestUploadVerify(t *testing.T) {
	e := newEnv(t, func(p *Policy, _ *Config) { p.MaxArtifactBytes = 4096 })
	c := e.client("ctl-a")
	uploads := filepath.Join(e.home, "worker", "uploads")
	leftovers := func() []string {
		ents, _ := os.ReadDir(uploads)
		var names []string
		for _, en := range ents {
			names = append(names, en.Name())
		}
		return names
	}

	good := testAPK(t, demoApp)
	sum := sumHex(good)

	// hash mismatch
	st, env := e.put(c, strings.Repeat("0", 64), good)
	wantDenied(t, "hash mismatch", st, env, 400, "INVALID_INPUT")
	// bad path
	st, env = e.put(c, "ABC", good)
	wantDenied(t, "bad sha path", st, env, 400, "INVALID_INPUT")
	// too large
	big := bytes.Repeat([]byte{1}, 5000)
	st, env = e.put(c, sumHex(big), big)
	wantDenied(t, "too large", st, env, 413, "INVALID_INPUT")
	// not an APK
	junk := []byte("this is not an apk")
	st, env = e.put(c, sumHex(junk), junk)
	wantDenied(t, "not an APK", st, env, 400, "INVALID_INPUT")
	// disallowed package
	evil := testAPK(t, "evil.app")
	st, env = e.put(c, sumHex(evil), evil)
	wantDenied(t, "disallowed package", st, env, 403, "POLICY_DENIED")
	if l := leftovers(); len(l) != 0 {
		t.Fatalf("rejected uploads left files behind: %v", l)
	}

	// unlisted client
	st, env = e.put(e.client("intruder"), sum, good)
	wantDenied(t, "unlisted client", st, env, 403, "POLICY_DENIED")

	// good, and idempotent
	for i := 0; i < 2; i++ {
		st, env = e.put(c, sum, good)
		if st != 200 || !env.OK {
			t.Fatalf("upload %d: %d %+v", i, st, env.Error)
		}
		var up Upload
		_ = jsonUnmarshal(env.Data, &up)
		if up.SHA256 != sum || up.Size != int64(len(good)) || up.AppID != demoApp || up.Platform != "android" {
			t.Fatalf("upload data %+v", up)
		}
	}
	stored := filepath.Join(uploads, sum+".apk")
	if got, err := os.ReadFile(stored); err != nil || !bytes.Equal(got, good) {
		t.Fatalf("stored file: %v", err)
	}
	if runtimeIsUnix() {
		if st, _ := os.Stat(stored); st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode().Perm())
		}
	}
	if l := leftovers(); len(l) != 1 {
		t.Fatalf("uploads dir holds %v", l)
	}
}

func TestUploadNeedsContentLength(t *testing.T) {
	e := newEnv(t, nil)
	good := testAPK(t, demoApp)
	req, _ := http.NewRequest("PUT", e.ts.URL+"/v1/artifacts/"+sumHex(good), chunkedBody(good))
	req.ContentLength = -1
	resp, err := e.client("ctl-a").Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusLengthRequired {
		t.Fatalf("status %d, want 411", resp.StatusCode)
	}
}
