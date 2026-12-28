package runner

import (
	"context"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

var qaBase = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// qaRead reads log as one attempt that began at qaBase and failed 5 s later.
func qaRead(t *testing.T, mode string, log webtv.ConsoleLog, secrets []string, keys []EvidenceRow) *Evidence {
	t.Helper()
	d := &consoleDriver{fakeDriver: &fakeDriver{}, read: func(context.Context) (webtv.ConsoleLog, error) { return log, nil }}
	sess := session.New("direct", d, target.RedactPolicy(config.Privacy{}), 0)
	defer sess.Close(context.Background())
	failedAt := qaBase.Add(5 * time.Second)
	tl := &timeline{keys: "on", attemptStart: qaBase, actions: keys}
	e := &executor{r: &runCtx{o: Options{Config: config.Config{Privacy: config.Privacy{FailureConsole: mode}}}, secrets: secrets}, tl: tl}
	res := e.readConsole(t.Context(), &target.Opened{Session: sess, TargetMode: target.TizenModeDevTools}, failedAt)
	return tl.evidence("bad", failedAt, res)
}

// qaPair reads two lines, 1 s apart.
func qaPair(t *testing.T, secrets []string, a, b webtv.ConsoleEntry) *Evidence {
	t.Helper()
	a.At, b.At = qaBase.Add(time.Second), qaBase.Add(2*time.Second)
	return qaRead(t, "all", webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{a, b}}, secrets, nil)
}

func qaLine(text string) webtv.ConsoleEntry {
	return webtv.ConsoleEntry{Level: "error", Source: "console", Text: text}
}

func qaPlace(fn, url string, line, col int) webtv.ConsoleEntry {
	return webtv.ConsoleEntry{Level: "error", Source: "exception", Text: "Error: x", Places: []webtv.Place{{Func: fn, URL: url, Line: line, Col: col}}}
}

// qaReported are the console rows as the reports show them: the reporter replaces the run's secrets once more.
func qaReported(ev *Evidence, secrets []string) []string {
	p := redact.Policy{SecretValues: secrets}
	var out []string
	for _, r := range consoleRowsOf(ev) {
		s := fmt.Sprintf("%s|%s|%s|%v", r.Level, r.Source, redact.Text(r.Text, p), r.Shortened)
		for _, place := range r.Places {
			s += "|" + redact.Text(place, p)
		}
		out = append(out, s)
	}
	return out
}

func qaWantOneRow(t *testing.T, ev *Evidence, secrets []string) {
	t.Helper()
	checkConsoleSum(t, ev)
	if rows := consoleRowsOf(ev); len(rows) != 1 || rows[0].Count != 2 {
		t.Errorf("%d rows, want 1 with count 2; the report shows:\n%s", len(rows), strings.Join(qaReported(ev, secrets), "\n"))
	}
}

