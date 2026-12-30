package distiller

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	defaultMaxFieldBytes = 1024
	defaultMaxNodes      = 50000
)

// Observation bounds checked before any per-node work. Exceeding either fails with errcode.ResourceLimit; the tree
// is never truncated.
const (
	// MaxDepth is the deepest raw node accepted, counting the root as depth 1 (hidden and offscreen subtrees included).
	MaxDepth = 256
	// MaxPathEntries bounds the sum of Identity.AncestorPath lengths over kept nodes.
	MaxPathEntries = 2_000_000
)

// Options controls distillation limits.
type Options struct {
	MaxFieldBytes int // default 1024 when 0: longest UTF-8 byte length of name/text in output
	MaxNodes      int // default 50000 when 0
	// SensitiveIDs is the redaction policy's configured sensitive ID list (redact.Policy.SensitiveIDs). A node whose
	// ResourceID, or its accessibility ID, is listed is always kept, so redaction sees it as an ancestor.
	SensitiveIDs []string
}

// Result is the output of Distill.
type Result struct {
	Elements []Element `json:"elements"`
	Warnings []string  `json:"warnings"` // never nil; stable codes, sorted: "hidden_pruned:<n>", "offscreen_pruned:<n>", "sparse_tree"
}

type annotatedNode struct {
	raw      *driver.RawNode
	role     Role
	kept     bool
	hidden   bool // web: kept only as the container of kept contents; the node itself does not show
	children []*annotatedNode
	rawIdx   int // index in the raw parent's Children
}

// Distill turns a driver.RawObservation into the ordered, pruned element list of SPEC §8.2.
func Distill(obs *driver.RawObservation, opts Options) (Result, error) {
	if obs == nil || obs.Root == nil {
		return Result{}, errcode.New(errcode.DriverError, "empty observation")
	}

	maxFieldBytes := opts.MaxFieldBytes
	if maxFieldBytes <= 0 {
		maxFieldBytes = defaultMaxFieldBytes
	}
	maxNodes := opts.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultMaxNodes
	}

	rawCount, err := countNodes(obs.Root, maxNodes)
	if err != nil {
		return Result{}, err
	}

	var sens map[string]struct{}
	if len(opts.SensitiveIDs) > 0 {
		sens = make(map[string]struct{}, len(opts.SensitiveIDs))
		for _, id := range opts.SensitiveIDs {
			if id != "" {
				sens[id] = struct{}{}
			}
		}
	}

	vp := driver.Bounds{0, 0, obs.Viewport.Width, obs.Viewport.Height}
	var hiddenPruned, offscreenPruned int

	root, _ := annotate(obs.Platform, obs.Root, "", vp, sens, &hiddenPruned, &offscreenPruned)
	if keptPathEntries(root, 0, 0) > MaxPathEntries {
		return Result{}, errcode.New(errcode.ResourceLimit,
			fmt.Sprintf("observation exceeds MaxPathEntries %d (ancestor path entries over kept nodes)", MaxPathEntries))
	}

	elements := []Element{}
	siblingCounts := map[int]int{}
	if root != nil {
		emit(root, -1, nil, maxFieldBytes, siblingCounts, &elements, []int{}, []int{})
	}

	if obs.Platform == driver.AndroidTV || webPlatform(obs.Platform) {
		resolveTVFocusPath(elements)
	}
	if webPlatform(obs.Platform) {
		for i := range elements {
			if elements[i].DirectionSource == "platform" {
				elements[i].DirectionSource = "dom"
			}
		}
	}

	warnings := []string{}
	if hiddenPruned > 0 {
		warnings = append(warnings, fmt.Sprintf("hidden_pruned:%d", hiddenPruned))
	}
	if offscreenPruned > 0 {
		warnings = append(warnings, fmt.Sprintf("offscreen_pruned:%d", offscreenPruned))
	}
	if rawCount > 20 && len(elements) < 3 {
		warnings = append(warnings, "sparse_tree")
	}
	slices.Sort(warnings)

	return Result{
		Elements: elements,
		Warnings: warnings,
	}, nil
}

