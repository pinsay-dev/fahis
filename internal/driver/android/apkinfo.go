package android

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	maxAPKEntries         = 4096    // central directory records, counted from the records themselves
	maxCentralDirMetadata = 1 << 20 // cumulative central-directory record bytes (headers, names, extras, comments)
	maxManifestBytes      = 4 << 20 // 4 MiB
	maxDecodedPoolBytes   = 4 << 20 // cumulative bytes decoded from string-pool entries (aliases count each time)
	maxAXMLAttributes     = 65536   // attributes across all elements
	maxAXMLSteps          = 1000000 // chunk-walk and decode work units

	chunkTypeStringPool     uint16 = 0x0001
	chunkTypeXML            uint16 = 0x0003
	chunkTypeStartNamespace uint16 = 0x0100
	chunkTypeEndNamespace   uint16 = 0x0101
	chunkTypeStartElement   uint16 = 0x0102
	chunkTypeEndElement     uint16 = 0x0103
	chunkTypeCData          uint16 = 0x0104
	chunkTypeResourceMap    uint16 = 0x0180

	stringPoolUTF8Flag uint32 = 0x100

	resNullIndex uint32 = 0xFFFFFFFF

	resTypeString uint8 = 0x03
	resTypeIntDec uint8 = 0x10
	resTypeIntHex uint8 = 0x11
)

// APKInfo holds package identity read from an APK's binary AndroidManifest.xml.
type APKInfo struct {
	Package     string
	VersionName string
	VersionCode int64
}

// ReadAPKInfo inspects an APK archive and extracts package identity from AndroidManifest.xml
// without trusting archive metadata or uncompressed sizes. The central directory is scanned with explicit record
// and byte limits before archive/zip parses it.
func ReadAPKInfo(path string) (APKInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return APKInfo{}, errcode.Wrap(errcode.InvalidInput, "open apk", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return APKInfo{}, errcode.Wrap(errcode.InvalidInput, "stat apk", err)
	}
	if err := preflightCentralDirectory(f, st.Size()); err != nil {
		return APKInfo{}, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return APKInfo{}, errcode.Wrap(errcode.InvalidInput, "open apk", err)
	}
	if len(zr.File) > maxAPKEntries {
		return APKInfo{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("apk exceeds %d entries", maxAPKEntries))
	}

	var manifest *zip.File
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" {
			if manifest != nil {
				return APKInfo{}, errcode.New(errcode.InvalidInput, "duplicate AndroidManifest.xml")
			}
			manifest = f
		}
	}
	if manifest == nil {
		return APKInfo{}, errcode.New(errcode.InvalidInput, "missing AndroidManifest.xml")
	}
	if manifest.UncompressedSize64 > maxManifestBytes {
		return APKInfo{}, errcode.New(errcode.InvalidInput, "AndroidManifest.xml exceeds 4 MiB")
	}

	rc, err := manifest.Open()
	if err != nil {
		return APKInfo{}, errcode.Wrap(errcode.InvalidInput, "open AndroidManifest.xml", err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes+1))
	if err != nil {
		return APKInfo{}, errcode.Wrap(errcode.InvalidInput, "read AndroidManifest.xml", err)
	}
	if int64(len(data)) > maxManifestBytes {
		return APKInfo{}, errcode.New(errcode.InvalidInput, "AndroidManifest.xml exceeds 4 MiB")
	}

	return parseAXML(data)
}

const (
	eocdSignature         = 0x06054b50
	eocdLen               = 22
	zip64LocatorSignature = 0x07064b50
	zip64LocatorLen       = 20
	zip64EOCDSignature    = 0x06064b50
	zip64EOCDLen          = 56
	centralDirSignature   = 0x02014b50
	centralDirHeaderLen   = 46
)

func badZip(msg string) error {
	return errcode.New(errcode.InvalidInput, "apk central directory: "+msg)
}

