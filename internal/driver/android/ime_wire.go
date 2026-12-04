package android

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Protocol 1 of the Fahis IME (SPEC §13.3): a four-byte big-endian length, then a JSON UTF-8 payload.
const (
	imeProtocol     = 1
	imeMaxFrame     = 128 << 10
	imeMaxTextBytes = 64 << 10

	imeStatusOK          = "ok"
	imeStatusUnsupported = "unsupported"
	imeStatusNoEditor    = "no_editor"
	imeStatusError       = "error"
)

// imeWriteFrame writes header and payload in one Write, so n == 0 means nothing reached the peer.
func imeWriteFrame(w io.Writer, payload []byte) (int, error) {
	if len(payload) == 0 || len(payload) > imeMaxFrame {
		return 0, fmt.Errorf("IME frame length %d out of range", len(payload))
	}
	buf := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(buf, uint32(len(payload)))
	copy(buf[4:], payload)
	n, err := w.Write(buf)
	clear(buf)
	return n, err
}

// imeReadFrame reads one frame. A length of zero or above 128 KiB is an error; so is a stream that ends early
// (io.EOF before the header, io.ErrUnexpectedEOF inside the frame).
func imeReadFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > imeMaxFrame {
		return nil, fmt.Errorf("IME frame length %d out of range", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return buf, nil
}

// imeAuthPayload builds {"v":1,"token":"<base64>"} in a fresh slice the caller wipes; no string copy of the
// token is made.
func imeAuthPayload(token []byte) []byte {
	const head, tail = `{"v":1,"token":"`, `"}`
	enc := base64.StdEncoding.EncodedLen(len(token))
	out := make([]byte, len(head)+enc+len(tail))
	copy(out, head)
	base64.StdEncoding.Encode(out[len(head):], token)
	copy(out[len(head)+enc:], tail)
	return out
}

type imeCommand struct {
	V       int    `json:"v"`
	ID      string `json:"id"`
	Replace bool   `json:"replace"`
	Text    string `json:"text"`
}

// imeCommandPayload validates and encodes a command. HTML escaping is off so text is not inflated; control
// characters still expand to \u00XX, so the encoded frame is checked against 128 KiB as well.
func imeCommandPayload(id, text string, replace bool) ([]byte, error) {
	if !utf8.ValidString(text) {
		return nil, errcode.New(errcode.InvalidInput, "IME text is not valid UTF-8")
	}
	if len(text) > imeMaxTextBytes {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("IME text is %d bytes; the limit is %d UTF-8 bytes", len(text), imeMaxTextBytes))
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(imeCommand{V: imeProtocol, ID: id, Replace: replace, Text: text}); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "encoding the IME command failed", err)
	}
	payload := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	if len(payload) > imeMaxFrame {
		return nil, errcode.New(errcode.InvalidInput, "IME text encodes to a frame over 128 KiB (many control characters)")
	}
	return payload, nil
}

type imeResponseWire struct {
	ID         *string `json:"id"`
	Status     *string `json:"status"`
	CodePoints *int    `json:"codePoints"`
}

type imeResponse struct {
	ID         string
	Status     string
	CodePoints int
}

func imeDecodeResponse(payload []byte) (imeResponse, error) {
	var w imeResponseWire
	if err := strictjson.Decode(payload, &w, strictjson.Options{MaxBytes: imeMaxFrame, MaxDepth: 2}); err != nil {
		return imeResponse{}, err
	}
	if w.ID == nil || w.Status == nil || w.CodePoints == nil {
		return imeResponse{}, errors.New("IME response misses a member")
	}
	if *w.ID != "" && !imeValidRequestID(*w.ID) {
		return imeResponse{}, errors.New("IME response has a bad request ID")
	}
	switch *w.Status {
	case imeStatusOK, imeStatusUnsupported, imeStatusNoEditor, imeStatusError:
	default:
		return imeResponse{}, errors.New("IME response has an unknown status")
	}
	if *w.CodePoints < 0 || *w.CodePoints > imeMaxTextBytes {
		return imeResponse{}, errors.New("IME response code point count out of range")
	}
	return imeResponse{ID: *w.ID, Status: *w.Status, CodePoints: *w.CodePoints}, nil
}

// imeValidRequestID: 1 to 64 characters of [A-Za-z0-9._:-] (the IME enforces the same rule).
func imeValidRequestID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}
