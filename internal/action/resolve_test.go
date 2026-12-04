package action

import (
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func testObs(locale, layoutDir string) *driver.RawObservation {
	return &driver.RawObservation{
		Platform:        driver.Android,
		AppID:           "com.example.app",
		Context:         driver.ContextNative,
		Window:          "MainActivity",
		Viewport:        driver.Viewport{Width: 1000, Height: 2000, Unit: "px"},
		Locale:          locale,
		LayoutDirection: layoutDir,
		CapturedAt:      time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
	}
}

func makeButton(id, text, handle string, bounds driver.Bounds) distiller.Element {
	return distiller.Element{
		Role:            distiller.RoleButton,
		Text:            text,
		ResourceID:      id,
		AccessibilityID: id,
		Bounds:          bounds,
		Enabled:         true,
		Visible:         true,
		Actions:         []string{"tap"},
		ParentIndex:     -1,
		Handle:          handle,
		Identity: distiller.Identity{
			Class:           "android.widget.Button",
			ResourceID:      id,
			AccessibilityID: id,
			Role:            distiller.RoleButton,
			Text:            text,
			Bounds:          bounds,
		},
	}
}

func TestResolveRefAndStale(t *testing.T) {
	store := snapshot.NewStore("sess_1")
	obs := testObs("en-US", "ltr")

	el1 := makeButton("com.example:id/submit", "Submit", "h-old", driver.Bounds{100, 200, 300, 280})
	snap1, err := store.Capture(obs, []distiller.Element{el1})
	if err != nil {
		t.Fatalf("capture 1: %v", err)
	}

	// Fresh capture with updated native handle, identical identity and bounds.
	el2 := makeButton("com.example:id/submit", "Submit", "h-fresh", driver.Bounds{100, 200, 300, 280})
	fresh, err := store.Capture(obs, []distiller.Element{el2})
	if err != nil {
		t.Fatalf("capture 2: %v", err)
	}

	ra, err := Resolve(Action{Op: OpTap, Target: refTarget(snap1.Elements[0].Ref)}, snap1, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("resolve fresh ref: %v", err)
	}
	if ra.Kind != driver.KindTap {
		t.Fatalf("got kind %q, want tap", ra.Kind)
	}
	if ra.Handle != "h-fresh" {
		t.Fatalf("got handle %q, want h-fresh", ra.Handle)
	}
	if ra.Point != [2]int{200, 240} {
		t.Fatalf("got point %v, want [200 240]", ra.Point)
	}
	if ra.SnapshotID != fresh.SnapshotID {
		t.Fatalf("got snapshotId %q, want %q", ra.SnapshotID, fresh.SnapshotID)
	}

	// Drift (bounds moved) -> STALE_REFERENCE.
	elMoved := makeButton("com.example:id/submit", "Submit", "h-moved", driver.Bounds{105, 200, 305, 280})
	freshMoved, err := store.Capture(obs, []distiller.Element{elMoved})
	if err != nil {
		t.Fatalf("capture 3: %v", err)
	}
	_, err = Resolve(Action{Op: OpTap, Target: refTarget(fresh.Elements[0].Ref)}, fresh, store, freshMoved, appPolicy)
	if got := errcode.CodeOf(err); got != errcode.StaleReference {
		t.Fatalf("got %s (%v), want STALE_REFERENCE", got, err)
	}
}

func TestResolveSelectorAmbiguousAndNotFound(t *testing.T) {
	store := snapshot.NewStore("sess_2")
	obs := testObs("en-US", "ltr")

	b1 := makeButton("com.example:id/item1", "Buy", "h1", driver.Bounds{0, 0, 100, 50})
	b2 := makeButton("com.example:id/item2", "Buy", "h2", driver.Bounds{0, 60, 100, 110})
	fresh, err := store.Capture(obs, []distiller.Element{b1, b2})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	_, err = Resolve(Action{
		Op:     OpTap,
		Target: &Target{Selector: &selector.Selector{Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: "Buy"}}}},
	}, fresh, store, fresh, appPolicy)
	if got := errcode.CodeOf(err); got != errcode.AmbiguousSelector {
		t.Fatalf("got %s (%v), want AMBIGUOUS_SELECTOR", got, err)
	}

	_, err = Resolve(Action{
		Op:     OpTap,
		Target: &Target{Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/missing"}}},
	}, fresh, store, fresh, appPolicy)
	if got := errcode.CodeOf(err); got != errcode.ElementNotFound {
		t.Fatalf("got %s (%v), want ELEMENT_NOT_FOUND", got, err)
	}
}

