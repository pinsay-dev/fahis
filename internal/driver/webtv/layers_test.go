package webtv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func shortLayerWaits(t *testing.T) {
	t.Helper()
	a, b, c, d := layerFirstWait, layerScreenshotWait, layerQuiet, layerMostWait
	layerFirstWait, layerScreenshotWait, layerQuiet, layerMostWait = 20*time.Millisecond, 200*time.Millisecond, 30*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { layerFirstWait, layerScreenshotWait, layerQuiet, layerMostWait = a, b, c, d })
}

type lyr struct {
	id      string
	w, h    float64
	draws   bool
	backend int
}

func layerEvent(ls ...lyr) string {
	var out []map[string]any
	for _, l := range ls {
		m := map[string]any{"layerId": l.id, "width": l.w, "height": l.h, "drawsContent": l.draws, "offsetX": 0, "offsetY": 0}
		if l.backend != 0 {
			m["backendNodeId"] = l.backend
		}
		out = append(out, m)
	}
	b, _ := json.Marshal(map[string]any{"method": "LayerTree.layerTreeDidChange", "params": map[string]any{"layers": out}})
	return string(b)
}

const emptyEvent = `{"method":"LayerTree.layerTreeDidChange","params":{}}`

// layersFake answers the layer methods. reasons and nodes are looked up by layer id and node id.
type layersFake struct {
	onEnable   []string // events sent with LayerTree.enable's reply
	onShot     []string // events sent with Page.captureScreenshot's reply
	late       string
	lateAfter  time.Duration
	reasons    map[string]any  // layerId -> result of LayerTree.compositingReasons
	reasonsErr map[string]int  // layerId -> protocol error code
	nodes      map[int]any     // backendNodeId -> result of DOM.describeNode
	nodesErr   map[int]int     // backendNodeId -> protocol error code
	missing    map[string]bool // methods answered with -32601
	rejected   map[string]bool // methods answered with another protocol error
}

func (l *layersFake) table(m string, p json.RawMessage) cdpReply {
	if l.missing[m] {
		return cdpReply{code: -32601, msg: "'" + m + "' wasn't found"}
	}
	if l.rejected[m] {
		return cdpReply{code: -32000, msg: "refused"}
	}
	switch m {
	case "LayerTree.enable":
		return cdpReply{result: map[string]any{}, events: l.onEnable, late: l.late, lateAfter: l.lateAfter}
	case "Page.captureScreenshot":
		return cdpReply{result: map[string]any{"data": "AAAA"}, events: l.onShot}
	case "LayerTree.compositingReasons":
		var in struct {
			LayerID string `json:"layerId"`
		}
		_ = json.Unmarshal(p, &in)
		if c := l.reasonsErr[in.LayerID]; c != 0 {
			return cdpReply{code: c, msg: "no such layer"}
		}
		if r, ok := l.reasons[in.LayerID]; ok {
			return cdpReply{result: r}
		}
		return cdpReply{result: map[string]any{}}
	case "DOM.describeNode":
		var in struct {
			BackendNodeID int `json:"backendNodeId"`
		}
		_ = json.Unmarshal(p, &in)
		if c := l.nodesErr[in.BackendNodeID]; c != 0 {
			return cdpReply{code: c, msg: "no node"}
		}
		if r, ok := l.nodes[in.BackendNodeID]; ok {
			return cdpReply{result: r}
		}
		return cdpReply{result: map[string]any{"node": map[string]any{"localName": ""}}}
	}
	return cdpReply{result: map[string]any{}}
}

func (l *layersFake) driver(t *testing.T) (*Driver, *fakeCDP) {
	t.Helper()
	shortLayerWaits(t)
	return slowDriver(t, l.table)
}

func countOf(f *fakeCDP, method string) int {
	n := 0
	for _, c := range f.methods() {
		if c.Method == method {
			n++
		}
	}
	return n
}

func node(tag string, attrs ...string) map[string]any {
	return map[string]any{"node": map[string]any{"nodeId": 0, "backendNodeId": 7, "nodeType": 1, "nodeName": strings.ToUpper(tag), "localName": tag, "attributes": attrs}}
}

