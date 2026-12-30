package session

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

var (
	atField = driver.Bounds{10, 210, 510, 290}
	atLabel = driver.Bounds{10, 310, 510, 390}
	atOther = driver.Bounds{10, 410, 510, 490}
)

const homeActivity = "com.example.app/.HomeActivity"

func hidden(n *driver.RawNode) *driver.RawNode {
	no := false
	n.Displayed = &no
	return n
}

// loginScreen is a screen whose field holds text and whose label holds label.
func loginScreen(text, label string) driver.RawObservation {
	return sampleObs(
		rawField("com.example:id/field", text, "h-field", atField),
		rawLabel("com.example:id/label", label, atLabel),
		rawLabel("com.example:id/other", "nothing private", atOther),
	)
}

// typedPicture types text on an empty login screen, shows then, and returns the places a failure picture hides.
func typedPicture(t *testing.T, text string, then driver.RawObservation, p redact.Policy) ([]driver.Bounds, error) {
	t.Helper()
	form := loginScreen("", "Nobody")
	form.FrontWindow, then.FrontWindow = "1", "1"
	return typedPictureFrom(t, text, form, then, p)
}

func typedPictureFrom(t *testing.T, text string, form, then driver.RawObservation, p redact.Policy) ([]driver.Bounds, error) {
	t.Helper()
	d := newFakeDriver(form)
	s := New("sess_typed", d, p, time.Minute)
	t.Cleanup(func() { s.Close(context.Background()) })
	s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
	if _, _, err := s.Do(context.Background(), fillWithText(text), allowExample); err != nil {
		t.Fatalf("fill: %v", err)
	}
	return pictureOf(s, d, then)
}

// Without the id of the window in front a sheet over the form looks like the form itself, with its text gone.
func TestFailurePictureWithoutWindowIDs(t *testing.T) {
	sheet := sampleObs(rawLabel("", "Sheet", atOther))
	if got, err := typedPictureOn(t, "zebra-7", "", sheet); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("a screen without the text: hidden places %v, err %v, want no picture", got, err)
	}
	if got, err := typedPictureOn(t, "zebra-7", "", loginScreen("zebra-7", "Nobody")); err != nil || !slices.Equal(got, []driver.Bounds{atField}) {
		t.Fatalf("the form: hidden places %v, err %v", got, err)
	}
	home := sampleObs(rawLabel("", "Home", atOther))
	home.Window = homeActivity
	if got, err := typedPictureOn(t, "zebra-7", "", home); err != nil || len(got) != 0 {
		t.Fatalf("another activity: hidden places %v, err %v", got, err)
	}
}

// typedPictureOn is typedPicture on an Android whose window in front has the id window ("" when it is not told).
func typedPictureOn(t *testing.T, text, window string, then driver.RawObservation) ([]driver.Bounds, error) {
	t.Helper()
	form := loginScreen("", "Nobody")
	form.FrontWindow, then.FrontWindow = window, window
	return typedPictureFrom(t, text, form, then, redact.Policy{})
}

func pictureOf(s *Session, d *fakeDriver, shows driver.RawObservation) ([]driver.Bounds, error) {
	d.shotHook = func(context.Context) (driver.Image, error) { return driver.Image{PNG: []byte("x")}, nil }
	d.observeHook = func(context.Context) (driver.RawObservation, error) { return shows, nil }
	var got []driver.Bounds
	_, _, err := s.MaskedFailureScreenshot(context.Background(), func(p []byte, _, _ *snapshot.Snapshot, before, after []driver.Bounds) ([]byte, error) {
		if !slices.Equal(before, after) {
			return nil, errTypedPlaces
		}
		got = after
		return p, nil
	})
	return got, err
}