// Lines made of the same parts around two sets of secrets of other lengths: always one row, and the evidence is what two
// really equal lines give. AC 7, 8.
func TestQAJoinedNothingTellsThatLinesDiffered(t *testing.T) {
	one := []string{"alphaone", "red fox", "4711", "k7", "é/ü+x"}
	two := []string{"betatwo2longer", "blue big whale", "98234", "m9", "ö&ñ y zz"}
	parts := []string{"{0}", "{1}", "{2}", "{3}", "{4}", " ", " ", "x", "?a=", "&b=1", "https://h.test/", "token=", ":", `"`, "'", `\`,
		"%20", "%", "\u200b", "\n", "@", "data:text/plain,", "file:///home/", "5", "bob@", "(", `{"k":"`, "/", "\n    at f (https://h.test/a.js:1:2)"}
	secrets := append(append([]string{}, one...), two...)
	rng := rand.New(rand.NewSource(20261228))
	compared := 0
	for range 4000 {
		var b strings.Builder
		for n := 1 + rng.Intn(7); n > 0; n-- {
			b.WriteString(parts[rng.Intn(len(parts))])
		}
		kind := rng.Intn(4)
		entry := func(values []string) webtv.ConsoleEntry {
			s := b.String()
			for i, v := range values {
				s = strings.ReplaceAll(s, fmt.Sprintf("{%d}", i), v)
			}
			switch kind {
			case 1: // the browser's line of a failed request
				return webtv.ConsoleEntry{Level: "error", Source: "browser", Text: "Failed to load", URL: "https://h.test/" + s}
			case 2: // a place in the page's code
				return qaPlace(s, "https://h.test/"+s, 3, 4)
			case 3: // a line with an error, masked before it is parted
				e := qaLine(s)
				e.Render = func(known func(string) (string, bool)) (string, []webtv.Place, bool) {
					text, cut := known(s)
					text, _, _ = strings.Cut(text, "\n    at ")
					return text, nil, cut
				}
				return e
			}
			return qaLine(s)
		}
		x, y := entry(one), entry(two)
		if x.Text == y.Text && x.URL == y.URL && fmt.Sprint(x.Places) == fmt.Sprint(y.Places) && kind != 3 {
			continue
		}
		compared++
		differ, equal := resultJSON(t, qaPair(t, secrets, x, y)), resultJSON(t, qaPair(t, secrets, y, y))
		if differ != equal || !strings.Contains(equal, `"count":2`) {
			t.Fatalf("lines %q and %q\ngive  %s\nequal %s", x.Text+x.URL, y.Text+y.URL, differ, equal)
		}
	}
	if compared < 1000 {
		t.Fatalf("only %d pairs compared", compared)
	}
}

// What the runner leaves and the report then replaces: rows that look alike would tell that the hidden parts differed.
// AC 7, 8.
func TestQAJoinedRowsNeverLookAlikeInTheReport(t *testing.T) {
	for _, c := range []struct {
		name    string
		secrets []string
		a, b    webtv.ConsoleEntry
	}{
		{"numbers that are secrets, as columns of a place", []string{"4711", "4712"}, qaPlace("f", "https://h.test/a.js", 1, 4711), qaPlace("f", "https://h.test/a.js", 1, 4712)},
		{"a secret address, once with a user name in it", []string{"https://internal.test"}, qaLine("GET https://internal.test/x"), qaLine("GET https://bob@internal.test/x")},
		{"a secret that a removed query parted", []string{"red fox"}, qaLine("see red fox"), qaLine("see red?a=1 fox")},
		// The same at the limits of a text, an address and a function name: what the report cuts away cannot tell them apart.
		{"a user name in a secret address, at the cut of the text", []string{"https://internal.test"}, qaLine("GET https://internal.test/x " + strings.Repeat("q", 484)), qaLine("GET https://bob@internal.test/x " + strings.Repeat("q", 484))},
		{"a removed query, at the cut of the text", []string{"red fox"}, qaLine("see red fox " + strings.Repeat("q", 488)), qaLine("see red?a=1 fox " + strings.Repeat("q", 488))},
		{"a removed query in the cut itself", []string{"red fox"}, qaLine(strings.Repeat("q", 494) + " red fox"), qaLine(strings.Repeat("q", 494) + " red?a=1 fox")},
		{"secrets of 2 and 3 characters inside a word", []string{"ab", "xyz"}, qaLine("xab " + strings.Repeat("q", 496)), qaLine("xxyz " + strings.Repeat("q", 496))},
		{"a user name in the address of a place", []string{"https://internal.test"}, qaPlace("f", "https://internal.test/"+strings.Repeat("p", 180), 1, 2), qaPlace("f", "https://bob@internal.test/"+strings.Repeat("p", 180), 1, 2)},
		{"secrets of 2 and 3 characters in a function name", []string{"ab", "xyz"}, qaPlace("xab"+strings.Repeat("f", 95), "https://h.test/a.js", 1, 2), qaPlace("xxyz"+strings.Repeat("f", 95), "https://h.test/a.js", 1, 2)},
	} {
		t.Run(c.name, func(t *testing.T) { qaWantOneRow(t, qaPair(t, c.secrets, c.a, c.b), c.secrets) })
	}
}

// The run's secrets are out of the rows before any report is made of them, whichever line came last, and no part of one
// stands at the cut.
func TestQAJoinedRowsHoldNoSecret(t *testing.T) {
	const secret = "red fox"
	for _, texts := range [][2]string{
		{"see red fox", "see red?a=1 fox"},
		{"see red?a=1 fox", "see red fox"},
		{strings.Repeat("q", 494) + " red fox", strings.Repeat("q", 494) + " red?a=1 fox"},
		{strings.Repeat("q", 494) + " red?a=1 fox", strings.Repeat("q", 494) + " red fox"},
	} {
		ev := qaPair(t, []string{secret}, qaLine(texts[0]), qaLine(texts[1]))
		for _, row := range consoleRowsOf(ev) {
			if strings.Contains(row.Text, "red f") {
				t.Errorf("%q: the row holds a part of the secret: %q", texts, row.Text)
			}
		}
	}
	ev := qaPair(t, []string{"4711"}, qaPlace("f", "https://h.test/a.js", 1, 4711), qaPlace("f", "https://h.test/a.js", 1, 4711))
	for _, row := range consoleRowsOf(ev) {
		if strings.Contains(strings.Join(row.Places, " "), "4711") {
			t.Errorf("a place holds the secret: %q", row.Places)
		}
	}
}

// An error beside a plain line of the same text: one row only when both name the same places. AC 7.
func TestQAJoinedErrorBesidePlainLine(t *testing.T) {
	withError := func(places []webtv.Place) webtv.ConsoleEntry {
		e := qaLine("Error: x")
		e.Places = places
		e.Render = func(func(string) (string, bool)) (string, []webtv.Place, bool) { return "Error: x", places, false }
		return e
	}
	qaWantOneRow(t, qaPair(t, nil, withError(nil), qaLine("Error: x")), nil)
	ev := qaPair(t, nil, withError([]webtv.Place{{URL: "https://h.test/a.js", Line: 1, Col: 2}}), qaLine("Error: x"))
	if rows := consoleRowsOf(ev); len(rows) != 2 || rows[0].Count != 0 || rows[1].Count != 0 {
		t.Errorf("rows = %+v, want 2 of one line", rows)
	}
}

// Every line of the browser's list is in exactly one number, in both modes. AC 11.
func TestQAJoinedCountsAddUp(t *testing.T) {
	log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond, TooLong: 3, Full: true, PageStart: qaBase.Add(time.Second)}
	add := func(at time.Duration, level, text string) {
		log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(at), Level: level, Source: "console", Text: text})
	}
	for i := range 40 { // of an earlier test; the first texts come again in this one
		add(-time.Minute, []string{"error", "log"}[i%2], fmt.Sprintf("line %d", i%4))
	}
	add(5*time.Second+3*time.Millisecond, "error", "line 0") // after the failure and the clock error
	for i := range 900 {
		ms := time.Duration(i) * time.Millisecond
		add(ms, []string{"error", "log", "warning"}[i%3], fmt.Sprintf("line %d", i%7)) // 21 rows
		add(ms, []string{"error", "debug"}[i%2], fmt.Sprintf("once %d", i))
	}
	for _, c := range []struct {
		mode                string
		lines, errors, rows int
		cut                 int
	}{
		{"all", 1800, 750, 120, 1800 - 900 - 99},
		{"errors", 750, 750, 120, 750 - 300 - 113},
	} {
		t.Run(c.mode, func(t *testing.T) {
			ev := qaRead(t, c.mode, log, nil, nil)
			checkConsoleSum(t, ev)
			if ev.Counts.ConsoleLines != c.lines || ev.Counts.PageErrors != c.errors || len(consoleRowsOf(ev)) != c.rows {
				t.Errorf("counts %+v, %d rows, want %d lines, %d errors, %d rows", ev.Counts, len(consoleRowsOf(ev)), c.lines, c.errors, c.rows)
			}
			earlier := 40
			if c.mode == "errors" {
				earlier = 20
			}
			if want := (EvidenceCut{ConsoleLines: c.cut, EarlierLines: earlier, EarlierErrors: 20, TooLong: 3}); ev.Cut == nil || *ev.Cut != want {
				t.Errorf("cut = %+v, want %+v", ev.Cut, want)
			}
			if !ev.Console.BrowserFull || !ev.Console.Reloaded || ev.Console.Incomplete {
				t.Errorf("console = %+v", ev.Console)
			}
		})
	}
}

