//go:build !windows

package apple

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestVerifyOwnershipNeedsAnAddressLine(t *testing.T) {
	r := fnRunner(func(name string, _ []string) ([]byte, []byte, error) {
		if name == "lsof" {
			return []byte("p4242\nf4\n"), nil, nil
		}
		return []byte("/x/Devices/" + ownedUDID + "/data/y\n"), nil, nil
	})
	err := WDABuild{Run: r}.VerifyOwnership(t.Context(), 8100, ownedUDID)
	if errcode.CodeOf(err) != errcode.PolicyDenied || !strings.Contains(err.Error(), "no listener address") {
		t.Fatalf("err = %v", err)
	}
}

func TestDecodeHandleRejectsNullAndOutOfRangeBounds(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	n := len(f.requests())
	for _, js := range []string{
		`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[null,null,null,null]}`,
		`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[null,null,30,40]}`,
		`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[0,0,2000000000,10]}`,
		`{"c":"XCUIElementType","i":"a","l":"","b":[1,2,3,4]}`,
	} {
		h := handlePrefix + base64.RawURLEncoding.EncodeToString([]byte(js))
		if _, err := decodeHandle(h); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("decode %s: %v", js, err)
		}
		for _, k := range []driver.ActionKind{driver.KindTap, driver.KindLongPress, driver.KindFill} {
			_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: k, Handle: h, Text: "x", Replace: true})
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("%s %s: %v", k, js, err)
			}
		}
	}
	if len(f.requests()) != n {
		t.Fatal("an invalid handle reached WDA")
	}
}

func TestStopWithoutAProcessGroupSignalsNothing(t *testing.T) {
	if groupAlive(0) || groupAlive(-1) {
		t.Fatal("groupAlive must be false for pgid <= 0")
	}
	if err := signalGroup(0, 0); err != nil {
		t.Fatal(err)
	}
	if err := signalGroup(-1, 0); err != nil {
		t.Fatal(err)
	}
	if err := (&WDAProcess{}).Stop(); err != nil {
		t.Fatal(err)
	}
	if err := (*WDAProcess)(nil).Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestFillSecureTwinOfNonSecureWrapperIsUnverified(t *testing.T) {
	d, f, s, _ := fillRig(t)
	h := handleFor("XCUIElementTypeOther", "f", "", driver.Bounds{20, 200, 220, 280})
	s.redirect = map[string]string{"e3": "e7"}
	s.types = map[string]string{"e7": "XCUIElementTypeSecureTextField"}
	s.rects["e7"] = Rect{X: 10.5, Y: 100, Width: 100, Height: 40}
	a := fillAction(h, "hunter2")
	a.Secret = false
	res, err := d.Execute(t.Context(), a)
	if err != nil || res.Verification != driver.VerificationUnavailable || res.Outcome != driver.OutcomeConfirmed {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if countPaths(f, "/attribute/value") != 0 {
		t.Fatal("secure twin was read back")
	}
}