func TestFailurePictureHidesWhatWasTyped(t *testing.T) {
	container := func(o driver.RawObservation, label string) driver.RawObservation {
		o.Root.AccessibilityLabel = label
		return o
	}
	empty := loginScreen("Email", "Nobody")
	empty.Root.Children[0].Hint = "Email"
	for _, tc := range []struct {
		name, typed string
		shows       driver.RawObservation
		want        []driver.Bounds
	}{
		{"the field", "zebra-7", loginScreen("zebra-7", "Nobody"), []driver.Bounds{atField}},
		{"another element", "zebra-7", loginScreen("zebra-7", "Welcome zebra-7!"), []driver.Bounds{atField, atLabel}},
		{"the field when the app writes the text in another way", "5551234567", loginScreen("555 123 4567", "Nobody"), []driver.Bounds{atField}},
		{"the field with a part of the text", "zebra-7", loginScreen("zeb", "Nobody"), []driver.Bounds{atField}},
		{"not the field when it is empty again", "zebra-7", empty, nil},
		{"the field when it tells no text", "zebra-7", loginScreen("", "Nobody"), []driver.Bounds{atField}},
		{"one letter only where it stands alone", "e", loginScreen("e", "nothing here: e"), []driver.Bounds{atField, atLabel}},
		{"one letter not inside words", "e", loginScreen("e", "Welcome here"), []driver.Bounds{atField}},
		{"not a container whose label repeats what is inside", "zebra-7", container(loginScreen("zebra-7", "Nobody"), "Sign in zebra-7"), []driver.Bounds{atField}},
		{"a screen without it", "zebra-7", sampleObs(rawLabel("com.example:id/label", "Home", atLabel)), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := typedPicture(t, tc.typed, tc.shows, redact.Policy{})
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("hidden places %v, err %v, want %v", got, err, tc.want)
			}
		})
	}
}

// iOS calls everything behind an alert or a sheet not visible, although it shows.
func TestFailurePictureHidesWhatIsBehindAnAlert(t *testing.T) {
	o := loginScreen("zebra-7", "Welcome zebra-7")
	for _, n := range o.Root.Children {
		hidden(n)
	}
	o.Root.Children = append(o.Root.Children, rawLabel("", "Sign in failed", driver.Bounds{100, 900, 900, 1000}))
	got, err := typedPicture(t, "zebra-7", o, redact.Policy{SensitiveIDs: []string{"other"}})
	if want := []driver.Bounds{atField, atLabel, atOther}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("hidden places %v, err %v, want %v", got, err, want)
	}
}

func TestFailurePictureKeyIsNotTypedText(t *testing.T) {
	o := loginScreen("e", "Nobody")
	o.Root.Children = append(o.Root.Children, &driver.RawNode{Class: "XCUIElementTypeKey", AccessibilityLabel: "e", Bounds: driver.Bounds{0, 1500, 90, 1600}})
	got, err := typedPicture(t, "e", o, redact.Policy{})
	if err != nil || !slices.Equal(got, []driver.Bounds{atField}) {
		t.Fatalf("hidden places %v, err %v: a black key tells which one was typed", got, err)
	}
}

// window puts o in an Android window of its own.
func window(o driver.RawObservation, id string, at driver.Bounds) driver.RawObservation {
	o.Root.Bounds = at
	o.Root = &driver.RawNode{Class: "hierarchy", Bounds: driver.Bounds{0, 0, 1080, 1920}, Children: []*driver.RawNode{o.Root}}
	o.FrontWindow, o.Window = id, "com.example.app/.MainActivity"
	return o
}

