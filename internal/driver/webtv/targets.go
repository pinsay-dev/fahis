package webtv

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// PageTargets returns every target of the loopback debug endpoint's /json/list, unfiltered.
func PageTargets(ctx context.Context, httpBase string) ([]Target, error) {
	u, err := url.Parse(httpBase)
	if err != nil || u.Host == "" || u.Scheme != "http" {
		return nil, errcode.New(errcode.InvalidInput, "invalid debug base URL")
	}
	if !loopbackHost(u.Hostname()) {
		return nil, errcode.New(errcode.PolicyDenied, "debug base host must be loopback")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(httpBase, "/")+"/json/list", nil)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "invalid debug base URL", err)
	}
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "debug target list failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errcode.New(errcode.DriverError, fmt.Sprintf("debug target list status %d", resp.StatusCode))
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "debug target list read failed", err)
	}
	if len(body) > limit {
		return nil, errcode.New(errcode.ResourceLimit, "debug target list exceeds 1 MiB")
	}
	var targets []Target
	if err := strictjson.Decode(body, &targets, protocolJSON); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "debug target list is invalid", err)
	}
	return targets, nil
}

// SelectAppPage returns the one page target whose URL path holds /<segment>/ as a whole path segment.
// None is ElementNotFound; more than one is AmbiguousSelector. The chosen target's WebSocket must be loopback.
func SelectAppPage(ts []Target, segment string) (Target, error) {
	if segment == "" || strings.Contains(segment, "/") {
		return Target{}, errcode.New(errcode.InvalidInput, "invalid app path segment")
	}
	var found []Target
	for _, t := range ts {
		if t.Type != "page" {
			continue
		}
		u, err := url.Parse(t.URL)
		if err != nil || !strings.Contains(u.Path, "/"+segment+"/") {
			continue
		}
		found = append(found, t)
	}
	switch len(found) {
	case 0:
		return Target{}, errcode.New(errcode.ElementNotFound, "app page not found")
	case 1:
	default:
		return Target{}, errcode.New(errcode.AmbiguousSelector, "more than one page matches the app")
	}
	wu, err := url.Parse(found[0].WebSocketDebuggerURL)
	if err != nil || wu.Scheme != "ws" || !loopbackHost(wu.Hostname()) {
		return Target{}, errcode.New(errcode.PolicyDenied, "debug target WebSocket must be a loopback ws URL")
	}
	return found[0], nil
}