// preflightCentralDirectory locates the central directory exactly as archive/zip will and walks its actual records
// the same way (until the next signature is not a central-directory header), rejecting more than maxAPKEntries
// records or more than maxCentralDirMetadata cumulative record bytes before anything is allocated per record. The
// advertised EOCD count is not trusted: archive/zip only checks it modulo 65,536.
//
// archive/zip relocates the directory by a "base offset" (the bytes before the first local header, as in a
// self-extractor): EOCD (or ZIP64 record) offset - directory size - directory offset. APKs never have one, so a
// non-zero base offset is rejected here, and with it zero the directory is exactly at its recorded offset whatever
// bytes precede it.
func preflightCentralDirectory(r io.ReaderAt, size int64) error {
	if size < eocdLen {
		return badZip("file too small")
	}
	// The EOCD is in the last 22 + 65,535 (max comment) bytes. Search backwards with the same validity rule as
	// archive/zip (the comment must fit in the file), so both pick the same record.
	tailLen := min(size, int64(eocdLen+65535))
	tail := make([]byte, tailLen)
	if _, err := r.ReadAt(tail, size-tailLen); err != nil && err != io.EOF {
		return errcode.Wrap(errcode.InvalidInput, "read apk tail", err)
	}
	eocd := -1
	for i := len(tail) - eocdLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:]) == eocdSignature &&
			i+eocdLen+int(binary.LittleEndian.Uint16(tail[i+20:i+22])) <= len(tail) {
			eocd = i
			break
		}
	}
	if eocd < 0 {
		return badZip("no end-of-central-directory record")
	}
	dirEnd := size - tailLen + int64(eocd) // offset of the record that ends the directory
	e := tail[eocd:]
	cdRecords := uint64(binary.LittleEndian.Uint16(e[10:12]))
	cdSize := uint64(binary.LittleEndian.Uint32(e[12:16]))
	cdOffset := uint64(binary.LittleEndian.Uint32(e[16:20]))
	if cdRecords == 0xFFFF || cdSize == 0xFFFFFFFF || cdOffset == 0xFFFFFFFF {
		// ZIP64: the locator sits right before the EOCD. archive/zip silently ignores a missing or multi-disk
		// locator and keeps the 32-bit values; reject those archives instead of guessing which it would use.
		if dirEnd < zip64LocatorLen {
			return badZip("truncated zip64 locator")
		}
		loc := make([]byte, zip64LocatorLen)
		if _, err := r.ReadAt(loc, dirEnd-zip64LocatorLen); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "read zip64 locator", err)
		}
		if binary.LittleEndian.Uint32(loc) != zip64LocatorSignature ||
			binary.LittleEndian.Uint32(loc[4:8]) != 0 || binary.LittleEndian.Uint32(loc[16:20]) != 1 {
			return badZip("missing or multi-disk zip64 locator")
		}
		recOff := binary.LittleEndian.Uint64(loc[8:16])
		if size < zip64EOCDLen || recOff > uint64(size-zip64EOCDLen) {
			return badZip("zip64 record out of range")
		}
		rec := make([]byte, zip64EOCDLen)
		if _, err := r.ReadAt(rec, int64(recOff)); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "read zip64 record", err)
		}
		if binary.LittleEndian.Uint32(rec) != zip64EOCDSignature {
			return badZip("bad zip64 record")
		}
		dirEnd = int64(recOff)
		cdSize = binary.LittleEndian.Uint64(rec[40:48])
		cdOffset = binary.LittleEndian.Uint64(rec[48:56])
	}
	if cdSize > uint64(size) || cdOffset > uint64(size) || cdOffset+cdSize > uint64(size) {
		return badZip("directory out of range")
	}
	if cdOffset+cdSize != uint64(dirEnd) {
		return badZip("data before the first entry (non-zero archive prefix)")
	}

	sr := io.NewSectionReader(r, int64(cdOffset), size-int64(cdOffset))
	var hdr [centralDirHeaderLen]byte
	var records, metadata int64
	for {
		if _, err := io.ReadFull(sr, hdr[:4]); err != nil {
			break // archive/zip stops at the end of data too
		}
		if binary.LittleEndian.Uint32(hdr[:4]) != centralDirSignature {
			break
		}
		if _, err := io.ReadFull(sr, hdr[4:]); err != nil {
			return badZip("truncated record")
		}
		records++
		if records > maxAPKEntries {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("apk exceeds %d entries", maxAPKEntries))
		}
		variable := int64(binary.LittleEndian.Uint16(hdr[28:30])) + int64(binary.LittleEndian.Uint16(hdr[30:32])) + int64(binary.LittleEndian.Uint16(hdr[32:34]))
		metadata += centralDirHeaderLen + variable
		if metadata > maxCentralDirMetadata {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("apk central directory exceeds %d bytes", maxCentralDirMetadata))
		}
		if _, err := sr.Seek(variable, io.SeekCurrent); err != nil {
			return badZip("truncated record")
		}
	}
	return nil
}