func TestFailurePictureBehindAnotherWindow(t *testing.T) {
	full, small := driver.Bounds{0, 0, 1080, 1920}, driver.Bounds{100, 800, 980, 1200}
	page := func(text string) driver.RawObservation {
		// a dialog's window has a margin around its panel: the panel is what stays
		return sampleObs(&driver.RawNode{Class: "android.widget.LinearLayout", Bounds: driver.Bounds{130, 830, 950, 1170}, Children: []*driver.RawNode{
			rawLabel("", text, driver.Bounds{200, 900, 800, 1000}), rawLabel("", "OK", driver.Bounds{200, 1050, 800, 1150})}})
	}
	form := window(loginScreen("zebra-7", "Nobody"), "1", full)
	other := func(o driver.RawObservation, screen string) driver.RawObservation { o.Window = screen; return o }
	of := func(o driver.RawObservation, app string) driver.RawObservation { o.AppID = app; return o }
	outside := []driver.Bounds{{0, 0, 1 << 20, 830}, {0, 1170, 1 << 20, 1 << 20}, {0, 830, 130, 1170}, {950, 830, 1 << 20, 1170}}
	for _, tc := range []struct {
		name   string
		before func(*Session, *fakeDriver)
		shows  driver.RawObservation
		want   []driver.Bounds
		refuse bool
	}{
		{name: "a dialog: only the dialog stays", shows: window(page("Sign in failed"), "2", small), want: outside},
		{name: "a window over the whole screen of the same activity", shows: window(page("Sheet"), "2", full), refuse: true},
		{name: "another activity", shows: other(window(page("Home"), "2", full), homeActivity)},
		{name: "a dialog of the first activity, which came back", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, other(window(page("Home"), "2", full), homeActivity))
		}, shows: window(page("Sign in failed"), "3", small), want: outside},
		{name: "a dialog of another activity", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, other(window(page("Home"), "2", full), homeActivity))
		}, shows: other(window(page("News"), "3", small), homeActivity)},
		{name: "a sheet over the whole screen of the first activity, which came back", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, other(window(page("Home"), "2", full), homeActivity))
		}, shows: window(page("Sheet"), "3", full), refuse: true},
		{name: "a prompt of the system after another activity", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, other(window(page("Home"), "2", full), homeActivity))
		}, shows: of(other(window(page("Allow?"), "3", small), "com.android.permissioncontroller/.GrantPermissionsActivity"), "com.android.permissioncontroller"), want: outside},
		{name: "a fingerprint prompt after another activity", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, other(window(page("Home"), "2", full), homeActivity))
		}, shows: of(other(window(page("Touch the sensor"), "3", full), "BiometricPrompt"), "com.android.systemui"), refuse: true},
		{name: "a small window of an activity never seen over the form", shows: other(window(page("Oops"), "2", small), "com.example.app/.ErrorActivity"), want: outside},
		{name: "a window over the whole screen that does not name its activity", shows: other(window(page("Sheet"), "2", full), "PopupWindow:761eba4"), refuse: true},
		{name: "a launch of another app", before: func(s *Session, d *fakeDriver) {
			s.appMayRestart(action.OpLaunch, "com.example.two")
			_, _ = pictureOf(s, d, of(other(window(page("Two"), "2", full), "com.example.two/.MainActivity"), "com.example.two"))
		}, shows: window(page("Sign in failed"), "3", small), want: outside},
		{name: "a session that launched nothing, after one whose launch was never seen", before: func(s *Session, _ *fakeDriver) {
			s.KeepTyped(s.typed, "dev", "com.example.app")
			s.KeepTyped(s.typed, "dev", "")
		}, shows: window(page("Sheet"), "2", full), refuse: true},
		{name: "a window over the whole screen whose activity has no name", shows: other(window(page("Sheet"), "2", full), "com.example.app/"), refuse: true},
		{name: "the form again, now empty", shows: window(page("Sign in"), "1", full)},
		{name: "a new window after a start", before: func(s *Session, _ *fakeDriver) { s.KeepTyped(s.typed, "dev", "com.example.app") }, shows: window(page("Sign in"), "2", full)},
		{name: "a dialog that is still there after a start", before: func(s *Session, d *fakeDriver) {
			_, _ = pictureOf(s, d, window(page("Sign in failed"), "2", small))
			s.KeepTyped(s.typed, "dev", "com.example.app")
		}, shows: window(page("Sign in failed"), "2", small), want: outside},
		{name: "after the app's data was cleared", before: func(s *Session, _ *fakeDriver) { s.AppCleared("com.example.app") }, shows: window(page("Sign in"), "2", full)},
		{name: "after the app was ended", before: func(s *Session, _ *fakeDriver) { s.appMayRestart(action.OpTerminate, "com.example.app") }, shows: window(page("Sign in"), "2", full)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDriver(window(loginScreen("", "Nobody"), "1", full))
			s := New("sess_windows", d, redact.Policy{}, time.Minute)
			defer s.Close(context.Background())
			s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
			if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
				t.Fatalf("fill: %v", err)
			}
			if got, err := pictureOf(s, d, form); err != nil || !slices.Equal(got, []driver.Bounds{atField}) {
				t.Fatalf("the form: %v, %v", got, err)
			}
			if tc.before != nil {
				tc.before(s, d)
			}
			got, err := pictureOf(s, d, tc.shows)
			if tc.refuse {
				if errcode.CodeOf(err) != errcode.PolicyDenied {
					t.Fatalf("err %v, places %v, want no picture", err, got)
				}
				return
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("hidden places %v, err %v, want %v", got, err, tc.want)
			}
		})
	}
}

