package webtv

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Waits of a layer reading. Package variables so that tests can shorten them.
var (
	layerFirstWait      = 400 * time.Millisecond // the list is expected this soon after LayerTree.enable
	layerScreenshotWait = 2 * time.Second        // and this long after the screenshot that asks for it
	layerQuiet          = 200 * time.Millisecond // the list is final after this long without a new one
	layerMostWait       = 2 * time.Second        // at most this long is spent waiting for it to settle
)

const (
	largestLayers = 10
	maxClasses    = 10
	maxLayerSide  = 1e7
)

// LayerReport is the browser's layer list: how many layers there are, how many draw, and the largest ones.
type LayerReport struct {
	All            int
	Drawing        int
	EstimatedBytes int64 // width x height x 4, summed over the drawing layers
	Largest        []Layer
}

// Layer is one drawing layer. Tag, ID and Classes are those of its element; they are empty without one.
type Layer struct {
	Width, Height  int
	EstimatedBytes int64
	Reasons        []string
	Tag, ID        string
	Classes        []string
}

type rawLayer struct {
	LayerID       string  `json:"layerId"`
	BackendNodeID int     `json:"backendNodeId"`
	Width         float64 `json:"width"`
	Height        float64 `json:"height"`
	DrawsContent  bool    `json:"drawsContent"`
}

// layerWatch keeps the last layer list the browser sent.
type layerWatch struct {
	mu     sync.Mutex
	list   []rawLayer
	has    bool
	at     time.Time
	notify chan struct{}
}

func (w *layerWatch) onChange(params json.RawMessage) {
	var ev struct {
		Layers *[]rawLayer `json:"layers"`
	}
	if strictjson.Decode(params, &ev, protocolJSON) != nil || ev.Layers == nil { // the member can be absent
		return
	}
	w.mu.Lock()
	w.list, w.has, w.at = *ev.Layers, len(*ev.Layers) > 0, time.Now() // a page on screen has a layer: an empty list is no list
	w.mu.Unlock()
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

func (w *layerWatch) state() (list []rawLayer, has bool, at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.list, w.has, w.at
}

// waitList waits up to d for a list; it reports whether one has come.
func (w *layerWatch) waitList(ctx context.Context, d time.Duration) (bool, error) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		if _, has, _ := w.state(); has {
			return true, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-t.C:
			_, has, _ := w.state()
			return has, nil
		case <-w.notify:
		}
	}
}

// settle waits until layerQuiet has passed without a new list, at most layerMostWait.
func (w *layerWatch) settle(ctx context.Context) error {
	end := time.Now().Add(layerMostWait)
	for {
		_, _, at := w.state()
		wait := min(time.Until(at.Add(layerQuiet)), time.Until(end))
		if wait <= 0 {
			return nil
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		case <-w.notify:
			t.Stop()
		}
	}
}

// MeasureLayers reads the browser's layer list. Reading is not an action: no key, no page change, no resize.
// It never reads text or any attribute but id and class.
func (d *Driver) MeasureLayers(ctx context.Context) (rep LayerReport, err error) {
	w := &layerWatch{notify: make(chan struct{}, 1)}
	stop := d.client.listen("LayerTree.layerTreeDidChange", w.onChange)
	defer stop()
	defer func() { // each with its own time; an error of the reading itself comes first
		for _, m := range [][2]string{{"LayerTree.disable", "its layers"}, {"DOM.disable", "changes of the page"}} {
			cctx, cancel := cleanupCtx(ctx)
			cerr := d.rcall(cctx, m[0], nil, nil)
			cancel()
			if cerr != nil && err == nil {
				rep, err = LayerReport{}, errcode.Wrap(errcode.DriverError, m[0]+" failed: the browser may still send "+m[1], cerr)
			}
		}
	}()

	if err := d.rcall(ctx, "DOM.enable", nil, nil); err != nil {
		return LayerReport{}, err
	}
	if err := d.rcall(ctx, "DOM.getDocument", map[string]any{"depth": 0}, nil); err != nil {
		return LayerReport{}, err
	}
	if err := d.rcall(ctx, "LayerTree.enable", nil, nil); err != nil {
		return LayerReport{}, err
	}

	has, err := w.waitList(ctx, layerFirstWait)
	if err != nil {
		return LayerReport{}, err
	}
	if !has {
		// A screenshot makes the browser send the list; the image is not wanted.
		if err := d.rcall(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, nil); err != nil {
			return LayerReport{}, err
		}
		if has, err = w.waitList(ctx, layerScreenshotWait); err != nil {
			return LayerReport{}, err
		}
		if !has {
			return LayerReport{}, errNoList()
		}
	}
	if err := w.settle(ctx); err != nil {
		return LayerReport{}, err
	}
	list, has, _ := w.state()
	if !has { // it became empty while it settled
		return LayerReport{}, errNoList()
	}
	return d.describeLayers(ctx, list)
}