func malformedManifest() error {
	return errcode.New(errcode.InvalidInput, "malformed binary manifest")
}

func manifestLimit(what string) error {
	return errcode.New(errcode.InvalidInput, "binary manifest exceeds the "+what+" limit")
}

// axmlBudget counts work against the parser's explicit limits.
type axmlBudget struct {
	steps   int
	attrs   int
	decoded int
}

func (b *axmlBudget) step(n int) error {
	b.steps += n
	if b.steps > maxAXMLSteps {
		return manifestLimit("work")
	}
	return nil
}

// parseAXML validates the whole binary XML document and returns the identity on its <manifest> root element.
// The document must be exactly one XML chunk filling b: one string pool first (every entry decoded once and
// checked, within the decoded-byte budget), an optional resource map, then namespace/element/CDATA chunks that
// nest properly under exactly one root element, which must be <manifest>. Any inconsistency anywhere is
// INVALID_INPUT, also after the identity has been read.
func parseAXML(b []byte) (APKInfo, error) {
	if len(b) < 8 {
		return APKInfo{}, malformedManifest()
	}

	xmlType := binary.LittleEndian.Uint16(b[0:2])
	xmlHeaderSize := binary.LittleEndian.Uint16(b[2:4])
	xmlSize := binary.LittleEndian.Uint32(b[4:8])

	if xmlType != chunkTypeXML || xmlHeaderSize != 8 || uint64(xmlSize) != uint64(len(b)) {
		return APKInfo{}, malformedManifest()
	}

	xmlEnd := int(xmlSize)
	pos := int(xmlHeaderSize)

	var (
		budget   axmlBudget
		pool     *stringPool
		resMap   bool
		elements []axmlElement      // open element (namespace, name) pairs
		nsStack  []axmlNamespace    // open namespaces, innermost last
		nsActive = map[uint32]int{} // open declarations per canonical URI index
		rootSeen bool
		rootDone bool
		info     APKInfo
	)

	for pos < xmlEnd {
		if err := budget.step(1); err != nil {
			return APKInfo{}, err
		}
		if xmlEnd-pos < 8 {
			return APKInfo{}, malformedManifest()
		}
		cType := binary.LittleEndian.Uint16(b[pos : pos+2])
		cHeaderSize := binary.LittleEndian.Uint16(b[pos+2 : pos+4])
		cSize := binary.LittleEndian.Uint32(b[pos+4 : pos+8])

		if cHeaderSize < 8 || cSize < uint32(cHeaderSize) || uint64(cSize) > uint64(xmlEnd-pos) || cSize%4 != 0 {
			return APKInfo{}, malformedManifest()
		}

		chunk := b[pos : pos+int(cSize)]
		pos += int(cSize)

		if pool == nil && cType != chunkTypeStringPool {
			return APKInfo{}, malformedManifest() // the string pool comes first
		}

		switch cType {
		case chunkTypeStringPool:
			if pool != nil {
				return APKInfo{}, malformedManifest()
			}
			p, err := parseStringPool(chunk, int(cHeaderSize), &budget)
			if err != nil {
				return APKInfo{}, err
			}
			pool = &p

		case chunkTypeResourceMap:
			if resMap || rootSeen || len(nsStack) > 0 || (len(chunk)-int(cHeaderSize))%4 != 0 {
				return APKInfo{}, malformedManifest()
			}
			resMap = true

		case chunkTypeStartNamespace, chunkTypeEndNamespace:
			if cHeaderSize != 16 || len(chunk) != 24 {
				return APKInfo{}, malformedManifest()
			}
			prefix := binary.LittleEndian.Uint32(chunk[16:20])
			uri := binary.LittleEndian.Uint32(chunk[20:24])
			if !pool.validRef(prefix, true) || !pool.validRef(uri, false) {
				return APKInfo{}, malformedManifest()
			}
			ns := axmlNamespace{prefix: prefix, uri: uri, depth: len(elements)}
			if cType == chunkTypeStartNamespace {
				nsStack = append(nsStack, ns)
				nsActive[pool.canon[uri]]++
			} else {
				// An end chunk closes the innermost open namespace: same prefix, same URI, same element depth.
				if len(nsStack) == 0 || nsStack[len(nsStack)-1] != ns {
					return APKInfo{}, malformedManifest()
				}
				nsStack = nsStack[:len(nsStack)-1]
				if c := pool.canon[uri]; nsActive[c] <= 1 {
					delete(nsActive, c)
				} else {
					nsActive[c]--
				}
			}

		case chunkTypeStartElement:
			if rootDone {
				return APKInfo{}, malformedManifest() // a second root element
			}
			elem, attrs, err := parseStartElement(chunk, int(cHeaderSize), pool, &budget)
			if err != nil {
				return APKInfo{}, err
			}
			if !pool.nsInScope(elem.ns, nsActive) {
				return APKInfo{}, malformedManifest() // a namespaced element needs a declaration in scope
			}
			if !rootSeen {
				if pool.strs[elem.name] != "manifest" {
					return APKInfo{}, malformedManifest()
				}
				rootSeen = true
				if info, err = manifestInfo(attrs, pool); err != nil {
					return APKInfo{}, err
				}
			}
			elements = append(elements, elem)

		case chunkTypeEndElement:
			if cHeaderSize != 16 || len(chunk) != 24 || len(elements) == 0 {
				return APKInfo{}, malformedManifest()
			}
			ns := binary.LittleEndian.Uint32(chunk[16:20])
			name := binary.LittleEndian.Uint32(chunk[20:24])
			if !pool.validRef(ns, true) || !pool.nsInScope(ns, nsActive) ||
				(axmlElement{ns: ns, name: name}) != elements[len(elements)-1] ||
				(len(nsStack) > 0 && nsStack[len(nsStack)-1].depth >= len(elements)) {
				// an element may not close while a namespace opened inside it is still open
				return APKInfo{}, malformedManifest()
			}
			elements = elements[:len(elements)-1]
			if len(elements) == 0 {
				rootDone = true
			}

		case chunkTypeCData:
			if len(elements) == 0 || cHeaderSize != 16 || len(chunk) != 28 {
				return APKInfo{}, malformedManifest()
			}
			if !pool.validRef(binary.LittleEndian.Uint32(chunk[16:20]), false) {
				return APKInfo{}, malformedManifest()
			}

		default:
			return APKInfo{}, malformedManifest()
		}
	}

	if !rootDone || len(elements) != 0 || len(nsStack) != 0 {
		return APKInfo{}, malformedManifest()
	}
	return info, nil
}

