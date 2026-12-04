package tizen

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// cdHeader is a 47-byte central directory file header named "a".
func cdHeader() []byte {
	h := make([]byte, 47)
	copy(h, "PK\x01\x02")
	binary.LittleEndian.PutUint16(h[28:], 1)
	h[46] = 'a'
	return h
}

func eocdRecord(disk, dirDisk, recs, total uint16, dirSize, dirOff uint32, commentLen uint16) []byte {
	e := make([]byte, eocdSize)
	copy(e, "PK\x05\x06")
	binary.LittleEndian.PutUint16(e[4:], disk)
	binary.LittleEndian.PutUint16(e[6:], dirDisk)
	binary.LittleEndian.PutUint16(e[8:], recs)
	binary.LittleEndian.PutUint16(e[10:], total)
	binary.LittleEndian.PutUint32(e[12:], dirSize)
	binary.LittleEndian.PutUint32(e[16:], dirOff)
	binary.LittleEndian.PutUint16(e[20:], commentLen)
	return e
}

func writeRaw(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.wgt")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestZipBoundsExactPlacement(t *testing.T) {
	cases := map[string][]byte{
		// the reviewer's archive: many headers at offset 0, a separator, one header before the EOCD
		"directory offset ignored": bytes.Join([][]byte{
			bytes.Repeat(cdHeader(), 65537), {0}, cdHeader(), eocdRecord(0, 0, 1, 1, 47, 0, 0),
		}, nil),
		"trailing bytes after comment": bytes.Join([][]byte{
			cdHeader(), eocdRecord(0, 0, 1, 1, 47, 0, 2), []byte("ab"), []byte("x"),
		}, nil),
		"records on this disk differ from total": bytes.Join([][]byte{
			cdHeader(), eocdRecord(0, 0, 0, 1, 47, 0, 0),
		}, nil),
		"directory not adjacent to the EOCD": bytes.Join([][]byte{
			[]byte("junk!"), cdHeader(), eocdRecord(0, 0, 1, 1, 47, 0, 0),
		}, nil),
		"nonzero disk number": bytes.Join([][]byte{
			cdHeader(), eocdRecord(1, 0, 1, 1, 47, 0, 0),
		}, nil),
	}
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			n := countingZip(t)
			_, err := ReadWGTIdentity(writeRaw(t, b))
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("err %v", err)
			}
			if n.Load() != 0 {
				t.Fatalf("zip reader reached %d times", n.Load())
			}
		})
	}
}

func TestZipBoundsAcceptsExactLayout(t *testing.T) {
	p := writeRaw(t, bytes.Join([][]byte{cdHeader(), eocdRecord(0, 0, 1, 1, 47, 0, 2), []byte("ab")}, nil))
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := checkZipBounds(f); err != nil {
		t.Fatal(err)
	}
}
