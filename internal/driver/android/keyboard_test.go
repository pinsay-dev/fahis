package android

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const gboardFixture = "dumpsys_window_inputmethod_gboard_api37.txt"

func TestParseKeyboardRects(t *testing.T) {
	g := readADBFixture(t, gboardFixture)
	full := []driver.Bounds{{0, 1496, 1080, 2400}}
	noVisLine := strings.Replace(strings.Replace(g, "    isVisible=true\n", "", 1), "mViewVisibility=0x0", "mViewVisibility=0x8", 1)
	tests := []struct {
		name string
		in   string
		want []driver.Bounds
	}{
		{"gboard fixture", g, full},
		{"fahis ime api34", readADBFixture(t, "dumpsys_window_windows_suggestions_api34.txt"), nil},
		{"dumpsys_window", readADBFixture(t, "dumpsys_window.txt"), nil},
		{"not visible", strings.Replace(g, "isVisible=true", "isVisible=false", 1), nil},
		{"isVisible with trailing fields", strings.Replace(g, "isVisible=true", "isVisible=true mSomething=1", 1), full},
		{"insets 1 uses content insets", strings.Replace(g, "mTouchableInsets=3", "mTouchableInsets=1", 1), full},
		{"old dump hidden view", noVisLine, nil},
		{"two rects", strings.Replace(g, "touchable region=SkRegion((0,1496,1080,2400))", "touchable region=SkRegion((0,1496,540,2400)(540,1600,1080,2400))", 1),
			[]driver.Bounds{{0, 1496, 540, 2400}, {540, 1600, 1080, 2400}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseKeyboardRects(tc.in)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

type kbCalls struct{ click, actions atomic.Int32 }

func kbDriver(t *testing.T, imeOut string, imeErr error, elements []map[string]string) (*Driver, *kbCalls) {
	t.Helper()
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			if strings.Contains(strings.Join(args, " "), "dumpsys window InputMethod") {
				if imeErr != nil {
					return nil, nil, imeErr
				}
				return []byte(imeOut), nil, nil
			}
			return nil, nil, nil
		},
	}
	c := &kbCalls{}
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/elements":
			writeUIA2JSON(w, elements)
		case "/wd/hub/session/sess-1/element/el-1/rect":
			writeUIA2JSON(w, map[string]int{"x": 96, "y": 1459, "width": 888, "height": 108})
		case "/wd/hub/session/sess-1/element/el-1/click":
			c.click.Add(1)
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/actions":
			c.actions.Add(1)
			writeUIA2JSON(w, nil)
		default:
			http.NotFound(w, r)
		}
	})
	return New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2}), c
}

func TestExecTapRefusedUnderKeyboard(t *testing.T) {
	gboard := readADBFixture(t, gboardFixture)
	none := readADBFixture(t, "dumpsys_window_windows_suggestions_api34.txt")
	el := []map[string]string{{w3cElementKey: "el-1"}}
	act := func(pt [2]int) driver.ResolvedAction {
		return driver.ResolvedAction{
			Kind:    driver.KindTap,
			Bounds:  driver.Bounds{96, 1459, 984, 1567},
			Point:   pt,
			Locator: driver.Locator{ResourceID: "dev.pinsay.fahis.demo.nativeapp:id/open_list"},
		}
	}

	t.Run("point inside keyboard is refused", func(t *testing.T) {
		d, c := kbDriver(t, gboard, nil, el)
		_, err := d.Execute(context.Background(), act([2]int{927, 1513}))
		if err == nil {
			t.Fatal("want error")
		}
		if errcode.CodeOf(err) != errcode.PreconditionFailed {
			t.Errorf("code = %v", errcode.CodeOf(err))
		}
		if !strings.Contains(err.Error(), "on-screen keyboard") {
			t.Errorf("message = %q", err.Error())
		}
		e, ok := errcode.As(err)
		if !ok || e.Outcome != errcode.NotStarted {
			t.Errorf("outcome = %+v", e)
		}
		if c.click.Load() != 0 || c.actions.Load() != 0 {
			t.Errorf("click=%d actions=%d, want 0/0", c.click.Load(), c.actions.Load())
		}
	})
	t.Run("point above keyboard taps", func(t *testing.T) {
		d, c := kbDriver(t, gboard, nil, el)
		res, err := d.Execute(context.Background(), act([2]int{927, 1400}))
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if c.click.Load() != 1 || res.Outcome != driver.OutcomeConfirmed {
			t.Errorf("click=%d res=%+v", c.click.Load(), res)
		}
	})
	t.Run("no keyboard taps", func(t *testing.T) {
		d, c := kbDriver(t, none, nil, el)
		if _, err := d.Execute(context.Background(), act([2]int{927, 1513})); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if c.click.Load() != 1 {
			t.Errorf("click=%d", c.click.Load())
		}
	})
	t.Run("unreadable keyboard is no evidence", func(t *testing.T) {
		d, c := kbDriver(t, "", errors.New("adb: closed"), el)
		if _, err := d.Execute(context.Background(), act([2]int{927, 1513})); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if c.click.Load() != 1 {
			t.Errorf("click=%d", c.click.Load())
		}
	})
}

func TestExecLongPressRefusedUnderKeyboard(t *testing.T) {
	gboard := readADBFixture(t, gboardFixture)
	act := func(pt [2]int) driver.ResolvedAction {
		return driver.ResolvedAction{Kind: driver.KindLongPress, DurationMs: 600, Point: pt}
	}
	t.Run("inside keyboard is refused", func(t *testing.T) {
		d, c := kbDriver(t, gboard, nil, []map[string]string{})
		_, err := d.Execute(context.Background(), act([2]int{927, 1513}))
		if errcode.CodeOf(err) != errcode.PreconditionFailed {
			t.Fatalf("err = %v", err)
		}
		if c.actions.Load() != 0 {
			t.Errorf("actions=%d", c.actions.Load())
		}
	})
	t.Run("above keyboard long-presses", func(t *testing.T) {
		d, c := kbDriver(t, gboard, nil, []map[string]string{})
		if _, err := d.Execute(context.Background(), act([2]int{927, 1400})); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if c.actions.Load() != 1 {
			t.Errorf("actions=%d", c.actions.Load())
		}
	})
}