func TestResolvePolicySecretEnvAndApps(t *testing.T) {
	store := snapshot.NewStore("sess_3")
	obs := testObs("en-US", "ltr")
	input := distiller.Element{
		Role:            distiller.RoleInput,
		ResourceID:      "com.example:id/pw",
		AccessibilityID: "pw",
		Bounds:          driver.Bounds{10, 10, 210, 70},
		Enabled:         true,
		Visible:         true,
		Actions:         []string{"fill"},
		ParentIndex:     -1,
		Handle:          "h-pw",
		Identity: distiller.Identity{
			Class:           "android.widget.EditText",
			ResourceID:      "com.example:id/pw",
			AccessibilityID: "pw",
			Role:            distiller.RoleInput,
			Text:            "existing",
			Bounds:          driver.Bounds{10, 10, 210, 70},
		},
	}
	fresh, err := store.Capture(obs, []distiller.Element{input})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	t.Setenv("FAHIS_TEST_SECRET", "s3cr3t!")

	// Disallowed secretEnv -> POLICY_DENIED.
	_, err = Resolve(Action{
		Op:        OpFill,
		Target:    refTarget(fresh.Elements[0].Ref),
		SecretEnv: "FAHIS_TEST_SECRET",
	}, fresh, store, fresh, appPolicy)
	if got := errcode.CodeOf(err); got != errcode.PolicyDenied {
		t.Fatalf("got %s (%v), want POLICY_DENIED", got, err)
	}

	// Allowed secretEnv -> resolves from env and marks Secret=true, Locator.Text empty.
	ra, err := Resolve(Action{
		Op:        OpFill,
		Target:    refTarget(fresh.Elements[0].Ref),
		SecretEnv: "FAHIS_TEST_SECRET",
	}, fresh, store, fresh, Policy{AllowedApps: []string{"com.example.app"}, AllowedSecretEnv: []string{"FAHIS_TEST_SECRET"}})
	if err != nil {
		t.Fatalf("resolve allowed secretEnv: %v", err)
	}
	if !ra.Secret || ra.Text != "s3cr3t!" {
		t.Fatalf("got secret=%v text=%q, want secret=true text=s3cr3t!", ra.Secret, ra.Text)
	}
	if ra.Locator.Text != "" {
		t.Fatalf("secret fill must clear Locator.Text, got %q", ra.Locator.Text)
	}

	// Disallowed app for launch/terminate -> POLICY_DENIED.
	for _, op := range []string{OpLaunch, OpTerminate} {
		_, err = Resolve(Action{Op: op, AppID: "com.evil.app"}, fresh, store, fresh, Policy{AllowedApps: []string{"com.example.app"}})
		if got := errcode.CodeOf(err); got != errcode.PolicyDenied {
			t.Fatalf("%s disallowed app: got %s (%v), want POLICY_DENIED", op, got, err)
		}
		ra, err = Resolve(Action{Op: op, AppID: "com.example.app"}, fresh, store, fresh, Policy{AllowedApps: []string{"com.example.app"}})
		if err != nil {
			t.Fatalf("%s allowed app: %v", op, err)
		}
		if ra.TargetApp != "com.example.app" {
			t.Fatalf("got targetApp %q, want com.example.app", ra.TargetApp)
		}
	}
}

func TestResolvePhysicalSwipeUnderArabicLocale(t *testing.T) {
	store := snapshot.NewStore("sess_ar")
	obs := testObs("ar-SA", "rtl")
	fresh, err := store.Capture(obs, nil)
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	// Physical swipe left must move contact left (To.x < From.x) even under ar-SA / rtl.
	ra, err := Resolve(Action{Op: OpSwipe, Direction: "left"}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("resolve swipe left: %v", err)
	}
	if ra.Kind != driver.KindSwipe {
		t.Fatalf("got kind %q, want swipe", ra.Kind)
	}
	if ra.To[0] >= ra.From[0] {
		t.Fatalf("physical swipe left under ar-SA must move left (to.x < from.x): from=%v to=%v", ra.From, ra.To)
	}
	if ra.From[1] != ra.To[1] {
		t.Fatalf("horizontal swipe changed y: from=%v to=%v", ra.From, ra.To)
	}
}

