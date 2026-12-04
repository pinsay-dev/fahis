package android

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// prefixedDirectoryZIP builds the fix-pass reviewer's archive: `prefix` bytes, then n empty central-directory
// headers, then an EOCD whose directory offset is 0 (relative to the archive proper, as in a self-extractor).
func prefixedDirectoryZIP(prefix, n int) []byte {
	var b bytes.Buffer
	b.Write(make([]byte, prefix))
	hdr := make([]byte, centralDirHeaderLen)
	binary.LittleEndian.PutUint32(hdr, centralDirSignature)
	for i := 0; i < n; i++ {
		b.Write(hdr)
	}
	end := make([]byte, eocdLen)
	binary.LittleEndian.PutUint32(end, eocdSignature)
	binary.LittleEndian.PutUint16(end[8:], uint16(n))
	binary.LittleEndian.PutUint16(end[10:], uint16(n))
	binary.LittleEndian.PutUint32(end[12:], uint32(centralDirHeaderLen*n))
	b.Write(end)
	return b.Bytes()
}

// T14c finding 2: bytes before the first local header relocate archive/zip's directory; the preflight must not be
// bypassed by them, and rejection must stay cheap.
func TestReadAPKInfoRejectsPrefixedArchiveCheaply(t *testing.T) {
	for _, n := range []int{10001, 100001} {
		data := prefixedDirectoryZIP(64, n)
		if err := preflightCentralDirectory(bytes.NewReader(data), int64(len(data))); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("n=%d: preflight err=%v, want INVALID_INPUT", n, err)
		}
		p := filepath.Join(t.TempDir(), "prefixed.apk")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		var readErr error
		alloc := allocatedBy(func() { _, readErr = ReadAPKInfo(p) })
		if errcode.CodeOf(readErr) != errcode.InvalidInput {
			t.Fatalf("n=%d: ReadAPKInfo err=%v, want INVALID_INPUT", n, readErr)
		}
		if alloc >= 1<<20 {
			t.Fatalf("n=%d: rejection allocated %d bytes, want < 1 MiB", n, alloc)
		}
	}
}

// A real APK with bytes prepended (self-extractor style, offsets left relative) is rejected; the same archive
// without the prefix is read.
func TestReadAPKInfoRejectsPrefixedRealAPK(t *testing.T) {
	plain := writeTestAPK(t, buildTestAXML("com.example.app", "1.0", 1, true))
	if _, err := ReadAPKInfo(plain); err != nil {
		t.Fatalf("plain APK: %v", err)
	}
	raw, err := os.ReadFile(plain)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "sfx.apk")
	if err := os.WriteFile(p, append(bytes.Repeat([]byte{0x90}, 512), raw...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAPKInfo(p); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("prefixed APK: err=%v, want INVALID_INPUT", err)
	}
}

// T14c finding 3: every pool entry's encoding is validated, referenced or not, and namespace chunks must nest.
func TestParseAXMLStrictPoolsAndNamespaces(t *testing.T) {
	strs := []string{"manifest", "package", "com.example.probe", "prefix", "uriA", "uriB", "unused"}
	root := encodeStartElementChunk(0, []testAXMLAttr{{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2}})
	end := encodeEndElementChunk(0)

	utf8Pool := encodeStringPoolChunk(strs, true)
	badUTF8 := append([]byte(nil), utf8Pool...)
	idx := bytes.Index(badUTF8, []byte("unused"))
	if idx < 0 {
		t.Fatal("no unused string")
	}
	badUTF8[idx] = 0xff

	utf16Pool := encodeStringPoolChunk(strs, false)
	badUTF16 := append([]byte(nil), utf16Pool...)
	idx = bytes.Index(badUTF16, []byte{'u', 0, 'n', 0, 'u', 0, 's', 0})
	if idx < 0 {
		t.Fatal("no unused UTF-16 string")
	}
	binary.LittleEndian.PutUint16(badUTF16[idx:], 0xD800) // a lone high surrogate

	ns := func(typ uint16, prefix, uri uint32) []byte { return encodeNamespaceChunk(typ, prefix, uri) }
	child := encodeStartElementChunk(1, nil)
	childEnd := encodeEndElementChunk(1)

	bad := map[string][]byte{
		"invalid unreferenced UTF8":             wrapXMLChunks(badUTF8, root, end),
		"unpaired surrogate unreferenced UTF16": wrapXMLChunks(badUTF16, root, end),
		"mismatched namespace end uri":          wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), root, end, ns(chunkTypeEndNamespace, 3, 5)),
		"mismatched namespace end prefix":       wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), root, end, ns(chunkTypeEndNamespace, 6, 4)),
		"namespaces closed out of order":        wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), ns(chunkTypeStartNamespace, 6, 5), root, end, ns(chunkTypeEndNamespace, 3, 4), ns(chunkTypeEndNamespace, 6, 5)),
		"namespace open at document end":        wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), root, end),
		"namespace outlives its element":        wrapXMLChunks(utf8Pool, root, ns(chunkTypeStartNamespace, 3, 4), child, childEnd, end, ns(chunkTypeEndNamespace, 3, 4)),
		"namespace end without start":           wrapXMLChunks(utf8Pool, root, end, ns(chunkTypeEndNamespace, 3, 4)),
	}
	for name, doc := range bad {
		if info, err := parseAXML(doc); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: package=%q err=%v, want INVALID_INPUT", name, info.Package, err)
		}
	}

	good := map[string][]byte{
		"utf8 pool":            wrapXMLChunks(utf8Pool, root, end),
		"utf16 pool":           wrapXMLChunks(utf16Pool, root, end),
		"namespace around":     wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), root, end, ns(chunkTypeEndNamespace, 3, 4)),
		"nested namespaces":    wrapXMLChunks(utf8Pool, ns(chunkTypeStartNamespace, 3, 4), ns(chunkTypeStartNamespace, 6, 5), root, end, ns(chunkTypeEndNamespace, 6, 5), ns(chunkTypeEndNamespace, 3, 4)),
		"namespace in child":   wrapXMLChunks(utf8Pool, root, ns(chunkTypeStartNamespace, 3, 4), child, childEnd, ns(chunkTypeEndNamespace, 3, 4), end),
		"utf16 surrogate pair": wrapXMLChunks(encodeStringPoolChunk([]string{"manifest", "package", "com.example.probe", "\U0001F600"}, false), root, end),
	}
	for name, doc := range good {
		info, err := parseAXML(doc)
		if err != nil || info.Package != "com.example.probe" {
			t.Errorf("%s: package=%q err=%v", name, info.Package, err)
		}
	}
}
