package android

func touchPointerActions(steps []map[string]any) []map[string]any {
	return []map[string]any{
		{
			"type": "pointer",
			"id":   "finger1",
			"parameters": map[string]any{
				"pointerType": "touch",
			},
			"actions": steps,
		},
	}
}

// TapAction builds a W3C touch pointer action sequence for a tap at (x, y).
func TapAction(x, y int) []map[string]any {
	return touchPointerActions([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": x, "y": y},
		{"type": "pointerDown", "button": 0},
		{"type": "pointerUp", "button": 0},
	})
}

// LongPressAction builds a W3C touch pointer action sequence for a long press at (x, y) held for ms milliseconds.
func LongPressAction(x, y, ms int) []map[string]any {
	return touchPointerActions([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": x, "y": y},
		{"type": "pointerDown", "button": 0},
		{"type": "pause", "duration": ms},
		{"type": "pointerUp", "button": 0},
	})
}

// SwipeAction builds a W3C touch pointer action sequence for a swipe from (x1, y1) to (x2, y2) over ms milliseconds.
func SwipeAction(x1, y1, x2, y2, ms int) []map[string]any {
	return touchPointerActions([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": x1, "y": y1},
		{"type": "pointerDown", "button": 0},
		{"type": "pointerMove", "duration": ms, "origin": "viewport", "x": x2, "y": y2},
		{"type": "pointerUp", "button": 0},
	})
}
