package android

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// allocatedBy returns the bytes allocated while fn runs.
func allocatedBy(fn func()) uint64 {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// encodeAliasedUTF16Pool builds a UTF-16 string pool whose first `aliases` entries all point at one entry of
// hugeChars characters, followed by the given small strings.
func encodeAliasedUTF16Pool(hugeChars, aliases int, small []string) []byte {
	var data bytes.Buffer
	_ = binary.Write(&data, binary.LittleEndian, uint16(0x8000|(hugeChars>>16)))
	_ = binary.Write(&data, binary.LittleEndian, uint16(hugeChars&0xFFFF))
	for i := 0; i < hugeChars; i++ {
		_ = binary.Write(&data, binary.LittleEndian, uint16('A'))
	}
	_ = binary.Write(&data, binary.LittleEndian, uint16(0))
	offsets := make([]uint32, 0, aliases+len(small))
	for i := 0; i < aliases; i++ {
		offsets = append(offsets, 0)
	}
	for _, s := range small {
		offsets = append(offsets, uint32(data.Len()))
		writeUTF16Len(&data, len(s))
		for _, u := range s {
			_ = binary.Write(&data, binary.LittleEndian, uint16(u))
		}
		_ = binary.Write(&data, binary.LittleEndian, uint16(0))
	}
	for data.Len()%4 != 0 {
		data.WriteByte(0)
	}
	headerSize := 28
	stringsStart := headerSize + 4*len(offsets)
	var buf bytes.Buffer
	writeChunkHeader(&buf, chunkTypeStringPool, uint16(headerSize), uint32(stringsStart+data.Len()))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(offsets)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // styles
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // flags: UTF-16
	_ = binary.Write(&buf, binary.LittleEndian, uint32(stringsStart))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	for _, o := range offsets {
		_ = binary.Write(&buf, binary.LittleEndian, o)
	}
	buf.Write(data.Bytes())
	return buf.Bytes()
}

// Finding 5: the review's reproduction. 400 elements named by one 128-Ki-character UTF-16 entry used to decode
// that entry 400 times (about 1.17 GB allocated). Each pool entry is now decoded once.
func TestParseAXMLRepeatedLargeReferencesAreDecodedOnce(t *testing.T) {
	const hugeChars = 128 << 10
	// Pool: 0 = huge, 1 = manifest, 2 = package, 3 = com.example.probe
	pool := encodeAliasedUTF16Pool(hugeChars, 1, []string{"manifest", "package", "com.example.probe"})
	root := encodeStartElementChunk(1, []testAXMLAttr{{ns: resNullIndex, name: 2, rawValue: 3, dataType: resTypeString, data: 3}})

	t.Run("before the root", func(t *testing.T) {
		chunks := [][]byte{pool}
		for i := 0; i < 400; i++ {
			chunks = append(chunks, encodeStartElementChunk(0, nil), encodeEndElementChunk(0))
		}
		chunks = append(chunks, root, encodeEndElementChunk(1))
		doc := wrapXMLChunks(chunks...)
		var err error
		alloc := allocatedBy(func() { _, err = parseAXML(doc) })
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("err = %v, want INVALID_INPUT (the root must be <manifest>)", err)
		}
		if alloc > 16<<20 {
			t.Fatalf("allocated %d bytes, want < 16 MiB", alloc)
		}
	})
	t.Run("under the root", func(t *testing.T) {
		chunks := [][]byte{pool, root}
		for i := 0; i < 400; i++ {
			chunks = append(chunks, encodeStartElementChunk(0, nil), encodeEndElementChunk(0))
		}
		chunks = append(chunks, encodeEndElementChunk(1))
		doc := wrapXMLChunks(chunks...)
		var (
			info APKInfo
			err  error
		)
		alloc := allocatedBy(func() { info, err = parseAXML(doc) })
		if err != nil || info.Package != "com.example.probe" {
			t.Fatalf("parseAXML = %+v, %v", info, err)
		}
		if alloc > 16<<20 {
			t.Fatalf("allocated %d bytes, want < 16 MiB", alloc)
		}
	})
}

// Finding 5: overlapping/aliased pool offsets are charged per entry against the decoded-byte budget.
func TestParseAXMLAliasedPoolEntriesHitBudget(t *testing.T) {
	const hugeChars = 128 << 10 // 256 KiB of UTF-16 per alias: 17 aliases exceed 4 MiB
	pool := encodeAliasedUTF16Pool(hugeChars, 64, []string{"manifest", "package", "com.example.probe"})
	root := encodeStartElementChunk(64, []testAXMLAttr{{ns: resNullIndex, name: 65, rawValue: 66, dataType: resTypeString, data: 66}})
	doc := wrapXMLChunks(pool, root, encodeEndElementChunk(64))
	var err error
	alloc := allocatedBy(func() { _, err = parseAXML(doc) })
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("err = %v, want INVALID_INPUT for the decoded-string limit", err)
	}
	if alloc > 16<<20 {
		t.Fatalf("allocated %d bytes, want < 16 MiB", alloc)
	}
}

func TestParseAXMLAttributeLimit(t *testing.T) {
	pool := encodeStringPoolChunk([]string{"manifest", "package", "com.example.app", "a"}, true)
	root := encodeStartElementChunk(0, []testAXMLAttr{{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2}})
	attrs := make([]testAXMLAttr, 4096)
	for i := range attrs {
		attrs[i] = testAXMLAttr{ns: resNullIndex, name: 3, rawValue: resNullIndex, dataType: resTypeIntDec, data: 1}
	}
	chunks := [][]byte{pool, root}
	for i := 0; i < 17; i++ { // 17 * 4096 > 65,536
		chunks = append(chunks, encodeStartElementChunk(3, attrs), encodeEndElementChunk(3))
	}
	chunks = append(chunks, encodeEndElementChunk(0))
	_, err := parseAXML(wrapXMLChunks(chunks...))
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "attribute") {
		t.Fatalf("err = %v, want the attribute limit", err)
	}
}