func errNoList() error {
	return errcode.New(errcode.UnsupportedCapability, "this browser sent no layer list")
}

func side(v float64) int {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return int(math.Round(math.Min(v, maxLayerSide)))
}

func (d *Driver) describeLayers(ctx context.Context, list []rawLayer) (LayerReport, error) {
	rep := LayerReport{All: len(list)}
	var drawing []Layer
	var owners []int
	for _, l := range list {
		if !l.DrawsContent {
			continue
		}
		w, h := side(l.Width), side(l.Height)
		bytes := int64(w) * int64(h) * 4
		rep.Drawing++
		rep.EstimatedBytes += bytes
		drawing = append(drawing, Layer{Width: w, Height: h, EstimatedBytes: bytes})
		owners = append(owners, l.BackendNodeID)
	}
	var idx []int
	for i := range drawing { // a layer of no size counts as drawing but is never one of the largest
		if drawing[i].EstimatedBytes > 0 {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		switch {
		case drawing[a].EstimatedBytes > drawing[b].EstimatedBytes:
			return -1
		case drawing[a].EstimatedBytes < drawing[b].EstimatedBytes:
			return 1
		}
		return 0
	})
	if len(idx) > largestLayers {
		idx = idx[:largestLayers]
	}
	ids := drawingIDs(list)
	for _, i := range idx {
		l := drawing[i]
		var err error
		if l.Reasons, err = d.layerReasons(ctx, ids[i]); err != nil {
			return LayerReport{}, err
		}
		if owners[i] != 0 {
			if err = d.layerOwner(ctx, owners[i], &l); err != nil {
				return LayerReport{}, err
			}
		}
		rep.Largest = append(rep.Largest, l)
	}
	return rep, nil
}

func drawingIDs(list []rawLayer) []string {
	var ids []string
	for _, l := range list {
		if l.DrawsContent {
			ids = append(ids, l.LayerID)
		}
	}
	return ids
}

// protocolOnly returns nil for a protocol error reply (the layer or node is gone: that answer is empty) and err
// otherwise. A browser without the method is refused, not answered with an empty value.
func protocolOnly(method string, err error) error {
	if IsMethodNotFound(err) {
		return missingMethod(method, err)
	}
	var perr *Error
	if errors.As(err, &perr) {
		return nil
	}
	return err
}

// layerReasons asks why a layer is composited: the ids of a new browser, else the text list of an old one.
func (d *Driver) layerReasons(ctx context.Context, layerID string) ([]string, error) {
	var res struct {
		IDs   *[]string `json:"compositingReasonIds"`
		Texts []string  `json:"compositingReasons"`
	}
	if err := d.client.Call(ctx, "LayerTree.compositingReasons", map[string]any{"layerId": layerID}, &res); err != nil {
		return nil, protocolOnly("LayerTree.compositingReasons", err)
	}
	if res.IDs != nil {
		return slices.Clone(*res.IDs), nil
	}
	return slices.Clone(res.Texts), nil
}

// layerOwner fills the tag, id and classes of the element a layer belongs to. Nothing else of it is read. The names
// are whole: the caller cuts them, after it removed the secret values.
func (d *Driver) layerOwner(ctx context.Context, backendNodeID int, l *Layer) error {
	var res struct {
		Node struct {
			LocalName  string   `json:"localName"`
			Attributes []string `json:"attributes"`
		} `json:"node"`
	}
	if err := d.client.Call(ctx, "DOM.describeNode", map[string]any{"backendNodeId": backendNodeID}, &res); err != nil {
		return protocolOnly("DOM.describeNode", err)
	}
	l.Tag = res.Node.LocalName
	a := res.Node.Attributes
	for i := 0; i+1 < len(a); i += 2 {
		switch a[i] {
		case "id":
			l.ID = a[i+1]
		case "class":
			l.Classes = nil
			for _, c := range strings.Fields(a[i+1]) {
				if len(l.Classes) == maxClasses {
					break
				}
				l.Classes = append(l.Classes, c)
			}
		}
	}
	return nil
}