// qaTimeOverAfter gives every line a Render, and ends the time for masking while the n-th line is masked.
func qaTimeOverAfter(t *testing.T, log *webtv.ConsoleLog, n int) {
	t.Helper()
	old := consoleWorkWithin
	t.Cleanup(func() { consoleWorkWithin = old })
	consoleWorkWithin = time.Hour
	masked := 0
	for i := range log.Entries {
		text := log.Entries[i].Text
		log.Entries[i].Render = func(known func(string) (string, bool)) (string, []webtv.Place, bool) {
			if masked++; masked == n {
				consoleWorkWithin = 0
			}
			s, cut := known(text)
			return s, nil, cut
		}
	}
}

// The time ends in the middle of a repeated line: its row counts what was masked, the rest is counted as not shown. AC 13.
func TestQAJoinedTimeOverInTheMiddle(t *testing.T) {
	log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond}
	for i := range 40 {
		log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(time.Duration(i) * 100 * time.Millisecond), Level: "error", Source: "console", Text: fmt.Sprintf("line %d", i%2)})
	}
	qaTimeOverAfter(t, &log, 10)
	ev := qaRead(t, "all", log, nil, nil)
	checkConsoleSum(t, ev)
	rows := consoleRowsOf(ev)
	if !ev.Console.Incomplete || ev.Counts.ConsoleLines != 40 || ev.Counts.PageErrors != 40 || ev.Cut == nil || ev.Cut.ConsoleLines != 30 || len(rows) != 2 {
		t.Fatalf("console %+v, counts %+v, cut %+v, rows %+v", ev.Console, ev.Counts, ev.Cut, rows)
	}
	for i, r := range rows {
		first, last := qaBase.Add(time.Duration(30+i)*100*time.Millisecond), qaBase.Add(time.Duration(38+i)*100*time.Millisecond)
		if r.Count != 5 || !r.At.Equal(first) || r.LastAt == nil || !r.LastAt.Equal(last) {
			t.Errorf("row %d = %+v, want 5 lines from %s to %s", i, r, first, last)
		}
	}
}