// A dialog can come up while Fahis types: the window was never read with the text in it.
func TestFailurePictureDialogDuringFill(t *testing.T) {
	full, small := driver.Bounds{0, 0, 1080, 1920}, driver.Bounds{100, 800, 980, 1200}
	dialog := window(sampleObs(rawLabel("", "Wrong code", driver.Bounds{200, 900, 800, 1000})), "2", small)
	d := newFakeDriver(window(loginScreen("", "Nobody"), "1", full))
	s := New("sess_during", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
	reads := 0
	d.observeHook = func(context.Context) (driver.RawObservation, error) {
		if reads++; reads > 1 {
			return dialog, nil
		}
		return window(loginScreen("", "Nobody"), "1", full), nil
	}
	if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
		t.Fatal(err)
	}
	got, err := pictureOf(s, d, dialog)
	if err != nil || len(got) != 4 {
		t.Fatalf("hidden places %v, err %v, want everything around the dialog", got, err)
	}
	// Ending another app changes nothing here.
	s.appMayRestart(action.OpTerminate, "com.example")
	if got, err := pictureOf(s, d, dialog); err != nil || len(got) != 4 {
		t.Fatalf("after another app was ended: hidden places %v, err %v", got, err)
	}
}

// Parts of iOS itself lie over the app: only an alert or a sheet says how much of it they hide. The home screen hides it.
func TestFailurePictureUnderTheSystemOnIOS(t *testing.T) {
	ios := func(app string, nodes ...*driver.RawNode) driver.RawObservation {
		o := sampleObs(nodes...)
		o.Platform, o.AppID, o.Window = driver.IOS, app, app
		return o
	}
	part := func(class string) *driver.RawNode {
		return &driver.RawNode{Class: class, AccessibilityLabel: "Save password?", Bounds: driver.Bounds{0, 1200, 1080, 1920}}
	}
	for _, tc := range []struct {
		name   string
		shows  driver.RawObservation
		places int
		refuse bool
	}{
		{"an alert", ios("com.apple.springboard", part("XCUIElementTypeAlert")), 4, false},
		{"a sheet", ios("com.apple.springboard", part("XCUIElementTypeSheet")), 4, false},
		{"something else of the system", ios("com.apple.springboard", part("XCUIElementTypeOther")), 0, true},
		{"the face prompt", ios("com.apple.CoreAuthUI", part("XCUIElementTypeOther")), 0, true},
		{"the home screen", ios("com.apple.springboard", part("XCUIElementTypeIcon")), 0, false},
		{"another app", ios("com.apple.mobilesafari", part("XCUIElementTypeOther")), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDriver(ios("com.example.app", rawLabel("", "Hello quokka-42", atLabel)))
			s := New("sess_ios", d, redact.Policy{SecretValues: []string{"quokka-42"}}, time.Minute)
			defer s.Close(context.Background())
			s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
			if _, err := s.Observe(context.Background()); err != nil {
				t.Fatal(err)
			}
			got, err := pictureOf(s, d, tc.shows)
			if refused := errcode.CodeOf(err) == errcode.PolicyDenied; refused != tc.refuse || len(got) != tc.places {
				t.Fatalf("hidden places %v, err %v", got, err)
			}
		})
	}
}

