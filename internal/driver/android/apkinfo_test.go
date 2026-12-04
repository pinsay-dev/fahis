package android

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestReadAPKInfoUTF16AndUTF8(t *testing.T) {
	for _, tc := range []struct {
		name    string
		useUTF8 bool
	}{
		{name: "utf16", useUTF8: false},
		{name: "utf8", useUTF8: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			axml := buildTestAXML("com.example.fahis", "2.4.1", 42, tc.useUTF8)
			apkPath := writeTestAPK(t, axml)

			got, err := ReadAPKInfo(apkPath)
			if err != nil {
				t.Fatalf("ReadAPKInfo: %v", err)
			}
			want := APKInfo{
				Package:     "com.example.fahis",
				VersionName: "2.4.1",
				VersionCode: 42,
			}
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestReadAPKInfoArabicVersionName(t *testing.T) {
	const arabicVer = "١.٠ تجريبي"
	for _, tc := range []struct {
		name    string
		useUTF8 bool
	}{
		{name: "utf16", useUTF8: false},
		{name: "utf8", useUTF8: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			axml := buildTestAXML("dev.pinsay.demo", arabicVer, 100, tc.useUTF8)
			apkPath := writeTestAPK(t, axml)

			got, err := ReadAPKInfo(apkPath)
			if err != nil {
				t.Fatalf("ReadAPKInfo: %v", err)
			}
			if got.VersionName != arabicVer {
				t.Fatalf("VersionName = %q, want %q", got.VersionName, arabicVer)
			}
			if got.Package != "dev.pinsay.demo" || got.VersionCode != 100 {
				t.Fatalf("unexpected info: %+v", got)
			}
		})
	}
}

func TestParseAXMLVersionCodeHexAndRawVersionName(t *testing.T) {
	strs := []string{"manifest", "package", "versionName", "versionCode", "com.example.raw", "9.0-beta"}
	pool := encodeStringPoolChunk(strs, true)
	elem := encodeStartElementChunk(0, []testAXMLAttr{
		{ns: resNullIndex, name: 1, rawValue: 4, dataType: resTypeString, data: 4},
		{ns: resNullIndex, name: 2, rawValue: 5, dataType: 0x00, data: 0},
		{ns: resNullIndex, name: 3, rawValue: resNullIndex, dataType: resTypeIntHex, data: 0x10},
	})
	got, err := parseAXML(wrapXMLChunks(pool, elem, encodeEndElementChunk(0)))
	if err != nil {
		t.Fatalf("parseAXML: %v", err)
	}
	want := APKInfo{Package: "com.example.raw", VersionName: "9.0-beta", VersionCode: 16}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReadAPKInfoMissingManifest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "no-manifest.apk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("classes.dex")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	_, _ = w.Write([]byte("dex"))
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	_ = f.Close()

	_, err = ReadAPKInfo(p)
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
	}
}

func patchCentralDirUncompressedSize(t *testing.T, zipBytes []byte, newSize uint32) []byte {
	t.Helper()
	sig := []byte{0x50, 0x4b, 0x01, 0x02}
	idx := bytes.Index(zipBytes, sig)
	if idx < 0 || idx+28 > len(zipBytes) {
		t.Fatalf("central directory header not found")
	}
	out := append([]byte(nil), zipBytes...)
	binary.LittleEndian.PutUint32(out[idx+24:idx+28], newSize)
	return out
}

func TestReadAPKInfoOversizeManifestDeclared(t *testing.T) {
	var raw bytes.Buffer
	zw := zip.NewWriter(&raw)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	_, _ = w.Write(buildTestAXML("com.example.small", "1.0", 1, true))
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	patched := patchCentralDirUncompressedSize(t, raw.Bytes(), maxManifestBytes+1)
	p := filepath.Join(t.TempDir(), "declared-oversize.apk")
	if err := os.WriteFile(p, patched, 0o600); err != nil {
		t.Fatalf("write apk: %v", err)
	}

	_, err = ReadAPKInfo(p)
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
	}
}