func TestLayersListAtOnce(t *testing.T) {
	lf := &layersFake{
		onEnable: []string{layerEvent(
			lyr{"1", 1920, 1080, true, 11}, lyr{"2", 100, 100, false, 12}, lyr{"3", 640, 480, true, 0}, lyr{"4", 10, 10, true, 0})},
		reasons: map[string]any{"1": map[string]any{"compositingReasonIds": []string{"rootScroller"}, "compositingReasons": []string{"old"}}},
		nodes:   map[int]any{11: node("div", "id", "grid", "class", "row  big", "data-x", "y")},
	}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rep.All != 4 || rep.Drawing != 3 || rep.EstimatedBytes != int64(1920*1080*4+640*480*4+10*10*4) {
		t.Fatalf("%+v", rep)
	}
	if len(rep.Largest) != 3 || rep.Largest[0].Width != 1920 || rep.Largest[1].Width != 640 || rep.Largest[2].Width != 10 {
		t.Fatalf("largest %+v", rep.Largest)
	}
	g := rep.Largest[0]
	if g.EstimatedBytes != 1920*1080*4 || g.Tag != "div" || g.ID != "grid" || strings.Join(g.Classes, ",") != "row,big" ||
		strings.Join(g.Reasons, ",") != "rootScroller" {
		t.Fatalf("%+v", g)
	}
	if countOf(f, "Page.captureScreenshot") != 0 {
		t.Error("a screenshot was taken although the list came at once")
	}
	for _, m := range []string{"DOM.enable", "LayerTree.enable", "LayerTree.disable", "DOM.disable"} {
		if countOf(f, m) != 1 {
			t.Errorf("%s called %d times", m, countOf(f, m))
		}
	}
	if c := f.methods(); c[len(c)-1].Method != "DOM.disable" && c[len(c)-2].Method != "DOM.disable" {
		t.Errorf("the domains are not disabled last: %v", c[len(c)-2:])
	}
	for _, c := range f.methods() {
		if strings.HasPrefix(c.Method, "Input.") || strings.HasPrefix(c.Method, "Emulation.") {
			t.Errorf("called %s", c.Method)
		}
	}
	var gd struct{ Depth *int }
	for _, c := range f.methods() {
		if c.Method == "DOM.getDocument" {
			_ = json.Unmarshal(c.Params, &gd)
		}
	}
	if gd.Depth == nil || *gd.Depth != 0 {
		t.Errorf("DOM.getDocument depth %v", gd.Depth)
	}
}

func TestLayersListOnlyAfterScreenshot(t *testing.T) {
	lf := &layersFake{onShot: []string{layerEvent(lyr{"1", 100, 100, true, 0})}}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || rep.All != 1 || rep.Drawing != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if countOf(f, "Page.captureScreenshot") != 1 {
		t.Errorf("screenshots %d", countOf(f, "Page.captureScreenshot"))
	}
	for _, c := range f.methods() {
		if c.Method == "Page.captureScreenshot" && !strings.Contains(string(c.Params), `"png"`) {
			t.Errorf("format %s", c.Params)
		}
	}
}

func TestLayersNeverSent(t *testing.T) {
	lf := &layersFake{}
	d, f := lf.driver(t)
	_, err := d.MeasureLayers(t.Context())
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "this browser sent no layer list") {
		t.Fatalf("%v", err)
	}
	if countOf(f, "LayerTree.disable") != 1 || countOf(f, "DOM.disable") != 1 {
		t.Error("domains left enabled")
	}
}

func TestLayersEventWithoutLayersIsIgnored(t *testing.T) {
	// A later event without the member does not wipe the list.
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 0}), emptyEvent}}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || rep.All != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	// Only events without it: no list.
	lf = &layersFake{onEnable: []string{emptyEvent}, onShot: []string{emptyEvent}}
	d, _ = lf.driver(t)
	if _, err := d.MeasureLayers(t.Context()); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("%v", err)
	}
}

func TestLayersLastListInQuietWindowWins(t *testing.T) {
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 0})}, late: layerEvent(lyr{"1", 50, 50, true, 0}, lyr{"2", 60, 60, true, 0}), lateAfter: 5 * time.Millisecond}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || rep.All != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestLayersOldAndNewReasonFields(t *testing.T) {
	lf := &layersFake{
		onEnable: []string{layerEvent(lyr{"1", 300, 300, true, 0}, lyr{"2", 200, 200, true, 0}, lyr{"3", 100, 100, true, 0})},
		reasons: map[string]any{
			"1": map[string]any{"compositingReasonIds": []string{"transform3D", "willChange"}},
			"2": map[string]any{"compositingReasons": []string{"Has a 3D transform"}},
			"3": map[string]any{"compositingReasonIds": []string{"newOne"}, "compositingReasons": []string{"old text"}},
		},
	}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := []string{strings.Join(rep.Largest[0].Reasons, "+"), strings.Join(rep.Largest[1].Reasons, "+"), strings.Join(rep.Largest[2].Reasons, "+")}
	if got[0] != "transform3D+willChange" || got[1] != "Has a 3D transform" || got[2] != "newOne" {
		t.Fatalf("%v", got)
	}
}

func TestLayersWithoutOwner(t *testing.T) {
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 300, 300, true, 0})}}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || len(rep.Largest) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if l := rep.Largest[0]; l.Tag != "" || l.ID != "" || len(l.Classes) != 0 {
		t.Fatalf("%+v", l)
	}
	if countOf(f, "DOM.describeNode") != 0 {
		t.Error("a node was described for a layer without one")
	}
}