// The app can be back behind an alert, although another app or the home screen was read since.
func TestFailurePictureAlertAfterAnotherAppOnIOS(t *testing.T) {
	ios := func(app, class string) driver.RawObservation {
		o := sampleObs(&driver.RawNode{Class: class, AccessibilityLabel: "Allow?", Bounds: driver.Bounds{0, 1200, 1080, 1920}})
		o.Platform, o.AppID, o.Window = driver.IOS, app, app
		return o
	}
	for _, away := range []driver.RawObservation{ios("com.apple.mobilesafari", "XCUIElementTypeOther"), ios("com.apple.springboard", "XCUIElementTypeIcon")} {
		form := ios("com.example.app", "XCUIElementTypeOther")
		form.Root.Children = append(form.Root.Children, rawLabel("", "Hello quokka-42", atLabel))
		d := newFakeDriver(form)
		s := New("sess_ios_back", d, redact.Policy{SecretValues: []string{"quokka-42"}}, time.Minute)
		defer s.Close(context.Background())
		s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got, err := pictureOf(s, d, away); err != nil || len(got) != 0 {
			t.Fatalf("%s: hidden places %v, err %v", away.AppID, got, err)
		}
		if got, err := pictureOf(s, d, ios("com.apple.springboard", "XCUIElementTypeAlert")); err != nil || len(got) != 4 {
			t.Fatalf("an alert after %s: hidden places %v, err %v, want everything around it", away.AppID, got, err)
		}
		if got, err := pictureOf(s, d, ios("com.apple.CoreAuthUI", "XCUIElementTypeOther")); errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("the face prompt after %s: hidden places %v, err %v, want no picture", away.AppID, got, err)
		}
	}
}

// After a launch a window that covers the screen is a new one of the app, unless the system put it there or Fahis has
// already typed in the window before it.
func TestFailurePictureCoveredAfterALaunch(t *testing.T) {
	full := driver.Bounds{0, 0, 1080, 1920}
	page := func(id, app string) driver.RawObservation {
		o := window(sampleObs(rawLabel("", "Something", atLabel)), id, full)
		o.AppID = app
		return o
	}
	form := window(loginScreen("", "Nobody"), "1", full)
	setUp := func(t *testing.T) (*Session, *fakeDriver) {
		d := newFakeDriver(form)
		s := New("sess_launch", d, redact.Policy{}, time.Minute)
		t.Cleanup(func() { s.Close(context.Background()) })
		s.KeepTyped(&TypedStore{}, "dev", "com.example.app")
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatal(err)
		}
		return s, d
	}
	t.Run("a prompt of the system", func(t *testing.T) {
		s, d := setUp(t)
		if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
			t.Fatal(err)
		}
		s.KeepTyped(s.typed, "dev", "com.example.app")
		if got, err := pictureOf(s, d, page("2", "com.android.systemui")); errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("hidden places %v, err %v, want no picture", got, err)
		}
		if got, err := pictureOf(s, d, page("3", "com.example.app")); err != nil || len(got) != 0 {
			t.Fatalf("the app's new window: hidden places %v, err %v", got, err)
		}
	})
	refused := func(t *testing.T, s *Session, d *fakeDriver, shows driver.RawObservation) {
		t.Helper()
		if got, err := pictureOf(s, d, shows); errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("hidden places %v, err %v, want no picture", got, err)
		}
	}
	t.Run("the sheet of before the launch, after a prompt of the system", func(t *testing.T) {
		s, d := setUp(t)
		if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
			t.Fatal(err)
		}
		refused(t, s, d, page("2", "com.example.app"))
		s.KeepTyped(s.typed, "dev", "com.example.app")
		refused(t, s, d, page("3", "com.android.systemui"))
		refused(t, s, d, page("2", "com.example.app"))
	})
	t.Run("a sheet that a window of before the launch opens", func(t *testing.T) {
		s, d := setUp(t)
		if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
			t.Fatal(err)
		}
		dialog := window(sampleObs(rawLabel("", "Sign in failed", atLabel)), "2", driver.Bounds{100, 800, 980, 1200})
		for range 2 {
			if got, err := pictureOf(s, d, dialog); err != nil || len(got) != 4 {
				t.Fatalf("the dialog: hidden places %v, err %v", got, err)
			}
			s.KeepTyped(s.typed, "dev", "com.example.app")
		}
		if _, err := pictureOf(s, d, dialog); err != nil {
			t.Fatal(err)
		}
		refused(t, s, d, page("3", "com.example.app"))
	})
	t.Run("a sheet that opens while typing", func(t *testing.T) {
		s, d := setUp(t)
		s.KeepTyped(s.typed, "dev", "com.example.app")
		d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
			d.observeHook = func(context.Context) (driver.RawObservation, error) { return page("2", "com.example.app"), nil }
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
		}
		if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
			t.Fatal(err)
		}
		if got, err := pictureOf(s, d, page("2", "com.example.app")); errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("hidden places %v, err %v, want no picture", got, err)
		}
	})
}