// axmlElement is one open element: its namespace and name pool indexes.
type axmlElement struct {
	ns, name uint32
}

// axmlNamespace is one open namespace: its prefix and URI pool indexes and the element depth it was opened at.
type axmlNamespace struct {
	prefix, uri uint32
	depth       int
}

// stringPool holds every pool entry decoded exactly once, and for each index the first index with the same string.
type stringPool struct {
	strs  []string
	canon []uint32
}

// validRef reports whether idx names a pool entry (or is the null index when nullable).
func (p *stringPool) validRef(idx uint32, nullable bool) bool {
	if idx == resNullIndex {
		return nullable
	}
	return uint64(idx) < uint64(len(p.strs))
}

// nsInScope reports whether an element namespace index is the null index or names a URI that an open namespace
// declaration binds. active counts open declarations per canonical URI index (a pool may hold the same URI at two
// indexes), so the check is one lookup: no scan of the declaration stack and no string comparison.
func (p *stringPool) nsInScope(idx uint32, active map[uint32]int) bool {
	if idx == resNullIndex {
		return true
	}
	if uint64(idx) >= uint64(len(p.strs)) {
		return false
	}
	return active[p.canon[idx]] > 0
}

func (p *stringPool) get(idx uint32) (string, error) {
	if uint64(idx) >= uint64(len(p.strs)) {
		return "", malformedManifest()
	}
	return p.strs[idx], nil
}