// countNodes walks every raw node iteratively (hidden and offscreen subtrees included) and enforces the node limit
// and MaxDepth before any recursive or per-node work.
func countNodes(n *driver.RawNode, limit int) (int, error) {
	if n == nil {
		return 0, nil
	}
	type entry struct {
		node  *driver.RawNode
		depth int
	}
	count := 0
	stack := []entry{{n, 1}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count++
		if count > limit {
			return count, errcode.New(errcode.DriverError, "observation exceeds node limit")
		}
		if cur.depth > MaxDepth {
			return count, errcode.New(errcode.ResourceLimit, fmt.Sprintf("observation exceeds MaxDepth %d", MaxDepth))
		}
		for i := len(cur.node.Children) - 1; i >= 0; i-- {
			if cur.node.Children[i] != nil {
				stack = append(stack, entry{cur.node.Children[i], cur.depth + 1})
			}
		}
	}
	return count, nil
}

// keptPathEntries returns the sum of ancestor-path lengths over kept nodes below an (keptAnc kept ancestors above
// it), stopping early once MaxPathEntries is exceeded. Recursion depth is bounded by MaxDepth.
func keptPathEntries(an *annotatedNode, keptAnc, acc int) int {
	if an == nil || acc > MaxPathEntries {
		return acc
	}
	if an.kept {
		acc += keptAnc
		keptAnc++
	}
	for _, c := range an.children {
		acc = keptPathEntries(c, keptAnc, acc)
		if acc > MaxPathEntries {
			return acc
		}
	}
	return acc
}

func annotate(platform driver.Platform, n *driver.RawNode, parentRole Role, vp driver.Bounds, sens map[string]struct{}, hiddenPruned, offscreenPruned *int) (*annotatedNode, int) {
	if n == nil {
		return nil, 0
	}
	role := roleFor(platform, n, parentRole)
	if webPlatform(platform) {
		return annotateWeb(platform, n, role, vp, sens, hiddenPruned, offscreenPruned)
	}

	if n.Displayed != nil && !*n.Displayed {
		*hiddenPruned += countKeptCandidates(platform, n, parentRole, sens)
		return nil, 0
	}
	if n.Bounds.Area() == 0 || !n.Bounds.Intersects(vp) {
		*offscreenPruned += countKeptCandidates(platform, n, parentRole, sens)
		return nil, 0
	}

	children := make([]*annotatedNode, 0, len(n.Children))
	keptDesc := 0
	for ci, c := range n.Children {
		if c == nil {
			continue
		}
		ac, ck := annotate(platform, c, role, vp, sens, hiddenPruned, offscreenPruned)
		if ac != nil {
			ac.rawIdx = ci
			children = append(children, ac)
			keptDesc += ck
		}
	}

	// A node with a resource ID is kept as a container when it holds at least one kept element, so selectors can
	// name it (`resourceId`) and scope by it (`within`), e.g. appbar > toolbar > title (SPEC §8.2).
	kept := keepDirect(n, role, sens) || (n.ResourceID != "" && keptDesc >= 1)
	totalKept := keptDesc
	if kept {
		totalKept++
	}
	return &annotatedNode{
		raw:      n,
		role:     role,
		kept:     kept,
		children: children,
	}, totalKept
}

func webPlatform(p driver.Platform) bool { return p == driver.Tizen || p == driver.WebOS }