func TestLayersNeverReadTextOrOtherAttributes(t *testing.T) {
	n := node("button", "id", "ok", "aria-label", "SECRET-LABEL", "class", "a", "value", "SECRET-VALUE")
	n["node"].(map[string]any)["children"] = []any{map[string]any{"nodeType": 3, "nodeName": "#text", "nodeValue": "SECRET-TEXT"}}
	n["node"].(map[string]any)["nodeValue"] = "SECRET-TEXT"
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 300, 300, true, 5})}, nodes: map[int]any{5: n}}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rep)
	if strings.Contains(string(b), "SECRET") || rep.Largest[0].ID != "ok" {
		t.Fatalf("%s", b)
	}
	for _, c := range f.methods() {
		if c.Method == "DOM.getOuterHTML" || c.Method == "DOM.resolveNode" || strings.HasPrefix(c.Method, "Runtime.") {
			t.Errorf("called %s", c.Method)
		}
	}
}

func TestLayersTenLargestTiesInBrowserOrder(t *testing.T) {
	var ls []lyr
	for i := 0; i < 12; i++ {
		ls = append(ls, lyr{fmt.Sprint(i), 100, 100, true, 0})
	}
	ls = append(ls, lyr{"big", 200, 200, true, 0}, lyr{"hidden", 900, 900, false, 0})
	lf := &layersFake{onEnable: []string{layerEvent(ls...)}}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || rep.All != 14 || rep.Drawing != 13 || len(rep.Largest) != 10 {
		t.Fatalf("%+v %v", rep, err)
	}
	if rep.Largest[0].Width != 200 {
		t.Fatalf("%+v", rep.Largest[0])
	}
	var asked []string
	for _, c := range f.methods() {
		if c.Method == "LayerTree.compositingReasons" {
			var in struct {
				LayerID string `json:"layerId"`
			}
			_ = json.Unmarshal(c.Params, &in)
			asked = append(asked, in.LayerID)
		}
	}
	if strings.Join(asked, ",") != "big,0,1,2,3,4,5,6,7,8" {
		t.Fatalf("asked %v", asked)
	}
}

func TestLayersProtocolErrorForOneLayerLeavesItEmpty(t *testing.T) {
	lf := &layersFake{
		onEnable:   []string{layerEvent(lyr{"1", 300, 300, true, 5}, lyr{"2", 200, 200, true, 6})},
		reasonsErr: map[string]int{"1": -32000},
		nodesErr:   map[int]int{6: -32000},
		reasons:    map[string]any{"2": map[string]any{"compositingReasonIds": []string{"r2"}}},
		nodes:      map[int]any{5: node("p", "id", "five")},
	}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a, b := rep.Largest[0], rep.Largest[1]
	if len(a.Reasons) != 0 || a.ID != "five" || len(b.Reasons) != 1 || b.Tag != "" || b.ID != "" {
		t.Fatalf("%+v %+v", a, b)
	}
}

func TestLayersEmptyListIsNoList(t *testing.T) {
	const none = `{"method":"LayerTree.layerTreeDidChange","params":{"layers":[]}}`
	for name, lf := range map[string]*layersFake{
		"only empty lists":       {onEnable: []string{none}, onShot: []string{none}},
		"empty after a real one": {onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 0}), none}},
		"empty while it settles": {onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 0})}, late: none, lateAfter: 5 * time.Millisecond},
	} {
		d, _ := lf.driver(t)
		rep, err := d.MeasureLayers(t.Context())
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "sent no layer list") {
			t.Errorf("%s: %+v, %v", name, rep, err)
		}
	}
	lf := &layersFake{onEnable: []string{none}, onShot: []string{layerEvent(lyr{"1", 50, 50, true, 0})}}
	d, _ := lf.driver(t)
	if rep, err := d.MeasureLayers(t.Context()); err != nil || rep.Drawing != 1 {
		t.Errorf("a list after an empty one: %+v, %v", rep, err)
	}
}

// Both domains are turned off, each with its own time, and a failure to do so is not passed over.
func TestLayersCleanupFailureIsAnError(t *testing.T) {
	for _, m := range []string{"LayerTree.disable", "DOM.disable"} {
		lf := &layersFake{missing: map[string]bool{m: true}, onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 0})}}
		d, f := lf.driver(t)
		rep, err := d.MeasureLayers(t.Context())
		if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), m) || rep.All != 0 {
			t.Errorf("%s: %+v, %v", m, rep, err)
		}
		if countOf(f, "LayerTree.disable") != 1 || countOf(f, "DOM.disable") != 1 {
			t.Errorf("%s: the other domain was not turned off", m)
		}
	}
}

