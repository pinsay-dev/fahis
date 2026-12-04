package webos

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	arMagic         = "!<arch>\n"
	arHeaderSize    = 60
	maxIPKMembers   = 16
	maxIPKMember    = 64 << 20
	maxIPKFile      = 512 << 20
	maxControlTar   = 64
	maxControlBytes = 1 << 20
)

// IPKIdentity is what an .ipk's control file declares.
type IPKIdentity struct{ Package, Version string }

var errControlTooBig = errors.New("control archive exceeds 1 MiB uncompressed")

// capReader fails with errControlTooBig once more than n bytes were read.
type capReader struct {
	r io.Reader
	n int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, errControlTooBig
	}
	if int64(len(p)) > c.n {
		p = p[:c.n]
	}
	n, err := c.r.Read(p)
	c.n -= int64(n)
	return n, err
}

// ReadIPKIdentity reads Package and Version from control.tar.gz inside an .ipk (an ar archive holding
// debian-binary, control.tar.gz and data.tar.gz). Nothing is extracted.
func ReadIPKIdentity(path string) (IPKIdentity, error) {
	f, err := os.Open(path)
	if err != nil {
		return IPKIdentity{}, errcode.Wrap(errcode.InvalidInput, "ipk is not readable", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return IPKIdentity{}, errcode.Wrap(errcode.InvalidInput, "ipk is not readable", err)
	}
	if !st.Mode().IsRegular() {
		return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk is not a regular file")
	}
	total := st.Size()
	if total > maxIPKFile {
		return IPKIdentity{}, errcode.New(errcode.ResourceLimit, "ipk exceeds 512 MiB")
	}
	magic := make([]byte, len(arMagic))
	if _, err := io.ReadFull(f, magic); err != nil || string(magic) != arMagic {
		return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk is not an ar archive (bad magic)")
	}
	var control []byte
	seen := map[string]bool{}
	off := int64(len(arMagic))
	for members := 0; off < total; members++ {
		if members >= maxIPKMembers {
			return IPKIdentity{}, errcode.New(errcode.ResourceLimit, "ipk has more than 16 members")
		}
		hdr := make([]byte, arHeaderSize)
		if _, err := io.ReadFull(f, hdr); err != nil {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk has a truncated ar header")
		}
		if string(hdr[58:60]) != "`\n" {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk has a malformed ar header")
		}
		name := strings.TrimSuffix(strings.TrimRight(string(hdr[0:16]), " "), "/")
		size, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil || size < 0 {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk has an invalid ar member size")
		}
		if size > maxIPKMember {
			return IPKIdentity{}, errcode.New(errcode.ResourceLimit, "ipk member "+name+" exceeds 64 MiB")
		}
		off += arHeaderSize
		if off+size > total {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk member "+name+" is truncated")
		}
		if seen[name] {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk has a duplicate member "+name)
		}
		seen[name] = true
		if name == "control.tar.gz" {
			if control, err = readFull(f, size); err != nil {
				return IPKIdentity{}, err
			}
		}
		next := off + size + size%2 // members are 2-byte aligned
		if next > total {
			next = total
		}
		if _, err := f.Seek(next, io.SeekStart); err != nil {
			return IPKIdentity{}, errcode.Wrap(errcode.InvalidInput, "ipk is not seekable", err)
		}
		off = next
	}
	for _, need := range []string{"debian-binary", "control.tar.gz", "data.tar.gz"} {
		if !seen[need] {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "ipk has no "+need+" member")
		}
	}
	return parseControlTar(control)
}

func readFull(f *os.File, size int64) ([]byte, error) {
	b := make([]byte, size)
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "ipk member is unreadable", err)
	}
	return b, nil
}

func parseControlTar(gz []byte) (IPKIdentity, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return IPKIdentity{}, errcode.Wrap(errcode.InvalidInput, "control.tar.gz is not gzip", err)
	}
	defer zr.Close()
	tr := tar.NewReader(&capReader{r: zr, n: maxControlBytes})
	var body []byte
	found := false
	for n := 0; ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return IPKIdentity{}, controlErr(err)
		}
		if n++; n > maxControlTar {
			return IPKIdentity{}, errcode.New(errcode.ResourceLimit, "control.tar.gz has more than 64 entries")
		}
		if h.Name != "./control" && h.Name != "control" {
			continue
		}
		if found {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control.tar.gz has more than one control file")
		}
		found = true
		if body, err = io.ReadAll(tr); err != nil {
			return IPKIdentity{}, controlErr(err)
		}
	}
	if !found {
		return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control.tar.gz has no control file")
	}
	return parseControl(body)
}

func controlErr(err error) error {
	if errors.Is(err, errControlTooBig) {
		return errcode.New(errcode.ResourceLimit, "control.tar.gz exceeds 1 MiB uncompressed")
	}
	return errcode.Wrap(errcode.InvalidInput, "control.tar.gz is unreadable", err)
}

// parseControl reads the RFC822-style fields Package and Version (field names are case-insensitive).
func parseControl(body []byte) (IPKIdentity, error) {
	var id IPKIdentity
	var gotPkg, gotVer bool
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			break // a blank line ends the paragraph
		}
		if line[0] == ' ' || line[0] == '\t' {
			// continuation of a field we do not read
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control file has a malformed line")
		}
		field := strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch {
		case strings.EqualFold(field, "Package"):
			if gotPkg {
				return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control file repeats Package")
			}
			gotPkg, id.Package = true, v
		case strings.EqualFold(field, "Version"):
			if gotVer {
				return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control file repeats Version")
			}
			gotVer, id.Version = true, v
		}
	}
	if !gotPkg || !gotVer || id.Package == "" || id.Version == "" {
		return IPKIdentity{}, errcode.New(errcode.InvalidInput, "control file lacks Package or Version")
	}
	return id, nil
}
