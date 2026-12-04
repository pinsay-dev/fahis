package redact

import "sort"

// acAutomaton is an Aho-Corasick automaton over a fixed set of byte-string patterns. It reports, for each scanned
// string, every pattern contained in it, in time linear in the string plus the patterns newly reported for the
// current receiver.
//
// Layout: nodes are numbered in creation order (root 0). Children of a node are contiguous in labels/targets,
// sorted by label, from childStart[u] to childStart[u+1]; the root also has a dense table.
type acAutomaton struct {
	rootNext   [256]int32 // root transitions; 0 = stay at root
	childStart []int32    // len nodes+1
	labels     []byte
	targets    []int32
	fail       []int32 // longest proper suffix that is a trie node
	pat        []int32 // pattern id ending at the node, -1 for none
	dict       []int32 // nearest node on the fail chain (excluding the node) with pat >= 0, -1 for none
}

// newACAutomaton builds the automaton over pats, which must be sorted, distinct and non-empty; pattern id k is
// pats[k].
func newACAutomaton(pats []string) *acAutomaton {
	// Trie from sorted patterns: the path of the previous pattern is on the stack, so each new node is appended as
	// the last (largest) child of its parent and every child list comes out sorted.
	first := []int32{-1}
	last := []int32{-1}
	next := []int32{-1}
	label := []byte{0}
	pat := []int32{-1}
	path := []int32{0}
	prev := ""
	for k, s := range pats {
		lcp := 0
		for lcp < len(s) && lcp < len(prev) && s[lcp] == prev[lcp] {
			lcp++
		}
		path = path[:lcp+1]
		for d := lcp; d < len(s); d++ {
			parent := path[d]
			v := int32(len(first))
			first, last, next = append(first, -1), append(last, -1), append(next, -1)
			label, pat = append(label, s[d]), append(pat, -1)
			if last[parent] < 0 {
				first[parent] = v
			} else {
				next[last[parent]] = v
			}
			last[parent] = v
			path = append(path, v)
		}
		pat[path[len(s)]] = int32(k)
		prev = s
	}

	n := len(first)
	a := &acAutomaton{
		childStart: make([]int32, n+1),
		labels:     make([]byte, 0, n-1),
		targets:    make([]int32, 0, n-1),
		fail:       make([]int32, n),
		pat:        pat,
		dict:       make([]int32, n),
	}
	for u := 0; u < n; u++ {
		a.childStart[u] = int32(len(a.labels))
		for v := first[u]; v >= 0; v = next[v] {
			a.labels = append(a.labels, label[v])
			a.targets = append(a.targets, v)
		}
	}
	a.childStart[n] = int32(len(a.labels))
	for k := a.childStart[0]; k < a.childStart[1]; k++ {
		a.rootNext[a.labels[k]] = a.targets[k]
	}

	// Fail and dictionary links in breadth-first order.
	a.dict[0] = -1
	queue := make([]int32, 0, n)
	for k := a.childStart[0]; k < a.childStart[1]; k++ {
		v := a.targets[k]
		a.fail[v] = 0
		a.dict[v] = -1
		queue = append(queue, v)
	}
	for h := 0; h < len(queue); h++ {
		u := queue[h]
		for k := a.childStart[u]; k < a.childStart[u+1]; k++ {
			v, c := a.targets[k], a.labels[k]
			a.fail[v] = a.step(a.fail[u], c)
			f := a.fail[v]
			if a.pat[f] >= 0 {
				a.dict[v] = f
			} else {
				a.dict[v] = a.dict[f]
			}
			queue = append(queue, v)
		}
	}
	return a
}

// child returns the child of u labeled c, or -1.
func (a *acAutomaton) child(u int32, c byte) int32 {
	if u == 0 {
		if v := a.rootNext[c]; v != 0 {
			return v
		}
		return -1
	}
	lo, hi := int(a.childStart[u]), int(a.childStart[u+1])
	k := lo + sort.Search(hi-lo, func(j int) bool { return a.labels[lo+j] >= c })
	if k < hi && a.labels[k] == c {
		return a.targets[k]
	}
	return -1
}

// step is the automaton transition from u on c.
func (a *acAutomaton) step(u int32, c byte) int32 {
	for {
		if v := a.child(u, c); v >= 0 {
			return v
		}
		if u == 0 {
			return 0
		}
		u = a.fail[u]
	}
}

// scan appends to out every pattern contained in s that is not yet stamped with r, and stamps it. Patterns
// already stamped with r end the walk along the dictionary chain: whenever a pattern is stamped, its whole chain is
// stamped in the same walk, so everything below it already is. Callers pass a distinct r > 0 per receiver and
// reuse stamp (len = number of patterns) across receivers.
func (a *acAutomaton) scan(s string, stamp []int, r int, out []int32) []int32 {
	u := int32(0)
	for i := 0; i < len(s); i++ {
		u = a.step(u, s[i])
		x := u
		if a.pat[x] < 0 {
			x = a.dict[x]
		}
		for x >= 0 {
			p := a.pat[x]
			if stamp[p] == r {
				break
			}
			stamp[p] = r
			out = append(out, p)
			x = a.dict[x]
		}
	}
	return out
}
