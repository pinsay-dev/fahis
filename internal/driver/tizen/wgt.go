package tizen

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"os"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	maxWGTEntries = 10000
	maxWGTSize    = 64 << 20
	maxWGTDir     = 2 << 20
	eocdSize      = 22
	maxEOCDTail   = 64<<10 + eocdSize
	maxConfigSize = 1 << 20
	widgetNS      = "http://www.w3.org/ns/widgets"
	tizenNS       = "http://tizen.org/ns/widgets"
)

// WGTIdentity is what a .wgt's config.xml declares.
type WGTIdentity struct{ WidgetID, AppID, PackageID string }

// newZipReader opens the already bounded archive; tests replace it to prove nothing reaches it early.
var newZipReader = zip.NewReader

// checkZipBounds bounds the archive before the allocating zip reader sees it: file size, the End Of Central
// Directory record, ZIP64 markers, the directory's byte size and its declared and actual entry counts.
func checkZipBounds(f *os.File) (int64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, errcode.Wrap(errcode.InvalidInput, "wgt is not readable", err)
	}
	if !st.Mode().IsRegular() {
		return 0, errcode.New(errcode.InvalidInput, "wgt is not a readable zip")
	}
	size := st.Size()
	if size > maxWGTSize {
		return 0, errcode.New(errcode.ResourceLimit, "wgt exceeds 64 MiB")
	}
	notZip := errcode.New(errcode.InvalidInput, "wgt is not a readable zip")
	if size < eocdSize {
		return 0, notZip
	}
	tailLen := min(size, maxEOCDTail)
	tail := make([]byte, tailLen)
	if _, err := f.ReadAt(tail, size-tailLen); err != nil {
		return 0, errcode.Wrap(errcode.InvalidInput, "wgt is not readable", err)
	}
	pos := -1
	for i := len(tail) - eocdSize; i >= 0; i-- {
		if tail[i] == 'P' && tail[i+1] == 'K' && tail[i+2] == 5 && tail[i+3] == 6 &&
			i+eocdSize+int(binary.LittleEndian.Uint16(tail[i+20:])) <= len(tail) {
			pos = i
			break
		}
	}
	if pos < 0 {
		return 0, notZip
	}
	eocd := tail[pos : pos+eocdSize]
	total := binary.LittleEndian.Uint16(eocd[10:])
	dirSize := binary.LittleEndian.Uint32(eocd[12:])
	dirOff := binary.LittleEndian.Uint32(eocd[16:])
	zip64Locator := pos >= 20 && string(tail[pos-20:pos-16]) == "PK\x06\x07"
	if zip64Locator || total == 0xFFFF || dirSize == 0xFFFFFFFF || dirOff == 0xFFFFFFFF {
		return 0, errcode.New(errcode.ResourceLimit, "wgt uses ZIP64, which is not supported")
	}
	if int(total) > maxWGTEntries {
		return 0, errcode.New(errcode.ResourceLimit, "wgt has too many entries")
	}
	if dirSize > maxWGTDir {
		return 0, errcode.New(errcode.ResourceLimit, "wgt central directory exceeds 2 MiB")
	}
	eocdAt := size - tailLen + int64(pos)
	// One archive, one disk, the EOCD last in the file and the directory exactly before it: then archive/zip's
	// base offset is 0 and it reads exactly [dirOff, eocdAt), the range walked below.
	if eocdAt+eocdSize+int64(binary.LittleEndian.Uint16(eocd[20:])) != size ||
		binary.LittleEndian.Uint16(eocd[4:]) != 0 || binary.LittleEndian.Uint16(eocd[6:]) != 0 ||
		binary.LittleEndian.Uint16(eocd[8:]) != total ||
		int64(dirOff)+int64(dirSize) != eocdAt {
		return 0, notZip
	}
	start := int64(dirOff)
	dir := make([]byte, dirSize)
	if _, err := f.ReadAt(dir, start); err != nil {
		return 0, errcode.Wrap(errcode.InvalidInput, "wgt is not readable", err)
	}
	// Walk the file headers (46 fixed bytes + name, extra, comment) to count the real entries.
	n, off := 0, 0
	for off < len(dir) {
		if len(dir)-off < 46 || string(dir[off:off+4]) != "PK\x01\x02" {
			return 0, notZip
		}
		n++
		if n > maxWGTEntries {
			return 0, errcode.New(errcode.ResourceLimit, "wgt has too many entries")
		}
		off += 46 + int(binary.LittleEndian.Uint16(dir[off+28:])) + int(binary.LittleEndian.Uint16(dir[off+30:])) + int(binary.LittleEndian.Uint16(dir[off+32:]))
	}
	if off != len(dir) || n != int(total) {
		return 0, errcode.New(errcode.InvalidInput, "wgt central directory does not match its declared entry count")
	}
	return size, nil
}

