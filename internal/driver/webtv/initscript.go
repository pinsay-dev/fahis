package webtv

import (
	"context"
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// initLoadTimeout bounds how long ReloadWithInitScript waits for the reloaded page.
const initLoadTimeout = 30 * time.Second

// The document being left is marked, so the first document without the mark is the reloaded one.
const (
	markDocument  = "function () { window.__fahisReloading = true; return ''; }"
	documentURL   = "function () { return document.URL; }"
	documentState = "function () { return window.__fahisReloading ? 'old' : document.URL.indexOf('chrome-error:') === 0 ? 'error' : document.readyState; }"
)

// ReloadWithInitScript makes the page run source before its own scripts, in every document it loads while c stays
// connected, then reloads it and waits until the new document has loaded. field names the setting in messages. A
// script this engine cannot parse is INVALID_INPUT, and the page is then left as it was. A reloaded document that
// page does not match (a redirect, another navigation) is PRECONDITION_FAILED: it never becomes the session's page.
// A leave-page prompt is accepted only until the old document is gone.
func ReloadWithInitScript(ctx context.Context, c *Client, field, source string, page PageMatcher) error {
	if err := checkScript(ctx, c, field, source); err != nil {
		return err
	}
	// Without Page.enable a current Chrome accepts the script and never runs it, and Chromium 63 refuses it.
	for _, call := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": source}},
	} {
		if err := c.Call(ctx, call.method, call.params, nil); err != nil {
			return wrapCall(err)
		}
	}
	if _, _, err := evalScript(ctx, c, markDocument, map[string]any{}, true); err != nil {
		return err
	}
	c.allowLeave(true)
	defer c.allowLeave(false)
	if err := c.Call(ctx, "Page.reload", nil, nil); err != nil {
		return wrapCall(err)
	}

	wait, cancel := context.WithTimeout(ctx, initLoadTimeout)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		state, _, err := evalScript(wait, c, documentState, map[string]any{}, true)
		if err == nil && state != "old" {
			c.allowLeave(false) // the reload has left the old document: its own prompt is past
		}
		switch {
		case err == nil && state == "complete":
			return checkDocument(wait, c, field, page)
		case err == nil && state == "error":
			return errcode.New(errcode.PrerequisiteMissing, field+": the page did not load again after its reload; is the app's server running?")
		case err != nil && wait.Err() == nil && c.broken():
			return err // between two documents a call may be refused; only a broken connection ends the wait early
		}
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errcode.New(errcode.ActionTimeout, fmt.Sprintf("%s: the page did not finish loading within %s after its reload", field, initLoadTimeout))
		case <-tick.C:
		}
	}
}

// checkDocument refuses a loaded document that page does not match.
func checkDocument(ctx context.Context, c *Client, field string, page PageMatcher) error {
	u, _, err := evalScript(ctx, c, documentURL, map[string]any{}, true)
	if err != nil {
		return err
	}
	if !page.Matches(u) {
		return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("%s: after its reload the page is not the target's document (%s): %s", field, page, redactedURL(u)))
	}
	return nil
}

// checkScript compiles source in the page's engine without running it.
func checkScript(ctx context.Context, c *Client, field, source string) error {
	if err := c.Call(ctx, "Runtime.enable", nil, nil); err != nil {
		return wrapCall(err)
	}
	var res struct {
		ExceptionDetails *struct {
			LineNumber int `json:"lineNumber"`
			Exception  *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := c.Call(ctx, "Runtime.compileScript", map[string]any{"expression": source, "sourceURL": "", "persistScript": false}, &res)
	if derr := c.Call(ctx, "Runtime.disable", nil, nil); err == nil {
		err = derr
	}
	if err != nil {
		return wrapCall(err)
	}
	if d := res.ExceptionDetails; d != nil {
		what := "syntax error"
		if d.Exception != nil && d.Exception.Description != "" {
			what = truncateBytes(d.Exception.Description, 200)
		}
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: this browser cannot parse the script (line %d): %s", field, d.LineNumber+1, what))
	}
	return nil
}
