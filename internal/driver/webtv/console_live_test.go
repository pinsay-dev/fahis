//go:build !windows

package webtv

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestLiveReadConsole(t *testing.T) {
	e := startLive(t, "lang=en")
	run := func(js string) (before, after time.Time) {
		t.Helper()
		before = time.Now()
		if err := e.d.client.Call(e.ctx, "Runtime.evaluate", map[string]any{"expression": js}, nil); err != nil {
			t.Fatal(err)
		}
		return before, time.Now()
	}
	read := func() (ConsoleLog, time.Duration, error) {
		ctx, cancel := context.WithTimeout(e.ctx, 1200*time.Millisecond)
		defer cancel()
		s := time.Now()
		l, err := e.d.ReadConsole(ctx)
		return l, time.Since(s), err
	}
	run("Date=function(){return 5};Date.now=function(){return 5}")
	sent, replied := run("console.error('one');setTimeout(function(){throw new Error('two')},0);Promise.reject(new Error('three'));new Image().src='missing.png?token=x'")
	time.Sleep(300 * time.Millisecond)
	l, took, err := read()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, en := range l.Entries {
		seen[en.Source] = true
		if en.Text == "one" && (en.At.Before(sent.Add(-l.ClockError)) || en.At.After(replied.Add(l.ClockError))) {
			t.Errorf("one at %v, outside %v to %v ± %v", en.At, sent, replied, l.ClockError)
		}
	}
	t.Logf("%d entries in %v, clock ±%v, page loaded in %v", len(l.Entries), took, l.ClockError, l.PageLoaded.Sub(l.PageStart))
	if !seen["console"] || !seen["exception"] || !seen["rejection"] || !seen["browser"] || l.Full || l.PageLoaded.IsZero() {
		t.Errorf("seen %v, %+v", seen, l)
	}
	run("console.error('lost');for(var i=0;i<5000;i++)console.debug('noise '+i)")
	l, took, err = read()
	if err != nil || !l.Full || strings.Contains(l.Entries[0].Text, "lost") {
		t.Fatalf("flood: %v full %v", err, l.Full)
	}
	t.Logf("flood: %d entries in %v", len(l.Entries), took)
	run("console.log('y'.repeat(30*1048576))")
	l, took, err = read()
	if err != nil || l.TooLong != 1 {
		t.Fatalf("long line: %v, %d too long", err, l.TooLong)
	}
	t.Logf("30 MB line: %d entries in %v", len(l.Entries), took)
	run("setTimeout(function(){var t=performance.now();while(performance.now()-t<4000);},0)")
	time.Sleep(50 * time.Millisecond)
	_, took, err = read()
	if err == nil || err.Error() != (&ConsoleError{ConsoleNoAnswer}).Error() || took > 1500*time.Millisecond {
		t.Errorf("hung page: %v after %v", err, took)
	}
	time.Sleep(4 * time.Second)
	run("1+1")
}