// 0.1.22 masked only the lines it showed, 110 here. The old errors must not be what the time runs out for: with time for
// 150 lines they are still there. AC 11, 14.
func TestQAJoinedOldErrorsComeBeforeOtherOldLines(t *testing.T) {
	log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond}
	for i := range 1000 {
		level := "log"
		if i < 10 {
			level = "error"
		}
		log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(time.Duration(i) * time.Millisecond), Level: level, Source: "console", Text: fmt.Sprintf("line %d", i)})
	}
	qaTimeOverAfter(t, &log, 150)
	ev := qaRead(t, "all", log, nil, nil)
	checkConsoleSum(t, ev)
	errs := 0
	for _, r := range consoleRowsOf(ev) {
		if r.Level == "error" {
			errs++
		}
	}
	if errs != 10 {
		t.Errorf("%d of the 10 old errors are shown among %d rows", errs, len(consoleRowsOf(ev)))
	}
}

// The same when the newer lines are few rows that take the time: 990 lines of one text, or of three.
func TestQAJoinedOldErrorsComeBeforeRepeatedLines(t *testing.T) {
	for _, texts := range []int{1, 3} {
		log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond}
		for i := range 1000 {
			level, text := "log", fmt.Sprintf("again %d", i%texts)
			if i < 10 {
				level, text = "error", fmt.Sprintf("error %d", i)
			}
			log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(time.Duration(i) * time.Millisecond), Level: level, Source: "console", Text: text})
		}
		qaTimeOverAfter(t, &log, 150)
		ev := qaRead(t, "all", log, nil, nil)
		checkConsoleSum(t, ev)
		if rows := consoleRowsOf(ev); len(rows) != 10+texts || rows[0].Text != "error 0" || rows[9].Text != "error 9" || !ev.Console.Incomplete {
			t.Errorf("%d texts: %d rows, want the 10 old errors and %d more: %+v", texts, len(rows), texts, rows)
		}
	}
}

// Whatever order the lines are masked in, the rows are those of the rule, worked out here in the plain way: the 100 rows
// whose last line is the newest, and the 20 next rows of errors. AC 11.
func TestQAJoinedRowsAreThoseOfTheRule(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for round := range 300 {
		log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond}
		lines, texts, errorsIn := 1+r.Intn(700), 1+r.Intn(400), 1+r.Intn(12)
		type rule struct {
			text               string
			first, last, count int
		}
		byText := map[string]*rule{}
		for i := range lines {
			level := "log"
			if r.Intn(errorsIn) == 0 {
				level = "error"
			}
			text := fmt.Sprintf("%s %d", level, r.Intn(texts))
			log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(time.Duration(i) * time.Millisecond), Level: level, Source: "console", Text: text})
			if byText[text] == nil {
				byText[text] = &rule{text: text, first: i}
			}
			byText[text].last = i
			byText[text].count++
		}
		all := slices.SortedFunc(maps.Values(byText), func(a, b *rule) int { return b.last - a.last })
		var want []*rule
		old := 0
		for i, g := range all {
			if i < 100 {
				want = append(want, g)
			} else if strings.HasPrefix(g.text, "error") && old < 20 {
				want = append(want, g)
				old++
			}
		}
		slices.SortFunc(want, func(a, b *rule) int { return a.first - b.first })
		ev := qaRead(t, "all", log, nil, nil)
		checkConsoleSum(t, ev)
		rows := consoleRowsOf(ev)
		if len(rows) != len(want) {
			t.Fatalf("round %d: %d rows, want %d", round, len(rows), len(want))
		}
		for i, g := range want {
			at := func(n int) time.Time { return qaBase.Add(time.Duration(n) * time.Millisecond) }
			if row := rows[i]; row.Text != g.text || !row.At.Equal(at(g.first)) || max(row.Count, 1) != g.count || (g.count > 1) != (row.LastAt != nil) || row.LastAt != nil && !row.LastAt.Equal(at(g.last)) {
				t.Fatalf("round %d, row %d = %+v, want %+v", round, i, row, *g)
			}
		}
	}
}