func TestResolveNavigateDirection(t *testing.T) {
	store := snapshot.NewStore("sess_nav")
	obs := testObs("ar-SA", "rtl")
	makePager := func(id, dir string) distiller.Element {
		return distiller.Element{
			Role:            distiller.RoleScrollContainer,
			ResourceID:      id,
			AccessibilityID: id,
			Bounds:          driver.Bounds{0, 100, 1000, 900},
			Enabled:         true,
			Visible:         true,
			LayoutDirection: dir,
			Actions:         []string{"swipe", "navigate"},
			ParentIndex:     -1,
			Identity: distiller.Identity{
				Class:      "androidx.viewpager2.widget.ViewPager2",
				ResourceID: id,
				Role:       distiller.RoleScrollContainer,
				Bounds:     driver.Bounds{0, 100, 1000, 900},
			},
		}
	}
	fresh, err := store.Capture(obs, []distiller.Element{
		makePager("pager_ltr", "ltr"),
		makePager("pager_rtl", "rtl"),
		makePager("pager_unknown", ""),
	})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	// LTR next -> finger left (to.x < from.x).
	ra, err := Resolve(Action{Op: OpNavigate, Target: refTarget(fresh.Elements[0].Ref), Direction: "next"}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("ltr next: %v", err)
	}
	if ra.To[0] >= ra.From[0] {
		t.Fatalf("ltr next should swipe left: from=%v to=%v", ra.From, ra.To)
	}

	// RTL next -> finger right (to.x > from.x); back -> finger left.
	ra, err = Resolve(Action{Op: OpNavigate, Target: refTarget(fresh.Elements[1].Ref), Direction: "next"}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("rtl next: %v", err)
	}
	if ra.To[0] <= ra.From[0] {
		t.Fatalf("rtl next should swipe right: from=%v to=%v", ra.From, ra.To)
	}
	ra, err = Resolve(Action{Op: OpNavigate, Target: refTarget(fresh.Elements[1].Ref), Direction: "back"}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("rtl back: %v", err)
	}
	if ra.To[0] >= ra.From[0] {
		t.Fatalf("rtl back should swipe left: from=%v to=%v", ra.From, ra.To)
	}

	// Unknown container direction without forwardSwipe -> UNSUPPORTED_CAPABILITY.
	_, err = Resolve(Action{Op: OpNavigate, Target: refTarget(fresh.Elements[2].Ref), Direction: "next"}, fresh, store, fresh, appPolicy)
	if got := errcode.CodeOf(err); got != errcode.UnsupportedCapability {
		t.Fatalf("unknown direction: got %s (%v), want UNSUPPORTED_CAPABILITY", got, err)
	}

	// Explicit forwardSwipe overrides unknown container direction.
	ra, err = Resolve(Action{Op: OpNavigate, Target: refTarget(fresh.Elements[2].Ref), Direction: "next", ForwardSwipe: "right"}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("explicit forwardSwipe: %v", err)
	}
	if ra.To[0] <= ra.From[0] {
		t.Fatalf("explicit forwardSwipe right should swipe right: from=%v to=%v", ra.From, ra.To)
	}
}

