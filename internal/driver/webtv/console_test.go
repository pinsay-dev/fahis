package webtv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
)

const (
	evLog  = `{"method":"Runtime.consoleAPICalled","params":{"type":%q,"args":%s,"timestamp":%f}}`
	evExc  = `{"method":"Runtime.exceptionThrown","params":{"timestamp":%f,"exceptionDetails":{"text":%q,"url":"https://h.test/a.js?v=1","lineNumber":4,"columnNumber":7,"exception":%s}}}`
	evEntr = `{"method":"Log.entryAdded","params":{"entry":{"source":"network","level":"error","text":"Failed to load resource","url":"https://h.test/x?token=S","timestamp":%f}}}`
)

// consoleFake answers ReadConsole's commands; ahead is how far the browser's clock is ahead of this computer's.
func consoleFake(t *testing.T, ahead time.Duration, runtime, log cdpReply) (*Driver, *fakeCDP) {
	t.Helper()
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		value := func(v any) cdpReply {
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "x", "value": v}}}
		}
		switch m {
		case "Runtime.evaluate":
			now := time.Now().Add(ahead).UnixMilli()
			if strings.Contains(string(p), "lastModified") {
				return value(now)
			}
			return value([]int64{now - 5000, now - 4000})
		case "Runtime.enable":
			return runtime
		case "Log.enable":
			return log
		}
		return cdpReply{code: -32601, msg: "nope"}
	})
	return &Driver{client: dialFake(t, f), opts: Options{Platform: driver.Tizen, PageWS: f.url()}}, f
}

func okReply(events ...string) cdpReply { return cdpReply{result: map[string]any{}, events: events} }

func readFake(t *testing.T, d *Driver, limit time.Duration) (ConsoleLog, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	return d.ReadConsole(ctx)
}

