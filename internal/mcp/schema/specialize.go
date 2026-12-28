package schema

import "fmt"

// obj builds a closed object branch (SPEC §10.1 generator step 3).
func obj(required []string, props map[string]any) map[string]any {
	req := make([]any, len(required))
	for i, r := range required {
		req[i] = r
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             req,
		"properties":           props,
	}
}

func constOf(v string) map[string]any { return map[string]any{"const": v} }

func enumOf(vs ...string) map[string]any {
	a := make([]any, len(vs))
	for i, v := range vs {
		a[i] = v
	}
	return map[string]any{"enum": a}
}

// pick returns the named property schemas copied from the §10.1 definition so bounds stay identical.
func pick(src map[string]any, names ...string) map[string]any {
	out := make(map[string]any, len(names))
	for _, n := range names {
		v, ok := src[n]
		if !ok {
			panic(fmt.Sprintf("schema: §10.1 definition has no property %q", n))
		}
		out[n] = v
	}
	return out
}

func merge(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

func propsOf(def any) (map[string]any, error) {
	m, ok := def.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema: definition is not an object")
	}
	p, ok := m["properties"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("schema: definition has no properties")
	}
	return p, nil
}

// specialize replaces Action and Predicate in defs with closed oneOf branches per op / kind (SPEC §9.2, §9.3).
func specialize(defs map[string]any) error {
	ap, err := propsOf(defs["Action"])
	if err != nil {
		return err
	}
	pp, err := propsOf(defs["Predicate"])
	if err != nil {
		return err
	}
	defs["Action"] = map[string]any{"oneOf": actionBranches(ap)}
	defs["Predicate"] = map[string]any{"oneOf": predicateBranches(pp)}
	return nil
}

func actionBranches(p map[string]any) []any {
	op := func(name string, required []string, props map[string]any) map[string]any {
		props["op"] = constOf(name)
		return obj(append([]string{"op"}, required...), props)
	}
	longPressDuration := map[string]any{"type": "integer", "minimum": 100, "maximum": 5000}

	fill := op("fill", []string{"target"}, pick(p, "target", "text", "secretEnv", "replace", "inputMode"))
	fill["oneOf"] = []any{
		map[string]any{"required": []any{"text"}},
		map[string]any{"required": []any{"secretEnv"}},
	}
	swipeProps := pick(p, "target", "distance", "durationMs")
	swipeProps["direction"] = enumOf("left", "right", "up", "down")
	navProps := pick(p, "target", "forwardSwipe")
	navProps["direction"] = enumOf("next", "back")

	dpadProps := pick(p, "key", "repeat")
	dpadProps["key"] = enumOf("UP", "DOWN", "LEFT", "RIGHT", "SELECT", "BACK", "HOME", "RED", "GREEN", "YELLOW", "BLUE", "MEDIA_PLAY", "MEDIA_PAUSE", "MEDIA_PLAY_PAUSE", "MEDIA_STOP", "MEDIA_FAST_FORWARD", "MEDIA_REWIND", "MEDIA_NEXT", "MEDIA_PREVIOUS", "IME_DONE", "IME_CANCEL")
	pressKeyProps := pick(p, "key", "repeat")
	pressKeyProps["key"] = enumOf("enter", "back", "home", "backspace", "tab", "search")

	return []any{
		op("tap", []string{"target"}, pick(p, "target")),
		op("long_press", []string{"target"}, merge(pick(p, "target"), map[string]any{"durationMs": longPressDuration})),
		fill,
		op("swipe", []string{"direction"}, swipeProps),
		op("navigate", []string{"direction", "target"}, navProps),
		op("press_dpad", []string{"key"}, dpadProps),
		op("launch", []string{"appId"}, pick(p, "appId", "clearState", "permissions", "arguments")),
		op("terminate", []string{"appId"}, pick(p, "appId")),
		op("wait", []string{"predicate"}, pick(p, "predicate", "timeoutMs", "pollMs", "stableForMs")),
		op("assert", []string{"predicate"}, pick(p, "predicate")),
		op("open_link", []string{"url", "appId"}, pick(p, "url", "appId")),
		op("press_key", []string{"key"}, pressKeyProps),
		op("hide_keyboard", nil, map[string]any{}),
		op("erase_text", []string{"target"}, pick(p, "target", "chars")),
		op("clear_state", []string{"appId"}, pick(p, "appId")),
		op("add_media", []string{"files"}, pick(p, "files")),
	}
}

func predicateBranches(p map[string]any) []any {
	kind := func(name string, required []string, props map[string]any) map[string]any {
		props["kind"] = constOf(name)
		props["selector"] = p["selector"]
		return obj(append([]string{"kind", "selector"}, required...), props)
	}
	var out []any
	for _, k := range []string{"exists", "absent", "visible", "enabled", "focused", "no_bidi_controls"} {
		out = append(out, kind(k, nil, map[string]any{}))
	}
	out = append(out,
		kind("count", []string{"expected"}, map[string]any{"expected": map[string]any{"type": "integer", "minimum": 0}}),
		kind("text", []string{"expected"}, merge(pick(p, "match", "negate"), map[string]any{"expected": map[string]any{"type": "string"}})),
		kind("text", []string{"contains"}, pick(p, "contains", "match", "negate")),
		kind("text", []string{"regex"}, pick(p, "regex", "match", "negate")),
		kind("layout_direction", []string{"expected"}, map[string]any{"expected": enumOf("ltr", "rtl")}),
		kind("within_bounds", []string{"other"}, pick(p, "other", "tolerancePx")),
	)
	rel := pick(p, "other", "tolerancePx")
	rel["relation"] = enumOf("left_of", "right_of", "above", "below")
	out = append(out, kind("relation", []string{"other", "relation"}, rel))
	aligned := pick(p, "other", "tolerancePx", "direction")
	aligned["relation"] = constOf("aligned_start")
	out = append(out,
		kind("relation", []string{"other", "relation", "direction"}, aligned),
		kind("no_overflow", nil, pick(p, "tolerancePx")),
		kind("visual_match", []string{"baseline"}, pick(p, "baseline", "maxDiffRatio")),
	)
	// digits takes an optional selector (the whole screen when omitted).
	out = append(out, obj([]string{"kind", "expected"}, map[string]any{
		"kind":     constOf("digits"),
		"selector": p["selector"],
		"expected": enumOf("arabic_indic", "latin"),
		"except":   p["except"],
	}))
	return out
}