// ReadWGTIdentity reads the identity from config.xml at the root of a .wgt (a zip). Nothing is extracted.
func ReadWGTIdentity(path string) (WGTIdentity, error) {
	f, err := os.Open(path)
	if err != nil {
		return WGTIdentity{}, errcode.Wrap(errcode.InvalidInput, "wgt is not a readable zip", err)
	}
	defer f.Close()
	size, err := checkZipBounds(f)
	if err != nil {
		return WGTIdentity{}, err
	}
	zr, err := newZipReader(f, size)
	if err != nil {
		return WGTIdentity{}, errcode.Wrap(errcode.InvalidInput, "wgt is not a readable zip", err)
	}
	if len(zr.File) > maxWGTEntries {
		return WGTIdentity{}, errcode.New(errcode.ResourceLimit, "wgt has too many entries")
	}
	var cfg *zip.File
	for _, f := range zr.File {
		if f.Name != "config.xml" {
			continue
		}
		if cfg != nil {
			return WGTIdentity{}, errcode.New(errcode.InvalidInput, "wgt has more than one config.xml")
		}
		cfg = f
	}
	if cfg == nil {
		return WGTIdentity{}, errcode.New(errcode.InvalidInput, "wgt has no config.xml at its root")
	}
	if cfg.UncompressedSize64 > maxConfigSize {
		return WGTIdentity{}, errcode.New(errcode.ResourceLimit, "config.xml exceeds 1 MiB")
	}
	rc, err := cfg.Open()
	if err != nil {
		return WGTIdentity{}, errcode.Wrap(errcode.InvalidInput, "config.xml is unreadable", err)
	}
	defer rc.Close()
	body, err := io.ReadAll(io.LimitReader(rc, maxConfigSize+1))
	if err != nil {
		return WGTIdentity{}, errcode.Wrap(errcode.InvalidInput, "config.xml is unreadable", err)
	}
	if len(body) > maxConfigSize {
		return WGTIdentity{}, errcode.New(errcode.ResourceLimit, "config.xml exceeds 1 MiB")
	}
	return parseConfig(body)
}

func parseConfig(body []byte) (WGTIdentity, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var id WGTIdentity
	var sawWidget, sawApp bool
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return WGTIdentity{}, errcode.Wrap(errcode.InvalidInput, "config.xml is not valid XML", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return WGTIdentity{}, errcode.New(errcode.InvalidInput, "config.xml may not contain a DTD or directive")
		case xml.EndElement:
			depth--
		case xml.StartElement:
			if depth == 0 && !(t.Name.Space == widgetNS && t.Name.Local == "widget") {
				return WGTIdentity{}, errcode.New(errcode.InvalidInput, "config.xml root must be a widget element")
			}
			isWidget := t.Name.Space == widgetNS && t.Name.Local == "widget"
			isApp := t.Name.Space == tizenNS && t.Name.Local == "application"
			if isApp && depth != 1 {
				return WGTIdentity{}, errcode.New(errcode.InvalidInput, "tizen:application must be a direct child of widget")
			}
			if (isWidget && sawWidget) || (isApp && sawApp) {
				return WGTIdentity{}, errcode.New(errcode.InvalidInput, "config.xml declares more than one widget or tizen:application")
			}
			switch {
			case isWidget:
				sawWidget = true
				if id.WidgetID, err = attr(t, "id"); err != nil {
					return WGTIdentity{}, err
				}
			case isApp:
				sawApp = true
				if id.AppID, err = attr(t, "id"); err != nil {
					return WGTIdentity{}, err
				}
				if id.PackageID, err = attr(t, "package"); err != nil {
					return WGTIdentity{}, err
				}
			}
			depth++
		}
	}
	if !sawWidget || !sawApp || id.AppID == "" || id.PackageID == "" {
		return WGTIdentity{}, errcode.New(errcode.InvalidInput, "config.xml lacks a widget or a tizen:application id and package")
	}
	return id, nil
}

func attr(t xml.StartElement, name string) (string, error) {
	val, found := "", false
	for _, a := range t.Attr {
		if a.Name.Space == "" && a.Name.Local == name {
			if found {
				return "", errcode.New(errcode.InvalidInput, "config.xml repeats the "+name+" attribute")
			}
			val, found = a.Value, true
		}
	}
	return val, nil
}