func TestReadConsoleLines(t *testing.T) {
	const ahead = 90 * time.Second
	now := time.Now()
	at := float64(now.Add(ahead).UnixMicro()) / 1000
	d, _ := consoleFake(t, ahead, okReply(
		fmt.Sprintf(evLog, "log", `[{"type":"string","value":"%c a %s %d%%"},{"type":"string","value":"color:red"},{"type":"string","value":"x"},{"type":"number","value":5}]`, at),
		fmt.Sprintf(evLog, "warning", `[{"type":"object","className":"Object","description":"Object","preview":{"properties":[{"name":"k","value":"IN-OBJECT"}]}},{"type":"object","subtype":"array","className":"Array","description":"Array(3)"},{"type":"function","className":"Function","description":"function(){return 'IN-FUNCTION'}"},{"type":"symbol","description":"Symbol(IN-SYMBOL)"},{"type":"object","subtype":"regexp","className":"RegExp","description":"/IN-REGEXP/"},{"type":"object","subtype":"null","value":null},{"type":"undefined"}]`, at),
		fmt.Sprintf(evLog, "error", `[{"type":"object","subtype":"error","className":"TypeError","description":"TypeError: one\ntwo\n    at f (https://h.test/a.js?v=1:3:9)\n    at https://h.test/b.js:1:2\n    at new C (x.js:5:6)\n    at g (y.js:7:8)"}]`, at),
		fmt.Sprintf(evExc, at, "Uncaught", `{"type":"string","value":"thrown"}`),
		fmt.Sprintf(evExc, at, "Uncaught (in promise)", `{"type":"object","className":"Object","description":"Object"}`),
	), okReply(fmt.Sprintf(evEntr, at)))
	l, err := readFake(t, d, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range l.Entries {
		got = append(got, fmt.Sprintf("%s/%s %s %s %v", e.Source, e.Level, e.Text, e.URL, e.Places))
		if off := e.At.Sub(now).Abs(); off > l.ClockError+time.Millisecond {
			t.Errorf("a line is %v from its time, clock error %v", off, l.ClockError)
		}
	}
	want := []string{
		"console/log  a x 5%  []",
		"console/warning Object Array(3) Function Symbol RegExp null undefined  []",
		"console/error TypeError: one\ntwo  [{f https://h.test/a.js?v=1 3 9} { https://h.test/b.js 1 2} {new C x.js 5 6}]",
		"exception/error thrown  [{ https://h.test/a.js?v=1 5 8}]",
		"rejection/error Object  [{ https://h.test/a.js?v=1 5 8}]",
		"browser/error Failed to load resource https://h.test/x?token=S []",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if l.ClockError <= 0 || l.PageStart.IsZero() || !l.PageLoaded.After(l.PageStart) || l.Full {
		t.Errorf("clock error %v, page %v to %v, full %v", l.ClockError, l.PageStart, l.PageLoaded, l.Full)
	}
}

func TestReadConsoleSkipsALongLine(t *testing.T) {
	at := float64(time.Now().UnixMicro()) / 1000
	long := fmt.Sprintf(evLog, "log", `[{"type":"string","value":"`+strings.Repeat("y", maxConsoleMessage)+`"}]`, at)
	d, f := consoleFake(t, 0, okReply(long, fmt.Sprintf(evLog, "error", `[{"type":"string","value":"after"}]`, at)), okReply())
	l, err := readFake(t, d, 2*time.Second)
	if err != nil || l.TooLong != 1 || len(l.Entries) != 1 || l.Entries[0].Text != "after" || !l.Full {
		t.Fatalf("%+v %v", l, err)
	}
	if err := d.client.Call(t.Context(), "Runtime.evaluate", nil, nil); err != nil {
		t.Errorf("the test's connection: %v", err)
	}
	if n := len(f.methods()); n != clockSamples+1+2+1 {
		t.Errorf("%d commands: %v", n, f.methods())
	}
}

func TestReadConsoleFull(t *testing.T) {
	at := float64(time.Now().UnixMicro()) / 1000
	events := make([]string, consoleKeeps)
	for i := range events {
		events[i] = fmt.Sprintf(evLog, "debug", `[{"type":"number","value":1}]`, at)
	}
	d, _ := consoleFake(t, 0, okReply(events...), okReply())
	if l, err := readFake(t, d, 2*time.Second); err != nil || !l.Full || len(l.Entries) != consoleKeeps {
		t.Fatalf("%d lines, full %v, %v", len(l.Entries), l.Full, err)
	}
}

func TestReadConsoleFailures(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	for name, c := range map[string]struct {
		runtime cdpReply
		ws      string
		want    string
	}{
		"hangs":       {runtime: cdpReply{hang: true}, want: ConsoleNoAnswer},
		"no command":  {runtime: cdpReply{code: -32601, msg: "SECRET"}, want: ConsoleNoCommand},
		"closes":      {runtime: cdpReply{drop: true}, want: ConsoleClosed},
		"no address":  {ws: "-", want: ConsoleRefused},
		"not a page":  {ws: "ws" + strings.TrimPrefix(srv.URL, "http") + "/x", want: ConsoleRefused},
		"not at home": {ws: "ws://192.0.2.1/x", want: ConsoleRefused},
	} {
		t.Run(name, func(t *testing.T) {
			d, _ := consoleFake(t, 0, c.runtime, okReply())
			switch c.ws {
			case "":
			case "-":
				d.opts.PageWS = ""
			default:
				d.opts.PageWS = c.ws
			}
			start := time.Now()
			_, err := readFake(t, d, 300*time.Millisecond)
			var ce *ConsoleError
			if !errors.As(err, &ce) || ce.Reason != c.want || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("%v, want %s", err, c.want)
			}
			if took := time.Since(start); took > time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

func TestReadConsoleClockUnknown(t *testing.T) {
	f := newFakeCDP(t, func(m string, _ json.RawMessage) cdpReply {
		if m == "Runtime.evaluate" {
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "object"}, "exceptionDetails": map[string]any{"text": "Uncaught"}}}
		}
		return okReply()
	})
	d := &Driver{client: dialFake(t, f), opts: Options{PageWS: f.url()}}
	if l, err := readFake(t, d, time.Second); err != nil || l.ClockError != 0 || !l.PageStart.IsZero() {
		t.Errorf("%+v %v", l, err)
	}
}

// Only lines that are stack frames leave an error's message.
func TestSplitErrorKeepsTheMessage(t *testing.T) {
	for _, c := range []struct {
		desc, msg string
		places    int
	}{
		{"Error: failed\n at phase 2", "Error: failed\n at phase 2", 0},
		{"Error: failed\n at phase 2\n    at f (https://h.test/a.js:3:9)\n    at https://h.test/b.js:1:2", "Error: failed\n at phase 2", 2},
		{"Error: one\ntwo\n    at Array.map (<anonymous>)\n    at g (y.js:7:8)", "Error: one\ntwo", 1},
		{"Error: one\n    at async Promise.all (index 0)\n    at async h (y.js:7:8)", "Error: one", 1},
		{"Error: one\n    at eval (eval at f (a.js:1:2), <anonymous>:3:4)\n    at odd frame\n    at g (y.js:7:8)", "Error: one", 2},
		{"Error: one\n    at <anonymous>\n    at native", "Error: one", 0},
		{"Error: one", "Error: one", 0},
		{"", "", 0},
	} {
		if msg, places := splitError(c.desc); msg != c.msg || len(places) != c.places {
			t.Errorf("%q\n got %q, %d places %v\nwant %q, %d", c.desc, msg, len(places), places, c.msg, c.places)
		}
	}
}

// A known value can lie across an error's message and its stack, whatever the frames look like: it is masked in the whole
// description, before the two are parted.
func TestReadConsoleMasksAnErrorBeforeItIsParted(t *testing.T) {
	at := float64(time.Now().UnixMicro()) / 1000
	const last = "\n    at privateFn (https://h.test/private.js:1:2)"
	for _, stack := range []string{
		last,
		"\n    at get privateProp (https://h.test/private.js:1:2)",
		"\n    at Array.map (<anonymous>)" + last,
		"\n    at async Promise.all (index 0)" + last,
		"\n    at <anonymous>\n    at native",
		"\n    at eval (eval at privateFn (https://h.test/private.js:1:2), <anonymous>:3:4)",
		"\n    at privateFn (file:///Users/private name/private.js:1:2)",
		"\n    at Object.fn [as private alias] (https://h.test/private.js:1:2)",
		"\n at phase 2",
	} {
		value := "SensitivePhrase" + stack
		for name, known := range map[string]string{"as it is": value, "on one line": strings.Join(strings.Fields(value), " ")} {
			m, err := redact.NewLineMasker([]string{known})
			if err != nil {
				t.Fatal(err)
			}
			object, _ := json.Marshal([]remoteObject{{Type: "string", Value: json.RawMessage(`"got %s"`)}, {Type: "object", Subtype: "error", Description: "Error: " + value + "\n    at last (https://h.test/b.js:5:6)"}})
			exception, _ := json.Marshal(remoteObject{Type: "object", Subtype: "error", Description: "Error: " + value})
			// The browser names the place it was thrown at once more, outside the description.
			thrown := strings.Replace(fmt.Sprintf(evExc, at, "Uncaught", exception), "https://h.test/a.js?v=1", "https://h.test/private.js", 1)
			d, _ := consoleFake(t, 0, okReply(fmt.Sprintf(evLog, "error", object, at), thrown), okReply())
			l, err := readFake(t, d, 2*time.Second)
			if err != nil || len(l.Entries) != 2 {
				t.Fatalf("%+v %v", l, err)
			}
			for i, want := range []string{"got Error: [REDACTED]", "Error: [REDACTED]"} {
				if l.Entries[i].Render == nil {
					t.Fatalf("entry %d cannot be masked before it is parted", i)
				}
				text, places, cut := l.Entries[i].Render(m.Known)
				if !strings.Contains(stack, "private") && i == 1 { // no place in the stack: the browser's is not a part of the value
					places = nil
				}
				if text != want || cut || strings.Contains(strings.ToLower(fmt.Sprint(places)), "private") {
					t.Errorf("%q, value %s: entry %d is %q %v", stack, name, i, text, places)
				}
			}
			if _, places, _ := l.Entries[0].Render(m.Known); len(places) != 1 || places[0].Func != "last" {
				t.Errorf("%q: places %v", stack, places)
			}
		}
	}
}

// An error of more than 16 KiB keeps its message and first places, or says that it was cut.
func TestReadConsoleVeryLongErrors(t *testing.T) {
	at := float64(time.Now().UnixMicro()) / 1000
	const frame = "\n    at recurse (https://h.test/app.js:10:5)"
	known := "Known" + strings.Repeat("S", 600)
	m, err := redact.NewLineMasker([]string{known, "Phrase" + strings.Repeat(frame, 500)})
	if err != nil {
		t.Fatal(err)
	}
	read := func(desc string) (string, bool, int) {
		t.Helper()
		object, _ := json.Marshal([]remoteObject{{Type: "object", Subtype: "error", Description: desc}, {Type: "string", Value: json.RawMessage(`"next"`)}})
		d, _ := consoleFake(t, 0, okReply(fmt.Sprintf(evLog, "error", object, at)), okReply())
		l, err := readFake(t, d, 2*time.Second)
		if err != nil || len(l.Entries) != 1 || l.Entries[0].Render == nil {
			t.Fatalf("%+v %v", l, err)
		}
		text, places, cut := l.Entries[0].Render(m.Known)
		if cut {
			text, cut = m.CutLine(text, 500)
		} else {
			text, cut = m.Line(text, 500)
		}
		return text, cut, len(places)
	}
	for pad := range len(frame) + 1 { // the cut comes at every place of a frame
		msg := "Error: boom" + strings.Repeat("x", pad)
		if text, cut, places := read(msg + strings.Repeat(frame, 420)); text != msg+" next" || cut || places != maxPlaces {
			t.Fatalf("pad %d: %q, cut %v, %d places", pad, text, cut, places)
		}
	}
	odd := "Error: validation failed\n    at cached.js:1:2\n"
	for name, c := range map[string]struct {
		desc, want string
	}{
		"a frame inside the message":  {odd + "details: " + strings.Repeat("x ", 9000) + frame, strings.ReplaceAll(odd+"details: "+strings.Repeat("x ", 300), "\n", " ")[:500]},
		"no spaces":                   {"Error: " + strings.Repeat("m", 17000) + frame, "Error: " + strings.Repeat("m", 493)},
		"a long known value":          {"Error: " + strings.Repeat(known+" ", 30) + "TRAIL", ""},
		"dropped characters":          {strings.Repeat("\x01", 16400) + "Error: real", ""},
		"an email at the cut":         {"Error: " + strings.Repeat(known+" ", 26) + strings.Repeat("- ", 160) + strings.Repeat("someone@example.com,", 100), ""},
		"a value longer than is read": {"Error: Phrase" + strings.Repeat(frame, 500), "Error: "},
	} {
		text, cut, places := read(c.desc)
		if !cut || places != 0 || c.want != "" && text != c.want || strings.Contains(text, "SSS") || strings.Contains(text, "Phrase") || strings.Contains(text, "someone") || strings.Contains(text, "next") {
			t.Errorf("%s: %q, cut %v, %d places", name, text, cut, places)
		}
	}
}