func TestReadAPKInfoOversizeManifestActual(t *testing.T) {
	var raw bytes.Buffer
	zw := zip.NewWriter(&raw)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	zeros := make([]byte, maxManifestBytes+2)
	if _, err := w.Write(zeros); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	// Forge a tiny declared uncompressed size so the LimitReader check must catch it.
	patched := patchCentralDirUncompressedSize(t, raw.Bytes(), 100)
	p := filepath.Join(t.TempDir(), "actual-oversize.apk")
	if err := os.WriteFile(p, patched, 0o600); err != nil {
		t.Fatalf("write apk: %v", err)
	}

	_, err = ReadAPKInfo(p)
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
	}
}

func TestReadAPKInfoTooManyEntries(t *testing.T) {
	p := filepath.Join(t.TempDir(), "many-entries.apk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	zw := zip.NewWriter(f)
	for i := 0; i < maxAPKEntries+1; i++ {
		if _, err := zw.CreateHeader(&zip.FileHeader{
			Name:   fmt.Sprintf("f/%05d", i),
			Method: zip.Store,
		}); err != nil {
			t.Fatalf("create entry %d: %v", i, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	_ = f.Close()

	_, err = ReadAPKInfo(p)
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
	}
}

func TestParseAXMLTruncatedChunk(t *testing.T) {
	valid := buildTestAXML("com.example.app", "1.0", 1, true)
	for _, cut := range []int{0, 4, 8, 16, len(valid) / 2, len(valid) - 1} {
		_, err := parseAXML(valid[:cut])
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("cut=%d: got err %v (code %q), want InvalidInput", cut, err, errcode.CodeOf(err))
		}
	}
}

func TestParseAXMLStringIndexOutOfRange(t *testing.T) {
	strs := []string{"manifest", "package"}
	pool := encodeStringPoolChunk(strs, false)
	// Attribute value points to string index 99 (out of range).
	elem := encodeStartElementChunk(0, []testAXMLAttr{
		{ns: resNullIndex, name: 1, rawValue: 99, dataType: resTypeString, data: 99},
	})
	_, err := parseAXML(wrapXMLChunks(pool, elem, encodeEndElementChunk(0)))
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
	}
}

func TestParseAXMLUTF8PoolLengthValidation(t *testing.T) {
	root := encodeStartElementChunk(0, []testAXMLAttr{
		{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2},
	})
	end := encodeEndElementChunk(0)

	t.Run("unreferenced ASCII entry declared length 0 with 6 bytes", func(t *testing.T) {
		pool := encodeStringPoolChunk([]string{"manifest", "package", "com.example.app", "unused"}, true)
		idx := bytes.Index(pool, []byte("unused"))
		if idx < 2 || pool[idx-2] != 6 || pool[idx-1] != 6 {
			t.Fatalf("unexpected UTF-8 pool layout around unused entry at %d", idx)
		}
		pool[idx-2] = 0 // declared UTF-16 length = 0, byte length = 6

		_, err := parseAXML(wrapXMLChunks(pool, root, end))
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("got err %v (code %q), want InvalidInput", err, errcode.CodeOf(err))
		}
	})

	t.Run("supplementary character entry with correct lengths", func(t *testing.T) {
		pool := encodeStringPoolChunk([]string{"manifest", "package", "com.example.app", "\U0001F600"}, true)
		got, err := parseAXML(wrapXMLChunks(pool, root, end))
		if err != nil {
			t.Fatalf("parseAXML: %v", err)
		}
		if got.Package != "com.example.app" {
			t.Fatalf("Package = %q, want %q", got.Package, "com.example.app")
		}
	})
}