// annotateWeb is annotate for a DOM tree. In CSS a box that does not show (zero size, off screen, visibility: hidden)
// does not hide its contents, so every node is judged by itself; the observe script already marks what an ancestor
// clips away. A node that does not show but holds kept contents stays as a container without its text, so selectors
// can scope by it (`within`) and redaction still sees a sensitive ancestor.
func annotateWeb(platform driver.Platform, n *driver.RawNode, role Role, vp driver.Bounds, sens map[string]struct{}, hiddenPruned, offscreenPruned *int) (*annotatedNode, int) {
	pruned := offscreenPruned
	hidden := n.Bounds.Area() == 0 || !n.Bounds.Intersects(vp)
	if n.Displayed != nil && !*n.Displayed {
		pruned, hidden = hiddenPruned, true
	}
	prunedBefore := *hiddenPruned + *offscreenPruned
	children := make([]*annotatedNode, 0, len(n.Children))
	keptDesc := 0
	for ci, c := range n.Children {
		if c == nil {
			continue
		}
		ac, ck := annotate(platform, c, role, vp, sens, hiddenPruned, offscreenPruned)
		if ac != nil {
			ac.rawIdx = ci
			children = append(children, ac)
			keptDesc += ck
		}
	}
	direct := keepDirect(n, role, sens)
	if hidden {
		if keptDesc == 0 {
			if direct || (n.ResourceID != "" && *hiddenPruned+*offscreenPruned > prunedBefore) {
				*pruned++
			}
			return nil, 0
		}
		// Keep a hidden ancestor only when needed for scoping (`within`) or redaction (`SensitiveIDs`, `SensitiveLabels`, Password).
		if n.ResourceID != "" || n.AccessibilityLabel != "" || n.Password {
			return &annotatedNode{raw: n, role: RoleContainer, kept: true, hidden: true, children: children}, keptDesc + 1
		}
		if direct {
			*pruned++
		}
		return &annotatedNode{raw: n, role: RoleContainer, kept: false, hidden: true, children: children}, keptDesc
	}
	kept := direct || (n.ResourceID != "" && keptDesc >= 1)
	if kept {
		keptDesc++
	}
	return &annotatedNode{raw: n, role: role, kept: kept, hidden: false, children: children}, keptDesc
}

func countKeptCandidates(platform driver.Platform, n *driver.RawNode, parentRole Role, sens map[string]struct{}) int {
	if n == nil {
		return 0
	}
	role := roleFor(platform, n, parentRole)
	keptDesc := 0
	for _, c := range n.Children {
		if c != nil {
			keptDesc += countKeptCandidates(platform, c, role, sens)
		}
	}
	if keepDirect(n, role, sens) || (n.ResourceID != "" && keptDesc >= 1) {
		return keptDesc + 1
	}
	return keptDesc
}

// keepDirect reports whether n is kept for itself. Privacy-relevant nodes (secure metadata, configured sensitive
// IDs) are always kept so redaction can propagate their sensitivity to retained descendants.
func keepDirect(n *driver.RawNode, role Role, sens map[string]struct{}) bool {
	if n.Password {
		return true
	}
	if len(sens) > 0 && n.ResourceID != "" {
		if _, ok := sens[n.ResourceID]; ok {
			return true
		}
		if _, ok := sens[stripAndroidIDPrefix(n.ResourceID)]; ok {
			return true
		}
	}
	if n.Clickable || n.LongClickable || n.Editable || n.Checkable || n.Focusable || n.Scrollable || n.Heading {
		return true
	}
	if ptrTrue(n.Checked) || ptrTrue(n.Selected) || ptrTrue(n.Focused) {
		return true
	}
	if n.Text != "" || n.AccessibilityLabel != "" {
		return true
	}
	if role == RoleList || role == RoleScrollContainer {
		return true
	}
	return false
}

func emit(an *annotatedNode, parentIdx int, ancestorPath []string, maxFieldBytes int, siblingCounts map[int]int, out *[]Element, tree, draw []int) {
	if an == nil {
		return
	}
	nextParent := parentIdx
	nextPath := ancestorPath

	if an.kept {
		sibIdx := siblingCounts[parentIdx]
		siblingCounts[parentIdx] = sibIdx + 1

		raw := an.raw
		if an.hidden {
			c := *raw
			c.Text = "" // the text does not show
			f := false
			c.Focused = &f // a hidden container cannot hold focus
			c.Focusable = false
			c.Clickable = false
			c.LongClickable = false
			c.Scrollable = false
			raw = &c
		}
		elem := buildElement(raw, an.role, parentIdx, sibIdx, ancestorPath, maxFieldBytes)
		elem.Visible = !an.hidden
		elem.TreePath, elem.DrawingPath = tree, draw
		myIdx := len(*out)
		*out = append(*out, elem)

		nextParent = myIdx
		idPart := elem.AccessibilityID
		if idPart == "" {
			idPart = elem.ResourceID
		}
		seg := string(elem.Role) + "|" + idPart
		nextPath = make([]string, len(ancestorPath)+1)
		copy(nextPath, ancestorPath)
		nextPath[len(ancestorPath)] = seg
	}

	for _, c := range an.children {
		var ct, cd []int // nil (no evidence) once the raw tree is deeper than MaxPathDepth
		if tree != nil && len(tree) < MaxPathDepth {
			ct = append(tree[:len(tree):len(tree)], c.rawIdx)
			cd = append(draw[:len(draw):len(draw)], c.raw.DrawingOrder)
		}
		emit(c, nextParent, nextPath, maxFieldBytes, siblingCounts, out, ct, cd)
	}
}

