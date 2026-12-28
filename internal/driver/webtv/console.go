package webtv

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Why the console could not be read (ConsoleError.Reason).
const (
	ConsoleNoAnswer  = "no_answer"  // nothing came back in time: the page or the browser hangs
	ConsoleRefused   = "refused"    // no second connection to the page
	ConsoleNoCommand = "no_command" // the browser lacks the commands
	ConsoleClosed    = "closed"     // the connection ended while it was read
)

// ConsoleError is a failed ReadConsole. It never holds text of the page or the browser.
type ConsoleError struct{ Reason string }

func (e *ConsoleError) Error() string { return "the console could not be read: " + e.Reason }

const (
	// maxConsoleMessage is the longest browser message read; a longer one is skipped and counted.
	maxConsoleMessage = 1 << 20
	// consoleKeeps is how many console lines a browser keeps (measured on Chromium 63 and Chrome 159); it drops older
	// ones sooner when they are long, at about consoleKeepsBytes in all.
	consoleKeeps      = 1000
	consoleKeepsBytes = 5 << 20
	clockSamples      = 5
	maxPlaces         = 3
)

// ConsoleEntry is one line the browser kept. Its texts are the page's own, not masked: mask them before they are stored,
// shown or logged.
type ConsoleEntry struct {
	At     time.Time // on this computer's clock
	Level  string    // error, warning, info, log or debug
	Source string    // console, exception, rejection or browser (the browser's own line, such as a failed request)
	Text   string
	URL    string // of a browser line, "" when it names none
	Places []Place
	// Render, set when the text holds an error, is Text and Places again, with known applied to the whole description of
	// the error before its message is parted from its stack: a private value can lie across both. The second result of known
	// says that it returned only the first part of a long text; cut, that this shows at the end of the text.
	Render func(known func(string) (string, bool)) (text string, places []Place, cut bool)
}

// Place is one place in the page's code.
type Place struct {
	Func, URL string
	Line, Col int
}

// ConsoleLog is what the browser kept, oldest first per source.
type ConsoleLog struct {
	Entries []ConsoleEntry
	// PageStart and PageLoaded are when the current document started and finished loading; zero when not known.
	PageStart, PageLoaded time.Time
	// ClockError bounds how far At can be from this computer's clock; 0 = it could not be measured.
	ClockError time.Duration
	TooLong    int  // lines over maxConsoleMessage, not read
	Full       bool // the browser's list was full: it may have dropped older lines, errors included
}

// ReadConsole reads what the browser kept of the page's console on a connection of its own, so nothing the page wrote can
// break the test's connection. It listens to nothing afterwards. The error is a *ConsoleError. ctx must have a deadline.
func (d *Driver) ReadConsole(ctx context.Context) (ConsoleLog, error) {
	if d.opts.PageWS == "" {
		return ConsoleLog{}, &ConsoleError{ConsoleRefused}
	}
	ws, err := dialWS(ctx, d.opts.PageWS, maxConsoleMessage)
	if err != nil {
		if ctx.Err() != nil || timedOut(err) {
			return ConsoleLog{}, &ConsoleError{ConsoleNoAnswer}
		}
		return ConsoleLog{}, &ConsoleError{ConsoleRefused}
	}
	defer func() { _ = ws.close() }()
	defer context.AfterFunc(ctx, func() { _ = ws.close() })()
	ws.skipLong = true
	r := &consoleReader{ws: ws}

	var log ConsoleLog
	offset, bound, err := r.clock(ctx)
	if err != nil {
		return ConsoleLog{}, err
	}
	log.ClockError = bound
	if log.PageStart, log.PageLoaded, err = r.pageTimes(ctx, offset); err != nil {
		return ConsoleLog{}, err
	}
	r.offset = offset
	// The browser sends what it kept before it answers the command.
	for _, m := range []string{"Runtime.enable", "Log.enable"} {
		if err := r.call(ctx, m, nil, nil); err != nil {
			return ConsoleLog{}, err
		}
	}
	log.Entries, log.TooLong = r.entries, r.tooLong
	log.Full = r.kept >= consoleKeeps || r.keptBytes >= consoleKeepsBytes || r.tooLong > 0
	return log, nil
}