// A joined row against one key, by its first and its last line; ClockError is 2 ms. AC 9, 10.
func TestQAJoinedOrderAgainstAKey(t *testing.T) {
	const us, ms = time.Microsecond, time.Millisecond
	key := 3 * time.Second
	for _, c := range []struct {
		name        string
		first, last time.Duration
		clockErr    time.Duration
		uncertain   bool
		lastBefore  int64
	}{
		{"first exactly at the clock error", key + 2*ms, key + time.Second, 2 * ms, false, 1000},
		{"first just inside", key + 2*ms - us, key + time.Second, 2 * ms, true, 1000},
		{"last exactly at the clock error", key - time.Second, key - 2*ms, 2 * ms, false, 2002},
		{"last just inside, after the key", key - time.Second, key + 2*ms - us, 2 * ms, true, 1998},
		{"around the key, both far", key - time.Second, key + time.Second, 2 * ms, false, 1000},
		{"first before the attempt, last after the failure", -2 * ms, 5*time.Second + 2*ms, 2 * ms, false, 0},
		{"a clock that is only approximate", key - time.Second, key + time.Second, 60 * ms, true, 1000},
		{"a clock that was not measured", key - time.Second, key + time.Second, 0, true, 1000},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := webtv.ConsoleLog{ClockError: c.clockErr}
			for _, at := range []time.Duration{c.last, c.first} { // the browser's lists are not in one order
				log.Entries = append(log.Entries, webtv.ConsoleEntry{At: qaBase.Add(at), Level: "log", Source: "console", Text: "same"})
			}
			yes := true
			ev := qaRead(t, "all", log, nil, []EvidenceRow{{Kind: "key", At: qaBase.Add(key), Key: "RIGHT", Confirmed: &yes}})
			rows := consoleRowsOf(ev)
			if len(rows) != 1 || rows[0].Count != 2 || rows[0].LastAt == nil || rows[0].LastBeforeMs == nil {
				t.Fatalf("rows = %+v", rows)
			}
			r := rows[0]
			if r.OrderUncertain != c.uncertain || *r.LastBeforeMs != c.lastBefore || r.BeforeMs != (5*time.Second-c.first).Milliseconds() {
				t.Errorf("orderUncertain %v, before %d, last before %d, want %v, %d, %d", r.OrderUncertain, r.BeforeMs, *r.LastBeforeMs,
					c.uncertain, (5*time.Second - c.first).Milliseconds(), c.lastBefore)
			}
			if !r.At.Equal(qaBase.Add(c.first).Truncate(ms)) || !r.LastAt.Equal(qaBase.Add(c.last).Truncate(ms)) {
				t.Errorf("at %s, lastAt %s", r.At, r.LastAt)
			}
			if (ev.Rows[0].Kind == "console") != (c.first < key) {
				t.Errorf("the joined row does not stand at its first time: %+v", ev.Rows)
			}
		})
	}
}

