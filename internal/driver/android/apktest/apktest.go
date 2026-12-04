// Package apktest builds minimal synthetic APKs with valid binary AndroidManifest.xml payloads for tests.
package apktest

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

const (
	chunkTypeStringPool     uint16 = 0x0001
	chunkTypeXML            uint16 = 0x0003
	chunkTypeStartNamespace uint16 = 0x0100
	chunkTypeEndNamespace   uint16 = 0x0101
	chunkTypeStartElement   uint16 = 0x0102
	chunkTypeEndElement     uint16 = 0x0103
	chunkTypeResourceMap    uint16 = 0x0180

	stringPoolUTF8Flag uint32 = 0x100
	resNullIndex       uint32 = 0xFFFFFFFF

	resTypeString uint8 = 0x03
	resTypeIntDec uint8 = 0x10
)

type axmlAttr struct {
	ns       uint32
	name     uint32
	rawValue uint32
	dataType uint8
	data     uint32
}

// BuildAXML constructs a minimal binary AndroidManifest.xml with package, versionName, and versionCode.
func BuildAXML(pkg, versionName string, versionCode int32, useUTF8 bool) []byte {
	strs := []string{
		"android", // 0
		"http://schemas.android.com/apk/res/android", // 1
		"manifest",    // 2
		"package",     // 3
		"versionName", // 4
		"versionCode", // 5
		pkg,           // 6
		versionName,   // 7
	}

	poolChunk := encodeStringPoolChunk(strs, useUTF8)
	resMapChunk := encodeResourceMapChunk([]uint32{0x0101021b, 0x0101021c})
	startNSChunk := encodeNamespaceChunk(chunkTypeStartNamespace, 0, 1)
	startElemChunk := encodeStartElementChunk(2, []axmlAttr{
		{ns: resNullIndex, name: 3, rawValue: 6, dataType: resTypeString, data: 6},
		{ns: 1, name: 4, rawValue: 7, dataType: resTypeString, data: 7},
		{ns: 1, name: 5, rawValue: resNullIndex, dataType: resTypeIntDec, data: uint32(versionCode)},
	})
	endElemChunk := encodeEndElementChunk(2)
	endNSChunk := encodeNamespaceChunk(chunkTypeEndNamespace, 0, 1)
	return wrapXMLChunks(poolChunk, resMapChunk, startNSChunk, startElemChunk, endElemChunk, endNSChunk)
}

// WriteAPK writes a minimal APK containing AndroidManifest.xml into t.TempDir() and returns its path.
func WriteAPK(t *testing.T, manifest []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.apk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create apk: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatalf("create manifest entry: %v", err)
	}
	if _, err := w.Write(manifest); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
	return p
}

func wrapXMLChunks(chunks ...[]byte) []byte {
	total := 8
	for _, c := range chunks {
		total += len(c)
	}
	var out bytes.Buffer
	writeChunkHeader(&out, chunkTypeXML, 8, uint32(total))
	for _, c := range chunks {
		out.Write(c)
	}
	return out.Bytes()
}

func writeChunkHeader(buf *bytes.Buffer, typ, headerSize uint16, size uint32) {
	_ = binary.Write(buf, binary.LittleEndian, typ)
	_ = binary.Write(buf, binary.LittleEndian, headerSize)
	_ = binary.Write(buf, binary.LittleEndian, size)
}