// Finding 15: success requires the whole document to be valid, not just the <manifest> start element.
func TestParseAXMLValidatesWholeDocument(t *testing.T) {
	strs := []string{"manifest", "package", "com.example.probe", "application"}
	pool := encodeStringPoolChunk(strs, true)
	root := encodeStartElementChunk(0, []testAXMLAttr{{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2}})
	end := encodeEndElementChunk(0)

	// An invalid (unreferenced) UTF-8 pool entry: its length says 5 but no NUL terminator follows.
	badPool := encodeStringPoolChunk(append(append([]string(nil), strs...), "zzzzz"), true)
	idx := bytes.LastIndex(badPool, []byte("zzzzz\x00"))
	badPool[idx+5] = 'z'

	corruptTail := func() []byte {
		doc := wrapXMLChunks(pool, root, end)
		doc = append(doc, 0xAA, 0xBB, 0xCC, 0xDD)
		binary.LittleEndian.PutUint32(doc[4:8], uint32(len(doc)))
		return doc
	}()
	trailingOutside := append(wrapXMLChunks(pool, root, end), 0x00, 0x00, 0x00, 0x00)

	cases := map[string][]byte{
		"corrupt tail chunk":          corruptTail,
		"bytes after the XML chunk":   trailingOutside,
		"invalid unreferenced pool":   wrapXMLChunks(badPool, root, end),
		"missing end element":         wrapXMLChunks(pool, root),
		"mismatched end element":      wrapXMLChunks(pool, root, encodeEndElementChunk(3)),
		"second root element":         wrapXMLChunks(pool, root, end, encodeStartElementChunk(3, nil), encodeEndElementChunk(3)),
		"end without start":           wrapXMLChunks(pool, end, root, end),
		"element before string pool":  wrapXMLChunks(root, pool, end),
		"two string pools":            wrapXMLChunks(pool, pool, root, end),
		"unbalanced namespace":        wrapXMLChunks(pool, encodeNamespaceChunk(chunkTypeStartNamespace, 0, 1), root, end),
		"root is not manifest":        wrapXMLChunks(pool, encodeStartElementChunk(3, nil), encodeEndElementChunk(3)),
		"attribute name out of range": wrapXMLChunks(pool, encodeStartElementChunk(0, []testAXMLAttr{{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2}, {ns: resNullIndex, name: 99, rawValue: resNullIndex, dataType: resTypeIntDec}}), end),
		"child references bad string": wrapXMLChunks(pool, root, encodeStartElementChunk(77, nil), encodeEndElementChunk(77), end),
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			info, err := parseAXML(doc)
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("parseAXML = %+v, %v; want INVALID_INPUT", info, err)
			}
		})
	}
	// The well-formed document still parses.
	if info, err := parseAXML(wrapXMLChunks(pool, root, encodeStartElementChunk(3, nil), encodeEndElementChunk(3), end)); err != nil || info.Package != "com.example.probe" {
		t.Fatalf("valid document: %+v, %v", info, err)
	}
}

func writeZipEntries(t *testing.T, n int, comment string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "many.apk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(buildTestAXML("com.example.zip", "1", 1, true))
	for i := 1; i < n; i++ {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("res/%06d", i), Method: zip.Store, Comment: comment}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// Finding 6: an archive with far more central-directory records than allowed is rejected before archive/zip
// allocates per record.
func TestReadAPKInfoRejectsHugeCentralDirectoryCheaply(t *testing.T) {
	p := writeZipEntries(t, 20000, "")
	var err error
	alloc := allocatedBy(func() { _, err = ReadAPKInfo(p) })
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v, want INVALID_INPUT", err)
	}
	if alloc > 1<<20 {
		t.Fatalf("allocated %d bytes before rejecting, want < 1 MiB", alloc)
	}
}

// Finding 6: records are counted from the directory itself, not from the EOCD's advertised count.
func TestReadAPKInfoCountsRealRecordsNotEOCD(t *testing.T) {
	p := writeZipEntries(t, maxAPKEntries+1, "")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	eocd := bytes.LastIndex(b, []byte{0x50, 0x4b, 0x05, 0x06})
	binary.LittleEndian.PutUint16(b[eocd+8:], 1)  // entries on this disk
	binary.LittleEndian.PutUint16(b[eocd+10:], 1) // total entries
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAPKInfo(p); errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "entries") {
		t.Fatalf("err = %v, want the entry limit", err)
	}
}

// Finding 6: cumulative central-directory metadata is bounded even with few records.
func TestReadAPKInfoRejectsOversizedDirectoryMetadata(t *testing.T) {
	p := writeZipEntries(t, 24, strings.Repeat("c", 60000)) // about 1.4 MB of comments
	if _, err := ReadAPKInfo(p); errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "central directory") {
		t.Fatalf("err = %v, want the central-directory size limit", err)
	}
}

func TestReadAPKInfoAcceptsOrdinaryArchive(t *testing.T) {
	p := writeZipEntries(t, 50, "")
	info, err := ReadAPKInfo(p)
	if err != nil || info.Package != "com.example.zip" {
		t.Fatalf("ReadAPKInfo = %+v, %v", info, err)
	}
}