// qaNoRepeatsLog is a log in which no line comes twice, with everything that shapes a row.
func qaNoRepeatsLog() (webtv.ConsoleLog, []string, []EvidenceRow) {
	log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond, TooLong: 1, PageStart: qaBase.Add(-time.Second), PageLoaded: qaBase.Add(-400 * time.Millisecond)}
	add := func(ms int, e webtv.ConsoleEntry) {
		e.At = qaBase.Add(time.Duration(ms)*time.Millisecond + 345*time.Microsecond)
		log.Entries = append(log.Entries, e)
	}
	add(-500, qaLine("of an earlier test"))
	add(100, webtv.ConsoleEntry{Level: "log", Source: "console", Text: "an older line, cut"})
	add(200, qaLine("an older error, shown: token=abc someone@h.test"))
	add(1000, webtv.ConsoleEntry{Level: "error", Source: "browser", Text: "Failed to load", URL: "https://h.test/alphasecret/a.png?x=1"})
	add(1001, qaPlace("alphasecret", "https://h.test/a.js?v=2", 3, 4))
	add(1001, webtv.ConsoleEntry{Level: "error", Source: "rejection", Text: "Uncaught (in promise) k7 alphasecret"})
	add(1500, webtv.ConsoleEntry{Level: "warning", Source: "console", Text: strings.Repeat("long ", 120)})
	add(1600, webtv.ConsoleEntry{Level: "log", Source: "console", Text: ""})
	for i := range 95 {
		add(2000+i, webtv.ConsoleEntry{Level: "debug", Source: "console", Text: fmt.Sprint(i)})
	}
	add(5001, qaLine("at the failure"))
	add(5010, qaLine("after it"))
	yes := true
	return log, []string{"alphasecret", "k7"}, []EvidenceRow{{Kind: "key", At: qaBase.Add(1001 * time.Millisecond), Step: "s1", Key: "RIGHT", Confirmed: &yes}}
}

// The golden file was written by the code of 0.1.22 (d8540c18) from the same log. AC 14.
func TestQAJoinedNoRepeatsIsWhat0122Wrote(t *testing.T) {
	log, secrets, keys := qaNoRepeatsLog()
	got := strings.ReplaceAll(resultJSON(t, qaRead(t, "all", log, secrets, keys)), `{"kind"`, "\n"+`{"kind"`) // a row a line
	want, err := os.ReadFile(filepath.Join("testdata", "qa_console_0.1.22.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimSpace(strings.ReplaceAll(string(want), "\r\n", "\n")) {
		t.Errorf("the evidence is not what 0.1.22 wrote:\n%s", got)
	}
}

// The failed attempt of a flaky test, and an attempt that failed as expected, read by a whole run. AC 7, 11.
func TestQAJoinedInAFlakyTestAndAnExpectedFailure(t *testing.T) {
	check := func(t *testing.T, a Attempt) {
		t.Helper()
		if a.Evidence == nil {
			t.Fatal("no evidence")
		}
		checkConsoleSum(t, a.Evidence)
		rows := consoleRowsOf(a.Evidence)
		if len(rows) != 1 || rows[0].Count != 7 || a.Evidence.Counts.PageErrors != 7 || a.Evidence.Counts.ConsoleLines != 7 {
			t.Errorf("rows %+v, counts %+v, want 7 lines in one row", rows, a.Evidence.Counts)
		}
	}
	read := func(d *consoleDriver) {
		d.read = func(context.Context) (webtv.ConsoleLog, error) {
			log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond}
			for i := range 7 {
				log.Entries = append(log.Entries, webtv.ConsoleEntry{At: d.lastObserve().Add(time.Duration(i) * time.Microsecond), Level: "error", Source: "console", Text: "same"})
			}
			return log, nil
		}
	}
	t.Run("flaky", func(t *testing.T) {
		d, op := newConsole(nil)
		read(d)
		inner := d.read
		d.read = func(ctx context.Context) (webtv.ConsoleLog, error) {
			log, err := inner(ctx)
			d.fakeDriver.mu.Lock()
			d.fakeDriver.scene = staticScene(node{id: "title", text: "Nope", bounds: titleNode.bounds}, goNode) // the next attempt passes
			d.fakeDriver.mu.Unlock()
			return log, err
		}
		o := consoleOptions(op, "on", "errors")
		o.Retries = 1
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		if tr.Result != Flaky || len(tr.Attempts) != 2 || tr.Attempts[1].Evidence != nil {
			t.Fatalf("result=%s, %d attempts", tr.Result, len(tr.Attempts))
		}
		check(t, tr.Attempts[0])
	})
	t.Run("expected failure", func(t *testing.T) {
		d, op := newConsole(nil)
		read(d)
		tr := expectRun(t, consoleOptions(op, "on", "all"), "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", badTitle)
		if tr.Result != Passed {
			t.Fatalf("result=%s", tr.Result)
		}
		check(t, lastAttempt(tr))
	})
}