func parseStringPool(chunk []byte, headerSize int, budget *axmlBudget) (stringPool, error) {
	if headerSize != 28 || len(chunk) < headerSize {
		return stringPool{}, malformedManifest()
	}

	stringCount := binary.LittleEndian.Uint32(chunk[8:12])
	styleCount := binary.LittleEndian.Uint32(chunk[12:16])
	flags := binary.LittleEndian.Uint32(chunk[16:20])
	stringsStart := binary.LittleEndian.Uint32(chunk[20:24])
	stylesStart := binary.LittleEndian.Uint32(chunk[24:28])

	offsetsLen := uint64(stringCount) * 4
	stylesLen := uint64(styleCount) * 4
	if uint64(headerSize)+offsetsLen+stylesLen > uint64(len(chunk)) {
		return stringPool{}, malformedManifest()
	}
	isUTF8 := (flags & stringPoolUTF8Flag) != 0

	if stringCount == 0 {
		return stringPool{}, nil
	}

	if uint64(stringsStart) < uint64(headerSize)+offsetsLen+stylesLen || uint64(stringsStart) >= uint64(len(chunk)) {
		return stringPool{}, malformedManifest()
	}

	stringsEnd := len(chunk)
	if styleCount > 0 {
		if uint64(stylesStart) < uint64(stringsStart) || uint64(stylesStart) > uint64(len(chunk)) {
			return stringPool{}, malformedManifest()
		}
		stringsEnd = int(stylesStart)
	} else if stylesStart != 0 {
		return stringPool{}, malformedManifest()
	}

	offsets := chunk[headerSize : headerSize+int(offsetsLen)]
	data := chunk[stringsStart:stringsEnd]

	strs := make([]string, stringCount)
	for i := uint32(0); i < stringCount; i++ {
		off := binary.LittleEndian.Uint32(offsets[i*4 : i*4+4])
		if uint64(off) >= uint64(len(data)) {
			return stringPool{}, malformedManifest()
		}
		var (
			str string
			err error
		)
		if isUTF8 {
			str, err = decodePoolUTF8(data[off:], budget)
		} else {
			str, err = decodePoolUTF16(data[off:], budget)
		}
		if err != nil {
			return stringPool{}, err
		}
		strs[i] = str
	}
	// canon maps every index to the first index holding the same string. Hashing reads each entry's bytes once,
	// and every entry (aliases too) was already charged to the decoded budget, so this adds no unbudgeted work.
	canon := make([]uint32, stringCount)
	first := make(map[string]uint32, stringCount)
	for i, str := range strs {
		if j, ok := first[str]; ok {
			canon[i] = j
			continue
		}
		first[str] = uint32(i)
		canon[i] = uint32(i)
	}
	return stringPool{strs: strs, canon: canon}, nil
}

