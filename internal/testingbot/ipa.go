package testingbot

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const maxInfoPlist = 1 << 20

var errNotIPA = errors.New("not an iphoneos .ipa (no Payload/<name>.app/Info.plist)")

// ReadIPABundleID returns the CFBundleIdentifier of the app inside an .ipa. known is false when Info.plist is a
// binary plist (no parser is bundled; the opener checks the running bundle after the session starts).
func ReadIPABundleID(p string) (id string, known bool, err error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return "", false, err
	}
	defer zr.Close()
	var found *zip.File
	for _, f := range zr.File {
		parts := strings.Split(f.Name, "/")
		if len(parts) == 3 && parts[0] == "Payload" && strings.HasSuffix(parts[1], ".app") && len(parts[1]) > 4 && parts[2] == "Info.plist" {
			if found != nil {
				return "", false, errNotIPA
			}
			found = f
		}
	}
	if found == nil {
		return "", false, errNotIPA
	}
	if found.UncompressedSize64 > maxInfoPlist {
		return "", false, fmt.Errorf("%s is larger than 1 MiB", path.Base(found.Name))
	}
	rc, err := found.Open()
	if err != nil {
		return "", false, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxInfoPlist+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > maxInfoPlist {
		return "", false, fmt.Errorf("%s is larger than 1 MiB", path.Base(found.Name))
	}
	if bytes.HasPrefix(data, []byte("bplist00")) {
		return "", false, nil
	}
	id, err = plistBundleID(data)
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// plistBundleID reads CFBundleIdentifier from the top-level <dict> of an XML plist.
func plistBundleID(data []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	depth, inTop := 0, false
	wantNext := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("Info.plist has no CFBundleIdentifier")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local == "dict" && !inTop && depth == 2 {
				inTop = true
				continue
			}
			if inTop && depth == 3 {
				switch {
				case wantNext && t.Name.Local == "string":
					var s string
					if err := dec.DecodeElement(&s, &t); err != nil {
						return "", err
					}
					return strings.TrimSpace(s), nil
				case t.Name.Local == "key":
					var k string
					if err := dec.DecodeElement(&k, &t); err != nil {
						return "", err
					}
					depth--
					wantNext = strings.TrimSpace(k) == "CFBundleIdentifier"
					continue
				default:
					wantNext = false
				}
			}
		case xml.EndElement:
			depth--
			if t.Name.Local == "dict" && depth == 1 {
				return "", fmt.Errorf("Info.plist has no CFBundleIdentifier")
			}
		}
	}
}