func encodeStringPoolChunk(strs []string, useUTF8 bool) []byte {
	var dataBuf bytes.Buffer
	offsets := make([]uint32, len(strs))

	for i, s := range strs {
		offsets[i] = uint32(dataBuf.Len())
		if useUTF8 {
			u16Len := len(utf16.Encode([]rune(s)))
			writeUTF8Len(&dataBuf, u16Len)
			writeUTF8Len(&dataBuf, len(s))
			dataBuf.WriteString(s)
			dataBuf.WriteByte(0)
		} else {
			units := utf16.Encode([]rune(s))
			writeUTF16Len(&dataBuf, len(units))
			for _, u := range units {
				_ = binary.Write(&dataBuf, binary.LittleEndian, u)
			}
			_ = binary.Write(&dataBuf, binary.LittleEndian, uint16(0))
		}
	}
	for dataBuf.Len()%4 != 0 {
		dataBuf.WriteByte(0)
	}

	const headerSize = 28
	stringsStart := uint32(headerSize + len(strs)*4)
	totalSize := stringsStart + uint32(dataBuf.Len())

	var flags uint32
	if useUTF8 {
		flags = stringPoolUTF8Flag
	}

	var buf bytes.Buffer
	writeChunkHeader(&buf, chunkTypeStringPool, headerSize, totalSize)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(strs)))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // styleCount
	_ = binary.Write(&buf, binary.LittleEndian, flags)
	_ = binary.Write(&buf, binary.LittleEndian, stringsStart)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // stylesStart
	for _, off := range offsets {
		_ = binary.Write(&buf, binary.LittleEndian, off)
	}
	buf.Write(dataBuf.Bytes())
	return buf.Bytes()
}

func writeUTF8Len(buf *bytes.Buffer, n int) {
	if n >= 0x80 {
		buf.WriteByte(byte((n>>8)&0x7F) | 0x80)
		buf.WriteByte(byte(n & 0xFF))
	} else {
		buf.WriteByte(byte(n))
	}
}

func writeUTF16Len(buf *bytes.Buffer, n int) {
	if n >= 0x8000 {
		_ = binary.Write(buf, binary.LittleEndian, uint16(((n>>16)&0x7FFF)|0x8000))
		_ = binary.Write(buf, binary.LittleEndian, uint16(n&0xFFFF))
	} else {
		_ = binary.Write(buf, binary.LittleEndian, uint16(n))
	}
}

func encodeResourceMapChunk(ids []uint32) []byte {
	var buf bytes.Buffer
	size := uint32(8 + len(ids)*4)
	writeChunkHeader(&buf, chunkTypeResourceMap, 8, size)
	for _, id := range ids {
		_ = binary.Write(&buf, binary.LittleEndian, id)
	}
	return buf.Bytes()
}

func encodeNamespaceChunk(typ uint16, prefix, uri uint32) []byte {
	var buf bytes.Buffer
	writeChunkHeader(&buf, typ, 16, 24)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, resNullIndex)
	_ = binary.Write(&buf, binary.LittleEndian, prefix)
	_ = binary.Write(&buf, binary.LittleEndian, uri)
	return buf.Bytes()
}

func encodeStartElementChunk(nameIdx uint32, attrs []axmlAttr) []byte {
	var buf bytes.Buffer
	size := uint32(16 + 20 + len(attrs)*20)
	writeChunkHeader(&buf, chunkTypeStartElement, 16, size)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, resNullIndex)
	_ = binary.Write(&buf, binary.LittleEndian, resNullIndex)
	_ = binary.Write(&buf, binary.LittleEndian, nameIdx)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(20))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(20))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(attrs)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))

	for _, a := range attrs {
		_ = binary.Write(&buf, binary.LittleEndian, a.ns)
		_ = binary.Write(&buf, binary.LittleEndian, a.name)
		_ = binary.Write(&buf, binary.LittleEndian, a.rawValue)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(8))
		buf.WriteByte(0)
		buf.WriteByte(a.dataType)
		_ = binary.Write(&buf, binary.LittleEndian, a.data)
	}
	return buf.Bytes()
}

func encodeEndElementChunk(nameIdx uint32) []byte {
	var buf bytes.Buffer
	writeChunkHeader(&buf, chunkTypeEndElement, 16, 24)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, resNullIndex)
	_ = binary.Write(&buf, binary.LittleEndian, resNullIndex)
	_ = binary.Write(&buf, binary.LittleEndian, nameIdx)
	return buf.Bytes()
}