// charge counts one pool entry of n encoded bytes against the budget before it is decoded. Aliased and
// overlapping entries are charged again each time, so shared bytes cannot amplify work.
func (b *axmlBudget) charge(n int) error {
	b.decoded += n
	if b.decoded > maxDecodedPoolBytes {
		return manifestLimit("decoded string")
	}
	return b.step(1 + n/4096)
}

// decodePoolUTF8 decodes one UTF-8 pool entry after charging its size to budget.
func decodePoolUTF8(s []byte, budget *axmlBudget) (string, error) {
	// Read UTF-16 code-unit length (1 or 2 bytes).
	if len(s) < 1 {
		return "", malformedManifest()
	}
	var u16Len int
	if s[0]&0x80 != 0 {
		if len(s) < 2 {
			return "", malformedManifest()
		}
		u16Len = (int(s[0]&0x7F) << 8) | int(s[1])
		s = s[2:]
	} else {
		u16Len = int(s[0])
		s = s[1:]
	}

	// Read UTF-8 byte length (1 or 2 bytes).
	if len(s) < 1 {
		return "", malformedManifest()
	}
	var byteLen int
	if s[0]&0x80 != 0 {
		if len(s) < 2 {
			return "", malformedManifest()
		}
		byteLen = (int(s[0]&0x7F) << 8) | int(s[1])
		s = s[2:]
	} else {
		byteLen = int(s[0])
		s = s[1:]
	}

	if byteLen < 0 || byteLen >= len(s) || s[byteLen] != 0 {
		return "", malformedManifest()
	}
	if err := budget.charge(byteLen + 1); err != nil {
		return "", err
	}
	if !utf8.Valid(s[:byteLen]) {
		return "", malformedManifest() // every entry is checked, referenced or not
	}
	str := string(s[:byteLen])
	if len(utf16.Encode([]rune(str))) != u16Len {
		return "", malformedManifest()
	}
	return str, nil
}

// decodePoolUTF16 decodes one UTF-16 pool entry after charging its size to budget.
func decodePoolUTF16(s []byte, budget *axmlBudget) (string, error) {
	if len(s) < 2 {
		return "", malformedManifest()
	}
	u0 := binary.LittleEndian.Uint16(s[0:2])
	var u16Len uint32
	if u0&0x8000 != 0 {
		if len(s) < 4 {
			return "", malformedManifest()
		}
		u1 := binary.LittleEndian.Uint16(s[2:4])
		u16Len = ((uint32(u0) & 0x7FFF) << 16) | uint32(u1)
		s = s[4:]
	} else {
		u16Len = uint32(u0)
		s = s[2:]
	}

	byteLen := uint64(u16Len) * 2
	if byteLen+2 > uint64(len(s)) {
		return "", malformedManifest()
	}
	if binary.LittleEndian.Uint16(s[byteLen:byteLen+2]) != 0 {
		return "", malformedManifest()
	}
	if err := budget.charge(int(byteLen) + 2); err != nil {
		return "", err
	}

	// Every entry is checked, referenced or not: an unpaired surrogate is malformed, never replaced.
	var sb strings.Builder
	sb.Grow(int(u16Len))
	for i := 0; i < int(u16Len); i++ {
		r := rune(binary.LittleEndian.Uint16(s[i*2:]))
		if utf16.IsSurrogate(r) {
			if i+1 >= int(u16Len) {
				return "", malformedManifest()
			}
			dec := utf16.DecodeRune(r, rune(binary.LittleEndian.Uint16(s[i*2+2:])))
			if dec == utf8.RuneError {
				return "", malformedManifest()
			}
			r = dec
			i++
		}
		sb.WriteRune(r)
	}
	return sb.String(), nil
}

// axmlAttr is one validated attribute of a start element.
type axmlAttr struct {
	ns, name, rawValue uint32
	dataType           uint8
	data               uint32
}

