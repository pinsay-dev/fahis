package testingbot

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Selection is the catalog device a target resolved to (the first match) and how many devices matched.
type Selection struct {
	Device  Device // first match, preferring Available ones
	Matches int
	AllBusy bool // every match has Available false
}

// Resolve matches the target's selector against GET /v1/devices for platform ("android").
func Resolve(ctx context.Context, api *API, platform string, tb config.TestingBot) (Selection, error) {
	if tb.DeviceID > 0 {
		d, err := api.Device(ctx, tb.DeviceID)
		if err != nil {
			if e, ok := errcode.As(err); ok && e.Code == errcode.InvalidInput && strings.Contains(e.Message, "(HTTP 404)") {
				return Selection{}, errcode.New(errcode.InvalidInput,
					fmt.Sprintf("no TestingBot device has id %d (fahis devices --testingbot lists them)", tb.DeviceID))
			}
			return Selection{}, err
		}
		if !strings.EqualFold(d.PlatformName, platform) {
			return Selection{}, errcode.New(errcode.InvalidInput,
				fmt.Sprintf("TestingBot device %d is %s, not %s", tb.DeviceID, d.PlatformName, platform))
		}
		return Selection{Device: d, Matches: 1, AllBusy: !d.Available}, nil
	}
	all, err := api.Devices(ctx, platform, false)
	if err != nil {
		return Selection{}, err
	}
	var matched []Device
	for _, d := range all {
		if !globMatch(tb.Device, d.Name) {
			continue
		}
		if tb.Version != "" && !globMatch(tb.Version, d.Version) && !globMatch(tb.Version+".0", d.Version) {
			continue
		}
		matched = append(matched, d)
	}
	if len(matched) == 0 {
		return Selection{}, errcode.New(errcode.InvalidInput,
			fmt.Sprintf("no TestingBot %s device matches device=%s version=%s; available names: %s",
				platform, tb.Device, tb.Version, availableNames(all)))
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].Available != matched[j].Available {
			return matched[i].Available
		}
		return matched[i].ID < matched[j].ID
	})
	return Selection{Device: matched[0], Matches: len(matched), AllBusy: !matched[0].Available}, nil
}

// availableNames lists up to 10 distinct device names, sorted.
func availableNames(devs []Device) string {
	seen := map[string]bool{}
	var names []string
	for _, d := range devs {
		if !seen[d.Name] {
			seen[d.Name] = true
			names = append(names, d.Name)
		}
	}
	sort.Strings(names)
	if len(names) > 10 {
		names = names[:10]
	}
	return strings.Join(names, ", ")
}

// globMatch reports whether s matches pattern, case-insensitively. '*' matches any run of characters;
// every other character is literal.
func globMatch(pattern, s string) bool {
	p := []rune(strings.ToLower(pattern))
	t := []rune(strings.ToLower(s))
	pi, ti := 0, 0
	star, mark := -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case pi < len(p) && p[pi] == t[ti]:
			pi++
			ti++
		case star >= 0:
			mark++
			ti = mark
			pi = star + 1
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
