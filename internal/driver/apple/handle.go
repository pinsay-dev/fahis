package apple

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const (
	handlePrefix  = "wda1:"
	maxHandleSize = 2 << 10
)

// handleData is what a stateless handle carries: enough to find the element again in a later WDA call and to
// check that the element found is the one that was observed.
type handleData struct {
	C string        `json:"c"`           // class
	I string        `json:"i"`           // accessibility identifier
	L string        `json:"l"`           // label
	P string        `json:"p,omitempty"` // placeholder, only when there is no identifier and no label
	B driver.Bounds `json:"b"`           // observed bounds in screenshot pixels
}

// encodeHandle returns the handle of n, or "" when it would exceed 2 KiB (the node is then coordinates only).
func encodeHandle(n *driver.RawNode) string {
	hd := handleData{C: n.Class, I: n.ResourceID, L: n.AccessibilityLabel, B: n.Bounds}
	if n.ResourceID == "" && n.AccessibilityLabel == "" {
		hd.P = n.Hint
	}
	b, err := json.Marshal(hd)
	if err != nil {
		return ""
	}
	h := handlePrefix + base64.RawURLEncoding.EncodeToString(b)
	if len(h) > maxHandleSize {
		return ""
	}
	return h
}

// rawHandle has every member as a pointer so that a missing member can be told from a zero one.
type rawHandle struct {
	C *string `json:"c"`
	I *string `json:"i"`
	L *string `json:"l"`
	P *string `json:"p"`
	B *[]*int `json:"b"`
}

// pxRect converts a frame in points to screenshot-pixel bounds exactly as ParseSource does: round, clamp to
// [0, maxCoord], right >= left and bottom >= top.
func pxRect(x, y, w, h, scale float64) [4]int {
	px := func(v float64) int { return int(math.Min(math.Max(math.Round(v*scale), 0), maxCoord)) }
	left, top := px(x), px(y)
	return [4]int{left, top, max(px(x+w), left), max(px(y+h), top)}
}

// decodeHandle reads a handle strictly: any bad prefix, encoding, duplicate, unknown or case-confusable member,
// missing member, wrong type, malformed class or malformed bounds is InvalidInput with a fixed message.
func decodeHandle(h string) (handleData, error) {
	bad := func() (handleData, error) {
		return handleData{}, errcode.New(errcode.InvalidInput, "element handle is not valid")
	}
	rest, ok := strings.CutPrefix(h, handlePrefix)
	if !ok || len(h) > maxHandleSize {
		return bad()
	}
	raw, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil || !bytes.HasPrefix(bytes.TrimLeft(raw, " \t\r\n"), []byte("{")) {
		return bad()
	}
	var r rawHandle
	if err := strictjson.Decode(raw, &r, strictjson.Options{MaxBytes: maxHandleSize}); err != nil {
		return bad()
	}
	if r.C == nil || r.I == nil || r.L == nil || r.B == nil || len(*r.B) != 4 || !strings.HasPrefix(*r.C, typeNS) || len(*r.C) <= len(typeNS) {
		return bad()
	}
	var b [4]int
	for i, v := range *r.B {
		if v == nil || *v < 0 || *v > maxCoord {
			return bad()
		}
		b[i] = *v
	}
	if b[0] > b[2] || b[1] > b[3] {
		return bad()
	}
	var p string
	if r.P != nil {
		p = *r.P
	}
	return handleData{C: *r.C, I: *r.I, L: *r.L, P: p, B: driver.Bounds{b[0], b[1], b[2], b[3]}}, nil
}