// parseStartElement validates a start-element chunk (every string reference in range, attribute records inside the
// chunk) and returns its namespace/name pair and attributes.
func parseStartElement(chunk []byte, headerSize int, pool *stringPool, budget *axmlBudget) (axmlElement, []axmlAttr, error) {
	if headerSize != 16 || uint64(headerSize)+20 > uint64(len(chunk)) {
		return axmlElement{}, nil, malformedManifest()
	}
	ext := chunk[headerSize:]

	nsIdx := binary.LittleEndian.Uint32(ext[0:4])
	nameIdx := binary.LittleEndian.Uint32(ext[4:8])
	attrStart := binary.LittleEndian.Uint16(ext[8:10])
	attrSize := binary.LittleEndian.Uint16(ext[10:12])
	attrCount := binary.LittleEndian.Uint16(ext[12:14])

	if !pool.validRef(nsIdx, true) || !pool.validRef(nameIdx, false) {
		return axmlElement{}, nil, malformedManifest()
	}
	if attrCount > 0 {
		if attrStart < 20 || attrSize < 20 {
			return axmlElement{}, nil, malformedManifest()
		}
		if uint64(attrStart)+uint64(attrCount)*uint64(attrSize) > uint64(len(ext)) {
			return axmlElement{}, nil, malformedManifest()
		}
	}
	budget.attrs += int(attrCount)
	if budget.attrs > maxAXMLAttributes {
		return axmlElement{}, nil, manifestLimit("attribute")
	}
	if err := budget.step(int(attrCount)); err != nil {
		return axmlElement{}, nil, err
	}

	attrs := make([]axmlAttr, 0, attrCount)
	for i := 0; i < int(attrCount); i++ {
		off := int(attrStart) + i*int(attrSize)
		raw := ext[off : off+int(attrSize)]
		a := axmlAttr{
			ns:       binary.LittleEndian.Uint32(raw[0:4]),
			name:     binary.LittleEndian.Uint32(raw[4:8]),
			rawValue: binary.LittleEndian.Uint32(raw[8:12]),
			dataType: raw[15],
			data:     binary.LittleEndian.Uint32(raw[16:20]),
		}
		if binary.LittleEndian.Uint16(raw[12:14]) < 8 {
			return axmlElement{}, nil, malformedManifest()
		}
		if !pool.validRef(a.ns, true) || !pool.validRef(a.name, false) || !pool.validRef(a.rawValue, true) {
			return axmlElement{}, nil, malformedManifest()
		}
		if a.dataType == resTypeString && !pool.validRef(a.data, false) {
			return axmlElement{}, nil, malformedManifest()
		}
		attrs = append(attrs, a)
	}
	return axmlElement{ns: nsIdx, name: nameIdx}, attrs, nil
}

// manifestInfo reads package, versionName and versionCode from the root element's attributes.
func manifestInfo(attrs []axmlAttr, pool *stringPool) (APKInfo, error) {
	var info APKInfo
	for _, a := range attrs {
		switch pool.strs[a.name] {
		case "package":
			val, err := readStringAttr(pool, a.dataType, a.data, a.rawValue)
			if err != nil {
				return APKInfo{}, err
			}
			info.Package = val

		case "versionName":
			if a.dataType == resTypeString || a.rawValue != resNullIndex {
				val, err := readStringAttr(pool, a.dataType, a.data, a.rawValue)
				if err != nil {
					return APKInfo{}, err
				}
				info.VersionName = val
			}

		case "versionCode":
			if a.dataType != resTypeIntDec && a.dataType != resTypeIntHex {
				return APKInfo{}, malformedManifest()
			}
			info.VersionCode = int64(int32(a.data))
		}
	}
	if info.Package == "" {
		return APKInfo{}, malformedManifest()
	}
	return info, nil
}

func readStringAttr(pool *stringPool, dataType uint8, data uint32, rawValueIdx uint32) (string, error) {
	if dataType == resTypeString {
		return pool.get(data)
	}
	if rawValueIdx != resNullIndex {
		return pool.get(rawValueIdx)
	}
	return "", malformedManifest()
}