func TestParseAXMLElementEndNamespaceMismatch(t *testing.T) {
	pool := encodeStringPoolChunk([]string{"manifest", "package", "com.example.app", "urn:a", "urn:b", "a", "child", "urn:a"}, true)
	withNS := func(elem []byte, ns uint32) []byte {
		binary.LittleEndian.PutUint32(elem[16:20], ns)
		return elem
	}
	root := func(ns uint32) []byte {
		return withNS(encodeStartElementChunk(0, []testAXMLAttr{
			{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2},
		}), ns)
	}
	end := func(ns uint32) []byte { return withNS(encodeEndElementChunk(0), ns) }
	child := func(ns uint32) []byte { return withNS(encodeStartElementChunk(6, nil), ns) }
	childEnd := func(ns uint32) []byte { return withNS(encodeEndElementChunk(6), ns) }
	declA := encodeNamespaceChunk(chunkTypeStartNamespace, 5, 3) // xmlns:a="urn:a"
	undeclA := encodeNamespaceChunk(chunkTypeEndNamespace, 5, 3)

	bad := map[string][]byte{
		"end namespace mismatch":           wrapXMLChunks(pool, declA, root(3), end(4), undeclA),
		"undeclared element namespace":     wrapXMLChunks(pool, root(3), end(3)),
		"other uri declared":               wrapXMLChunks(pool, encodeNamespaceChunk(chunkTypeStartNamespace, 5, 4), root(3), end(3), encodeNamespaceChunk(chunkTypeEndNamespace, 5, 4)),
		"declaration closed before root":   wrapXMLChunks(pool, declA, undeclA, root(3), end(3)),
		"declaration closed in a sibling":  wrapXMLChunks(pool, root(resNullIndex), declA, child(resNullIndex), childEnd(resNullIndex), undeclA, child(3), childEnd(3), end(resNullIndex)),
		"child declaration used by parent": wrapXMLChunks(pool, root(3), declA, child(3), childEnd(3), undeclA, end(3)),
	}
	for name, doc := range bad {
		if got, err := parseAXML(doc); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: package=%q err=%v, want INVALID_INPUT", name, got.Package, err)
		}
	}

	good := map[string][]byte{
		"declared around root":     wrapXMLChunks(pool, declA, root(3), end(3), undeclA),
		"duplicate uri entry":      wrapXMLChunks(pool, declA, root(7), end(7), undeclA),
		"declared inside root":     wrapXMLChunks(pool, root(resNullIndex), declA, child(3), childEnd(3), undeclA, end(resNullIndex)),
		"null namespace, no decls": wrapXMLChunks(pool, root(resNullIndex), end(resNullIndex)),
	}
	for name, doc := range good {
		got, err := parseAXML(doc)
		if err != nil || got.Package != "com.example.app" {
			t.Errorf("%s: package=%q err=%v", name, got.Package, err)
		}
	}
}

func FuzzParseAXML(f *testing.F) {
	f.Add(buildTestAXML("com.example.fuzz", "1.0", 1, false))
	f.Add(buildTestAXML("com.example.fuzz", "١.٠ تجريبي", 7, true))
	f.Add([]byte{})
	f.Add([]byte{0x03, 0x00, 0x08, 0x00, 0x08, 0x00, 0x00, 0x00})

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = parseAXML(data)
	})
}

func TestAgainstAapt2(t *testing.T) {
	androidHome := os.Getenv("ANDROID_HOME")
	sample := os.Getenv("FAHIS_APK_SAMPLE")
	if androidHome == "" || sample == "" {
		t.Skip("no aapt2 sample")
	}
	aapt2 := filepath.Join(androidHome, "build-tools", "36.0.0", "aapt2")
	if _, err := os.Stat(aapt2); err != nil {
		t.Skip("no aapt2 sample")
	}
	if _, err := os.Stat(sample); err != nil {
		t.Skip("no aapt2 sample")
	}

	out, err := exec.Command(aapt2, "dump", "packagename", sample).Output()
	if err != nil {
		t.Fatalf("aapt2 dump packagename: %v", err)
	}
	want := strings.TrimSpace(string(out))

	got, err := ReadAPKInfo(sample)
	if err != nil {
		t.Fatalf("ReadAPKInfo(%s): %v", sample, err)
	}
	if got.Package != want {
		t.Fatalf("Package = %q, want %q", got.Package, want)
	}
}

