package driver

import "testing"

func TestCapabilities(t *testing.T) {
	c := Capabilities{CapTap: Supported(), CapDPad: Unsupported("no dpad on phones")}
	if c.Get(CapTap).Status != StatusSupported || c.Get("teleport").Status != StatusUnsupported {
		t.Fatal("Get wrong")
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, st := range []Capability{Supported(), Limited("x")} {
		u := Capabilities{"teleport": st}
		if u.Get("teleport").Status != StatusUnsupported || u.Validate() == nil {
			t.Fatalf("unknown capability with %s treated as known", st.Status)
		}
	}
	if err := (Capabilities{CapFill: {Status: StatusLimited}}).Validate(); err == nil {
		t.Fatal("limited without reason accepted")
	}
	if len(AllCapabilities()) != 19 {
		t.Fatal("capability list changed")
	}
}

func TestBounds(t *testing.T) {
	b := Bounds{10, 20, 110, 70}
	if b.Width() != 100 || b.Height() != 50 || b.Area() != 5000 {
		t.Fatal("size wrong")
	}
	if x, y := b.Center(); x != 60 || y != 45 {
		t.Fatal("center wrong")
	}
	if !b.Intersects(Bounds{109, 69, 200, 200}) || b.Intersects(Bounds{110, 0, 200, 200}) {
		t.Fatal("exclusive edges wrong")
	}
	full := Bounds{0, 0, 100, 100}
	for _, e := range []Bounds{{50, 50, 50, 60}, {50, 50, 60, 50}, {60, 60, 50, 50}} {
		if e.Intersects(full) || full.Intersects(e) {
			t.Fatalf("empty or reversed %v intersects", e)
		}
	}
	if (Bounds{5, 5, 4, 10}).Valid() || !Platform("android-tv").Valid() || Platform("x").Valid() {
		t.Fatal("validity wrong")
	}
}