func TestFailurePictureHiddenSensitiveFields(t *testing.T) {
	ssn, pw := hidden(rawField("", "123", "h1", atField)), hidden(rawField("", "•••", "h2", atLabel))
	ssn.Hint, pw.Password = "SSN", true
	got, err := typedPicture(t, "zebra-7", sampleObs(ssn, pw), redact.Policy{SensitiveLabels: []string{"SSN"}})
	if err != nil || !slices.Equal(got, []driver.Bounds{atField, atLabel}) {
		t.Fatalf("hidden places %v, err %v", got, err)
	}
}

// A second session of the run (another test) hides what the first one typed; a run that typed too much takes no picture.
func TestFailurePictureAcrossSessions(t *testing.T) {
	store := &TypedStore{}
	d := newFakeDriver(loginScreen("", "Nobody"))
	first := New("sess_1", d, redact.Policy{}, time.Minute)
	first.KeepTyped(store, "dev", "com.example.app")
	if _, _, err := first.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
		t.Fatal(err)
	}
	first.Close(context.Background())

	d = newFakeDriver(loginScreen("", "Nobody"))
	second := New("sess_2", d, redact.Policy{}, time.Minute)
	defer second.Close(context.Background())
	second.KeepTyped(store, "dev", "com.example.app")
	got, err := pictureOf(second, d, sampleObs(rawLabel("", "Last user: zebra-7", atLabel)))
	if err != nil || !slices.Equal(got, []driver.Bounds{atLabel}) {
		t.Fatalf("hidden places %v, err %v", got, err)
	}
	store.full = true
	if _, err := pictureOf(second, d, sampleObs()); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("a value was left out, so no picture can be masked: %v", err)
	}
}

func TestMaskedScreenshotIsNotAboutTypedText(t *testing.T) {
	d := newFakeDriver(loginScreen("", "Nobody"))
	d.shotHook = func(context.Context) (driver.Image, error) { return driver.Image{PNG: []byte("x")}, nil }
	s := New("sess_mcp", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	if _, _, err := s.Do(context.Background(), fillWithText("zebra-7"), allowExample); err != nil {
		t.Fatal(err)
	}
	if got, err := pictureOf(s, d, loginScreen("zebra-7", "zebra-7")); err != nil || got != nil {
		t.Fatalf("without KeepTyped nothing is remembered: %v, %v", got, err)
	}
}