// TestParseAXMLNamespaceScopeIsConstantWork is the T14g regression for review finding 24: many open declarations of
// one long URI, and elements using another URI with the same long prefix, used to cost a scan plus long string
// comparisons per element (6 s at N=4000). Scope checks are now one map lookup on canonical pool indexes.
func TestParseAXMLNamespaceScopeIsConstantWork(t *testing.T) {
	const n = 4000
	long := strings.Repeat("u", 16000)
	strs := []string{"manifest", "package", "com.example.app", long + "-a", long + "-b", "child"}
	for i := 0; i < n; i++ {
		strs = append(strs, fmt.Sprintf("p%d", i))
	}
	pool := encodeStringPoolChunk(strs, true)
	withNS := func(elem []byte, ns uint32) []byte {
		binary.LittleEndian.PutUint32(elem[16:20], ns)
		return elem
	}
	chunks := [][]byte{pool, encodeNamespaceChunk(chunkTypeStartNamespace, 6, 3)}
	chunks = append(chunks, encodeStartElementChunk(0, []testAXMLAttr{
		{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2},
	}))
	for i := 0; i < n; i++ {
		chunks = append(chunks, encodeNamespaceChunk(chunkTypeStartNamespace, uint32(6+i), 4))
	}
	for i := 0; i < n; i++ {
		chunks = append(chunks, withNS(encodeStartElementChunk(5, nil), 3), withNS(encodeEndElementChunk(5), 3))
	}
	for i := n - 1; i >= 0; i-- {
		chunks = append(chunks, encodeNamespaceChunk(chunkTypeEndNamespace, uint32(6+i), 4))
	}
	chunks = append(chunks, encodeEndElementChunk(0), encodeNamespaceChunk(chunkTypeEndNamespace, 6, 3))
	doc := wrapXMLChunks(chunks...)

	start := time.Now()
	got, err := parseAXML(doc)
	elapsed := time.Since(start)
	if err != nil || got.Package != "com.example.app" {
		t.Fatalf("package=%q err=%v", got.Package, err)
	}
	// Generous bound (the quadratic version took seconds; this one takes milliseconds, also under -race).
	if elapsed > 2*time.Second {
		t.Fatalf("parse took %v: namespace scope checks are not constant work", elapsed)
	}
}

// TestParseAXMLNamespaceNestedSameURI: closing the inner of two nested declarations of one URI keeps it in scope;
// closing both takes it out of scope.
func TestParseAXMLNamespaceNestedSameURI(t *testing.T) {
	pool := encodeStringPoolChunk([]string{"manifest", "package", "com.example.app", "urn:a", "a", "b", "child"}, true)
	withNS := func(elem []byte, ns uint32) []byte {
		binary.LittleEndian.PutUint32(elem[16:20], ns)
		return elem
	}
	root := encodeStartElementChunk(0, []testAXMLAttr{{ns: resNullIndex, name: 1, rawValue: 2, dataType: resTypeString, data: 2}})
	child := func() []byte { return withNS(encodeStartElementChunk(6, nil), 3) }
	childEnd := func() []byte { return withNS(encodeEndElementChunk(6), 3) }
	declA := func(typ uint16) []byte { return encodeNamespaceChunk(typ, 4, 3) }
	declB := func(typ uint16) []byte { return encodeNamespaceChunk(typ, 5, 3) }

	good := wrapXMLChunks(pool, root, declA(chunkTypeStartNamespace), declB(chunkTypeStartNamespace),
		declB(chunkTypeEndNamespace), child(), childEnd(), declA(chunkTypeEndNamespace), encodeEndElementChunk(0))
	if got, err := parseAXML(good); err != nil || got.Package != "com.example.app" {
		t.Fatalf("inner closed, outer open: package=%q err=%v", got.Package, err)
	}
	bad := wrapXMLChunks(pool, root, declA(chunkTypeStartNamespace), declB(chunkTypeStartNamespace),
		declB(chunkTypeEndNamespace), declA(chunkTypeEndNamespace), child(), childEnd(), encodeEndElementChunk(0))
	if got, err := parseAXML(bad); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("both closed: package=%q err=%v, want INVALID_INPUT", got.Package, err)
	}
}