func buildElement(n *driver.RawNode, role Role, parentIdx, siblingIdx int, ancestorPath []string, maxFieldBytes int) Element {
	accID := stripAndroidIDPrefix(n.ResourceID)

	fullName := n.AccessibilityLabel
	if fullName == "" && role == RoleInput {
		fullName = n.Hint
	}
	fullText := n.Text

	name, nameTrunc := truncateUTF8(fullName, maxFieldBytes)
	text, textTrunc := truncateUTF8(fullText, maxFieldBytes)
	truncated := nameTrunc || textTrunc

	focusable := n.Focusable
	var checked *bool
	if n.Checkable {
		checked = cloneBoolPtr(n.Checked)
	}

	var layoutDir, dirSource string
	if n.LayoutDirection == "ltr" || n.LayoutDirection == "rtl" {
		layoutDir = n.LayoutDirection
		dirSource = "platform"
	}

	sensitive := n.Password
	var hasBidi, mixedScript bool
	if !sensitive {
		combined := fullName + " " + fullText
		hasBidi = arabic.HasBidiControls(combined)
		mixedScript = arabic.MixedScript(combined)
	}

	actions := []string{}
	if n.Clickable {
		actions = append(actions, "tap")
	}
	if n.LongClickable {
		actions = append(actions, "long_press")
	}
	if role == RoleInput {
		actions = append(actions, "fill")
	}
	if n.Scrollable {
		actions = append(actions, "swipe", "navigate")
	}

	var pathCopy []string
	if len(ancestorPath) > 0 {
		pathCopy = make([]string, len(ancestorPath))
		copy(pathCopy, ancestorPath)
	}

	e := Element{
		Role:            role,
		Name:            name,
		Text:            text,
		ResourceID:      n.ResourceID,
		AccessibilityID: accID,
		Bounds:          n.Bounds,
		Enabled:         n.Enabled,
		Visible:         true,
		Focusable:       &focusable,
		Focused:         cloneBoolPtr(n.Focused),
		Checked:         checked,
		Selected:        cloneBoolPtr(n.Selected),
		LayoutDirection: layoutDir,
		DirectionSource: dirSource,
		Sensitive:       sensitive,
		HasBidiControls: hasBidi,
		MixedScript:     mixedScript,
		Truncated:       truncated,
		Actions:         actions,
		ParentIndex:     parentIdx,
		Handle:          n.Handle,
		Package:         n.Package,
		ScrollIndicator: n.ScrollIndicator,
		Identity: Identity{
			Class:           n.Class,
			ResourceID:      n.ResourceID,
			AccessibilityID: accID,
			Role:            role,
			AncestorPath:    pathCopy,
			SiblingIndex:    siblingIdx,
			Name:            fullName,
			Text:            fullText,
			Bounds:          n.Bounds,
		},
	}
	if truncated {
		e.FullName = fullName
		e.FullText = fullText
	}
	return e
}

// ElementID is the ResourceID an element gets for a node's resource id.
func ElementID(resourceID string) string { return stripAndroidIDPrefix(resourceID) }

func stripAndroidIDPrefix(resourceID string) string {
	if resourceID == "" {
		return ""
	}
	if before, after, ok := strings.Cut(resourceID, ":id/"); ok && before != "" {
		return after
	}
	return resourceID
}

func truncateUTF8(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	end := 0
	for end < len(s) {
		_, size := utf8.DecodeRuneInString(s[end:])
		if end+size > maxBytes {
			break
		}
		end += size
	}
	return s[:end], true
}

func ptrTrue(p *bool) bool {
	return p != nil && *p
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