func TestLayersClassLimits(t *testing.T) {
	var cls []string
	for i := 0; i < 12; i++ {
		cls = append(cls, fmt.Sprintf("c%d", i))
	}
	cls[0] = strings.Repeat("é", 80) // 160 bytes
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 300, 300, true, 5})}, nodes: map[int]any{5: node("i", "class", strings.Join(cls, " "))}}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := rep.Largest[0].Classes
	if len(c) != 10 || c[0] != cls[0] || c[9] != "c9" { // whole: the runner cuts it, after it removed the secret values
		t.Fatalf("%d %q", len(c), c)
	}
}

func TestLayersMissingMethodNamesIt(t *testing.T) {
	for _, m := range []string{"LayerTree.enable", "DOM.enable", "DOM.getDocument", "LayerTree.compositingReasons", "DOM.describeNode"} {
		lf := &layersFake{missing: map[string]bool{m: true}, onEnable: []string{layerEvent(lyr{"1", 50, 50, true, 5})}}
		d, f := lf.driver(t)
		_, err := d.MeasureLayers(t.Context())
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), m) {
			t.Fatalf("%s: %v", m, err)
		}
		if countOf(f, "LayerTree.disable") != 1 {
			t.Errorf("%s: not disabled", m)
		}
	}
}

func TestLayersCancelledStillDisables(t *testing.T) {
	lf := &layersFake{}
	d, f := lf.driver(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := d.MeasureLayers(ctx); err == nil {
		t.Fatal("no error")
	}
	if countOf(f, "LayerTree.disable") != 1 || countOf(f, "DOM.disable") != 1 {
		t.Error("domains left enabled after cancel")
	}
}

func TestLayersEmptyLayerCountsButIsNotLargest(t *testing.T) {
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"z", 0, 0, true, 0}, lyr{"flat", 500, 0, true, 0}, lyr{"a", 20, 20, true, 0})}}
	d, f := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || rep.All != 3 || rep.Drawing != 3 || len(rep.Largest) != 1 || rep.Largest[0].Width != 20 {
		t.Fatalf("%+v %v", rep, err)
	}
	if countOf(f, "LayerTree.compositingReasons") != 1 {
		t.Errorf("reasons asked for %d layers", countOf(f, "LayerTree.compositingReasons"))
	}
}

func TestLayersClassesSplitOnAnyWhitespace(t *testing.T) {
	lf := &layersFake{onEnable: []string{layerEvent(lyr{"1", 300, 300, true, 5})}, nodes: map[int]any{5: node("i", "class", "card\n  on\tbig")}}
	d, _ := lf.driver(t)
	rep, err := d.MeasureLayers(t.Context())
	if err != nil || strings.Join(rep.Largest[0].Classes, ",") != "card,on,big" {
		t.Fatalf("%+v %v", rep, err)
	}
}

// The reading failed and the browser was left on as well: the error keeps its code and names both.
func TestLayersCleanupFailureIsNamedBesideTheFirstError(t *testing.T) {
	shortLayerWaits(t)
	lf := &layersFake{rejected: map[string]bool{"DOM.getDocument": true, "LayerTree.disable": true, "DOM.disable": true}}
	d, _ := lf.driver(t)
	_, err := d.MeasureLayers(t.Context())
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("%v", err)
	}
	for _, want := range []string{"DOM.getDocument", "LayerTree.disable failed", "DOM.disable failed"} {
		if strings.Count(err.Error(), want) != 1 {
			t.Errorf("%q does not name %s once", err, want)
		}
	}
}

func TestAlsoKeepsTheFirstError(t *testing.T) {
	first := errcode.New(errcode.UncertainOutcome, "key press outcome unknown")
	left := errcode.Wrap(errcode.DriverError, "the page script could not be stopped", errors.New("closed"))
	if err := also(nil, nil); err != nil {
		t.Errorf("%v", err)
	}
	if err := also(first, nil); err != error(first) {
		t.Errorf("%v", err)
	}
	if err := also(nil, left); err != error(left) {
		t.Errorf("%v", err)
	}
	e, _ := errcode.As(also(first, left))
	if e.Code != errcode.UncertainOutcome || e.Outcome != errcode.Unknown || e.Message != "key press outcome unknown; also: the page script could not be stopped: closed" {
		t.Errorf("%+v", e)
	}
	if first.Message != "key press outcome unknown" {
		t.Error("the first error was changed")
	}
	if err := also(context.Canceled, left); !errors.Is(err, context.Canceled) || err.Error() != "context canceled; also: the page script could not be stopped: closed" {
		t.Errorf("%v", err)
	}
	// Said once, and a browser without the command has nothing left on.
	if err := also(first, first); err != error(first) {
		t.Errorf("%v", err)
	}
	if err := also(first, errcode.Wrap(errcode.DriverError, "x", missingMethod("DOM.disable", &Error{Code: -32601}))); err != error(first) {
		t.Errorf("%v", err)
	}
}