func timedOut(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

type consoleReader struct {
	ws        *wsConn
	id        int64
	offset    time.Duration // the browser's clock minus this computer's
	entries   []ConsoleEntry
	kept      int
	keptBytes int
	tooLong   int
}

// call sends one command and reads until its answer, collecting the console lines that come before it.
func (r *consoleReader) call(ctx context.Context, method string, params, result any) error {
	fail := func() error {
		if ctx.Err() != nil {
			return &ConsoleError{ConsoleNoAnswer}
		}
		return &ConsoleError{ConsoleClosed}
	}
	r.id++
	body := map[string]any{"id": r.id, "method": method}
	if params != nil {
		body["params"] = params
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if _, err := r.ws.writeText(ctx, data); err != nil {
		return fail()
	}
	for {
		msg, err := r.ws.readMessage()
		if errors.Is(err, errLongMessage) {
			r.tooLong++
			continue
		}
		if err != nil {
			return fail()
		}
		var env envelope
		if strictjson.Decode(msg, &env, protocolJSON) != nil {
			return &ConsoleError{ConsoleClosed}
		}
		if env.ID == nil {
			r.event(env.Method, env.Params, len(msg))
			continue
		}
		switch {
		case *env.ID != r.id:
			continue
		case env.Error != nil:
			return &ConsoleError{ConsoleNoCommand}
		case result != nil && json.Unmarshal(env.Result, result) != nil:
			return &ConsoleError{ConsoleClosed}
		}
		return nil
	}
}

func (r *consoleReader) eval(ctx context.Context, expr string, out any) (ok bool, err error) {
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails json.RawMessage `json:"exceptionDetails"`
	}
	if err := r.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}, &res); err != nil {
		return false, err
	}
	return res.ExceptionDetails == nil && json.Unmarshal(res.Result.Value, out) == nil, nil
}

// clock measures the browser's clock against this computer's. new File(…).lastModified is the time the browser itself puts
// there: a page that replaces its own Date does not change it. bound is 0 when it could not be measured.
func (r *consoleReader) clock(ctx context.Context) (offset, bound time.Duration, err error) {
	low, high := time.Duration(math.MinInt64), time.Duration(math.MaxInt64)
	for range clockSamples {
		sent := time.Now()
		var ms float64
		ok, err := r.eval(ctx, "new File([],'').lastModified", &ms)
		if err != nil {
			return 0, 0, err
		}
		got := time.Now()
		if !ok || ms < 1e12 || ms > 1e14 {
			return 0, 0, nil
		}
		at := time.UnixMilli(int64(ms)) // the browser's clock was in [at, at+1ms) at some moment in [sent, got]
		low, high = max(low, at.Sub(got.Round(0))), min(high, at.Add(time.Millisecond).Sub(sent.Round(0)))
	}
	if low > high { // a clock was set meanwhile
		return 0, 0, nil
	}
	return low + (high-low)/2, (high-low)/2 + time.Millisecond, nil
}

func (r *consoleReader) pageTimes(ctx context.Context, offset time.Duration) (start, loaded time.Time, err error) {
	var ms []float64
	ok, err := r.eval(ctx, "[performance.timing.navigationStart,performance.timing.loadEventEnd]", &ms)
	if err != nil || !ok || len(ms) != 2 {
		return start, loaded, err
	}
	stamp := func(v float64) time.Time {
		if v < 1e12 || v > 1e14 {
			return time.Time{}
		}
		return time.UnixMilli(int64(v)).Add(-offset)
	}
	start, loaded = stamp(ms[0]), stamp(ms[1])
	if start.IsZero() || loaded.Before(start) {
		loaded = time.Time{}
	}
	return start, loaded, nil
}

type remoteObject struct {
	Type                string          `json:"type"`
	Subtype             string          `json:"subtype"`
	ClassName           string          `json:"className"`
	Value               json.RawMessage `json:"value"`
	UnserializableValue string          `json:"unserializableValue"`
	Description         string          `json:"description"`
}