func TestResolveLocatorPlainAndSensitive(t *testing.T) {
	store := snapshot.NewStore("sess_loc")
	obs := testObs("en-US", "ltr")

	plain := makeButton("com.example:id/ok", "Continue", "h-ok", driver.Bounds{10, 20, 110, 60})
	plain.AccessibilityID = "ok"
	plain.Identity.AccessibilityID = "ok"

	sensitive := distiller.Element{
		Role:            distiller.RoleInput,
		Text:            "[REDACTED]",
		ResourceID:      "com.example:id/pin",
		AccessibilityID: "pin",
		Bounds:          driver.Bounds{10, 80, 210, 140},
		Enabled:         true,
		Visible:         true,
		Sensitive:       true,
		Actions:         []string{"tap", "fill"},
		ParentIndex:     -1,
		Handle:          "h-pin",
		Identity: distiller.Identity{
			Class:           "android.widget.EditText",
			ResourceID:      "com.example:id/pin",
			AccessibilityID: "pin",
			Role:            distiller.RoleInput,
			Text:            "1234",
			Bounds:          driver.Bounds{10, 80, 210, 140},
		},
	}

	fresh, err := store.Capture(obs, []distiller.Element{plain, sensitive})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}

	// Plain subject carries all four Locator fields.
	raPlain, err := Resolve(Action{Op: OpTap, Target: refTarget(fresh.Elements[0].Ref)}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("resolve plain: %v", err)
	}
	wantPlain := driver.Locator{
		Class:           "android.widget.Button",
		ResourceID:      "com.example:id/ok",
		AccessibilityID: "ok",
		Text:            "Continue",
	}
	if raPlain.Locator != wantPlain {
		t.Fatalf("plain locator = %+v, want %+v", raPlain.Locator, wantPlain)
	}

	// Sensitive subject yields empty Locator.Text while keeping Class, ResourceID, AccessibilityID.
	raSens, err := Resolve(Action{Op: OpTap, Target: refTarget(fresh.Elements[1].Ref)}, fresh, store, fresh, appPolicy)
	if err != nil {
		t.Fatalf("resolve sensitive: %v", err)
	}
	wantSens := driver.Locator{
		Class:           "android.widget.EditText",
		ResourceID:      "com.example:id/pin",
		AccessibilityID: "pin",
		Text:            "",
	}
	if raSens.Locator != wantSens {
		t.Fatalf("sensitive locator = %+v, want %+v", raSens.Locator, wantSens)
	}
}

// T23b D1: a fill on anything but an enabled editable field is refused before any driver call.
func TestResolveFillRequiresEditableSubject(t *testing.T) {
	store := snapshot.NewStore("sess_fill")
	obs := testObs("en-US", "ltr")
	label := makeButton("com.example:id/label", "Name", "h-label", driver.Bounds{10, 10, 210, 70})
	label.Role, label.Identity.Role, label.Identity.Class = distiller.RoleText, distiller.RoleText, "android.widget.TextView"
	label.Actions = []string{}
	button := makeButton("com.example:id/ok", "OK", "h-ok", driver.Bounds{10, 100, 210, 160})
	disabled := makeButton("com.example:id/name", "", "h-name", driver.Bounds{10, 200, 210, 260})
	disabled.Role, disabled.Identity.Role, disabled.Identity.Class = distiller.RoleInput, distiller.RoleInput, "android.widget.EditText"
	disabled.Enabled = false
	input := makeButton("com.example:id/email", "", "h-email", driver.Bounds{10, 300, 210, 360})
	input.Role, input.Identity.Role, input.Identity.Class = distiller.RoleInput, distiller.RoleInput, "android.widget.EditText"
	input.Actions = []string{"fill"}
	fresh, err := store.Capture(obs, []distiller.Element{label, button, disabled, input})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	text := "hello"
	for i, name := range []string{"label", "button", "disabled input"} {
		ra, err := Resolve(Action{Op: OpFill, Target: refTarget(fresh.Elements[i].Ref), Text: &text}, fresh, store, fresh, appPolicy)
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.PreconditionFailed || e.Outcome != errcode.NotStarted {
			t.Errorf("%s: err = %v, want PRECONDITION_FAILED/not_started", name, err)
		}
		if ra.Kind != "" || ra.Handle != "" || ra.Text != "" {
			t.Errorf("%s: resolved action %+v returned with the refusal", name, ra)
		}
	}
	ra, err := Resolve(Action{Op: OpFill, Target: refTarget(fresh.Elements[3].Ref), Text: &text}, fresh, store, fresh, appPolicy)
	if err != nil || ra.Kind != driver.KindFill || ra.Handle != "h-email" {
		t.Fatalf("editable input: ra=%+v err=%v, want a fill on h-email", ra, err)
	}
}