func (r *consoleReader) event(method string, params json.RawMessage, size int) {
	switch method {
	case "Runtime.consoleAPICalled":
		var p struct {
			Type      string         `json:"type"`
			Args      []remoteObject `json:"args"`
			Timestamp float64        `json:"timestamp"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		r.kept++
		r.keptBytes += size
		if p.Type == "endGroup" {
			return
		}
		e := ConsoleEntry{Level: "log", Source: "console"}
		switch p.Type {
		case "error", "assert":
			e.Level = "error"
		case "warning", "info", "debug":
			e.Level = p.Type
		}
		render := func(known func(string) (string, bool)) (text string, places []Place, cut bool) {
			text = formatArgs(p.Args, func(desc string) string {
				msg, at, part := errorParts(desc, known)
				if len(places) == 0 {
					places = at
				}
				if part {
					cut = true
					return msg + cutMark
				}
				return msg
			})
			if cut { // what follows would stand after a part of something
				text, _, _ = strings.Cut(text, cutMark)
			}
			return text, places, cut
		}
		e.Text, e.Places, _ = render(asItIs)
		if p.Type == "clear" {
			e.Text, e.Places = "console.clear()", nil
		} else if slices.ContainsFunc(p.Args, func(a remoteObject) bool { return a.Subtype == "error" }) {
			e.Render = render
		}
		r.add(e, p.Timestamp)
	case "Runtime.exceptionThrown":
		var p struct {
			Timestamp        float64 `json:"timestamp"`
			ExceptionDetails struct {
				Text         string        `json:"text"`
				URL          string        `json:"url"`
				LineNumber   int           `json:"lineNumber"`
				ColumnNumber int           `json:"columnNumber"`
				Exception    *remoteObject `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		r.kept++
		r.keptBytes += size
		x := p.ExceptionDetails
		e := ConsoleEntry{Level: "error", Source: "exception", Text: x.Text}
		if strings.HasPrefix(x.Text, "Uncaught (in promise)") {
			e.Source = "rejection"
		}
		render := func(known func(string) (string, bool)) (text string, places []Place, cut bool) {
			text = x.Text
			hasStack := false
			if x.Exception != nil {
				text = argText(*x.Exception, func(desc string) string {
					_, stack := splitError(desc)
					hasStack = len(stack) > 0
					var msg string
					msg, places, cut = errorParts(desc, known)
					return msg
				})
			}
			if !hasStack && x.URL != "" { // with a stack it is the first place again, which known may have removed
				places = []Place{{URL: x.URL, Line: x.LineNumber + 1, Col: x.ColumnNumber + 1}}
			}
			return text, places, cut
		}
		e.Text, e.Places, _ = render(asItIs)
		if x.Exception != nil && x.Exception.Subtype == "error" {
			e.Render = render
		}
		r.add(e, p.Timestamp)
	case "Log.entryAdded":
		var p struct {
			Entry struct {
				Level     string  `json:"level"`
				Text      string  `json:"text"`
				URL       string  `json:"url"`
				Timestamp float64 `json:"timestamp"`
			} `json:"entry"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		e := ConsoleEntry{Level: "info", Source: "browser", Text: p.Entry.Text, URL: p.Entry.URL}
		switch p.Entry.Level {
		case "error", "warning":
			e.Level = p.Entry.Level
		case "verbose":
			e.Level = "debug"
		}
		r.add(e, p.Entry.Timestamp)
	}
}

func (r *consoleReader) add(e ConsoleEntry, ms float64) {
	if ms < 1e12 || ms > 1e14 {
		return
	}
	e.At = time.UnixMicro(int64(ms * 1000)).Add(-r.offset)
	r.entries = append(r.entries, e)
}

func asItIs(s string) (string, bool) { return s, false }

const cutMark = "\x00"

// errorParts applies known to an error's description and splits it. cut reports that a part of the message is missing.
func errorParts(desc string, known func(string) (string, bool)) (msg string, places []Place, cut bool) {
	text, cut := known(desc)
	if !cut {
		msg, places = splitError(text)
		return msg, places, false
	}
	// Only the stack was cut when the last line is a frame or the start of one.
	i := strings.LastIndexByte(text, '\n')
	if last := strings.TrimLeft(text[i+1:], " "); i >= 0 && (strings.HasPrefix(last, "at ") || strings.HasPrefix("at ", last)) {
		if msg, places = splitError(text[:i]); msg != text[:i] {
			return msg, places, false
		}
	}
	return text, nil, true
}

// formatArgs writes the arguments of a console call as the browser's console shows them, except objects: only their type.
// message makes an error's message of its description.
func formatArgs(args []remoteObject, message func(string) string) string {
	var parts []string
	if len(args) > 1 && args[0].Type == "string" && strings.Contains(argText(args[0], message), "%") {
		format, rest := argText(args[0], message), args[1:]
		var b strings.Builder
		for i := 0; i < len(format); i++ {
			if format[i] == '%' && i+1 < len(format) {
				switch c := format[i+1]; {
				case c == '%':
					b.WriteByte('%')
					i++
					continue
				case strings.IndexByte("sdifoOc", c) >= 0 && len(rest) > 0:
					if c != 'c' { // %c takes a style and shows nothing
						b.WriteString(argText(rest[0], message))
					}
					rest = rest[1:]
					i++
					continue
				}
			}
			b.WriteByte(format[i])
		}
		parts, args = append(parts, b.String()), rest
	}
	for _, a := range args {
		parts = append(parts, argText(a, message))
	}
	return strings.Join(parts, " ")
}

var (
	typeNameRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]{0,60}$`)
	sizedRe    = regexp.MustCompile(`^[A-Za-z0-9_$]+(\(\d+\))$`)
)

// argText is a plain value as text, an error as its message, and anything else as its type only.
func argText(a remoteObject, message func(string) string) string {
	switch a.Type {
	case "string":
		var s string
		_ = json.Unmarshal(a.Value, &s) // no string: the empty text
		return s
	case "number", "boolean", "bigint":
		if a.UnserializableValue != "" {
			return a.UnserializableValue
		}
		return string(a.Value)
	case "undefined":
		return "undefined"
	case "symbol":
		return "Symbol"
	case "function":
		return "Function"
	}
	if a.Subtype == "null" {
		return "null"
	}
	if a.Subtype == "error" {
		return message(a.Description)
	}
	name := a.ClassName
	if !typeNameRe.MatchString(name) {
		name = "Object"
	}
	if m := sizedRe.FindStringSubmatch(a.Description); m != nil {
		name += m[1]
	}
	return name
}

var (
	frameRe = regexp.MustCompile(`^\s+at (?:(.*) \()?(.*?):(\d+):(\d+)\)?$`)
	// noPlaceRe is a frame without a place in a file.
	noPlaceRe = regexp.MustCompile(`^\s+at (?:.* \()?(?:<anonymous>|native|index \d+)\)?$`)
)

// splitError splits an error's description into its message and the first places of its stack. The stack begins at the
// first frame of the lines at the end that begin with "at": a line of the message can begin with "at" too.
func splitError(desc string) (msg string, places []Place) {
	lines := strings.Split(desc, "\n")
	end := len(lines)
	for end > 0 && strings.HasPrefix(strings.TrimLeft(lines[end-1], " "), "at ") {
		end--
	}
	for end < len(lines) && !frameRe.MatchString(lines[end]) && !noPlaceRe.MatchString(lines[end]) {
		end++
	}
	for _, l := range lines[end:] {
		m := frameRe.FindStringSubmatch(l)
		if m == nil || len(places) == maxPlaces {
			continue
		}
		line, _ := strconv.Atoi(m[3])
		col, _ := strconv.Atoi(m[4])
		places = append(places, Place{Func: m[1], URL: m[2], Line: line, Col: col})
	}
	return strings.Join(lines[:end], "\n"), places
}

// errLongMessage is readMessage's error for a message over the limit that it read past (wsConn.skipLong).
var errLongMessage = errcode.New(errcode.ResourceLimit, "WebSocket message too large")