func TestResolveTapRequiresEnabledSubject(t *testing.T) {
	store := snapshot.NewStore("sess_tap_enabled")
	obs := testObs("en-US", "ltr")
	disabled := makeButton("com.example:id/off", "Off", "h-off", driver.Bounds{10, 10, 210, 70})
	disabled.Enabled = false
	enabled := makeButton("com.example:id/on", "On", "h-on", driver.Bounds{10, 100, 210, 160})
	fresh, err := store.Capture(obs, []distiller.Element{disabled, enabled})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	dur := 800
	for _, op := range []string{OpTap, OpLongPress} {
		var d *int
		if op == OpLongPress {
			d = &dur
		}
		ra, err := Resolve(Action{Op: op, Target: refTarget(fresh.Elements[0].Ref), DurationMs: d}, fresh, store, fresh, appPolicy)
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.PreconditionFailed || e.Outcome != errcode.NotStarted {
			t.Errorf("%s disabled: err = %v, want PRECONDITION_FAILED/not_started", op, err)
		}
		if ra.Kind != "" || ra.Handle != "" {
			t.Errorf("%s disabled: resolved action %+v returned with the refusal", op, ra)
		}
		ra, err = Resolve(Action{Op: op, Target: refTarget(fresh.Elements[1].Ref), DurationMs: d}, fresh, store, fresh, appPolicy)
		if err != nil || ra.Handle != "h-on" {
			t.Errorf("%s enabled: ra=%+v err=%v, want resolved on h-on", op, ra, err)
		}
	}
}

// appPolicy allows the foreground app every test observation reports (testObs).
var appPolicy = Policy{AllowedApps: []string{"com.example.app"}}

// TestResolveForegroundAppPolicy: subject and input actions need the foreground app in AllowedApps (SPEC 9.2,
// 17.4); an unknown foreground app never authorizes input; launch/terminate check only their target app.
func TestResolveForegroundAppPolicy(t *testing.T) {
	t.Setenv("FAHIS_TEST_SECRET", "s3cr3t!")
	onlyAllowed := Policy{AllowedApps: []string{"com.example.allowed"}, AllowedSecretEnv: []string{"FAHIS_TEST_SECRET"}}

	for _, fg := range []string{"com.example.app", "com.google.android.apps.nexuslauncher", ""} {
		store := snapshot.NewStore("sess_fg")
		obs := testObs("en-US", "ltr")
		obs.AppID = fg
		btn := makeButton("com.example:id/submit", "Submit", "h1", driver.Bounds{100, 200, 300, 280})
		fresh, err := store.Capture(obs, []distiller.Element{btn})
		if err != nil {
			t.Fatalf("capture: %v", err)
		}
		ref := fresh.Elements[0].Ref
		actions := []Action{
			{Op: OpTap, Target: refTarget(ref)},
			{Op: OpLongPress, Target: refTarget(ref)},
			{Op: OpFill, Target: refTarget(ref), Text: strPtr("x")},
			{Op: OpFill, Target: refTarget(ref), SecretEnv: "FAHIS_TEST_SECRET"},
			{Op: OpSwipe, Direction: "left"},
			{Op: OpSwipe, Direction: "up", Target: refTarget(ref)},
			{Op: OpNavigate, Target: refTarget(ref), Direction: "next", ForwardSwipe: "left"},
			{Op: OpPressDPad, Key: "SELECT"},
			{Op: OpPressDPad, Key: "HOME"},
		}
		for _, a := range actions {
			ra, err := Resolve(a, fresh, store, fresh, onlyAllowed)
			if got := errcode.CodeOf(err); got != errcode.PolicyDenied {
				t.Fatalf("foreground %q op %s: got %s (%v), want POLICY_DENIED", fg, a.Op, got, err)
			}
			if ra.Text != "" || ra.Handle != "" {
				t.Fatalf("foreground %q op %s: denied resolve leaked a subject or text: %+v", fg, a.Op, ra)
			}
		}

		// The allowed app can still be launched or terminated from any foreground (e.g. after HOME).
		for _, op := range []string{OpLaunch, OpTerminate} {
			ra, err := Resolve(Action{Op: op, AppID: "com.example.allowed"}, fresh, store, fresh, onlyAllowed)
			if err != nil {
				t.Fatalf("foreground %q %s allowed app: %v", fg, op, err)
			}
			if ra.TargetApp != "com.example.allowed" {
				t.Fatalf("got targetApp %q", ra.TargetApp)
			}
		}
	}

	// Positive control: the same tap resolves when the foreground app is allowed.
	store := snapshot.NewStore("sess_fg_ok")
	obs := testObs("en-US", "ltr")
	obs.AppID = "com.example.allowed"
	fresh, err := store.Capture(obs, []distiller.Element{makeButton("com.example:id/submit", "Submit", "h1", driver.Bounds{100, 200, 300, 280})})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if _, err := Resolve(Action{Op: OpTap, Target: refTarget(fresh.Elements[0].Ref)}, fresh, store, fresh, onlyAllowed); err != nil {
		t.Fatalf("allowed foreground tap: %v", err)
	}
}
