package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/distiller"
)

// Keys track conservative identity within one snapshot lineage (SPEC §8.4). They are never locators.
//
// Every element gets four identity signatures, one per correspondence tier, in SPEC priority:
//
//  1. platform ID: role + resourceId;
//  2. accessibility ID: role + accessibilityId + ancestry (Identity.AncestorPath);
//  3. structure: the tree position. Each step from the root is the element's local identity (role, class,
//     IDs, text; an element with none of its own IDs or text also counts its subtree's identities and text)
//     and its occurrence among earlier siblings with the same local identity, so inserting or removing an
//     unrelated sibling does not shift it;
//  4. conservative: role + class + ancestry + text + bounds.
//
// Tiers 1 and 2 apply only when the ID is present and not redacted. "text" is the element's full name and
// text, or a fixed marker for a sensitive element: sensitive elements never contribute text to a key.
//
// Signatures and tree positions are fixed-size digests, each position built from its parent's, so building
// them is linear in the tree size.
//
// Lineage runs only from the previous capture of the same session, platform, app, context and window. Tier by
// tier, an unmatched new element takes an unmatched old element's key only when its signature occurs exactly
// once among all new elements and exactly once among all old elements, and neither is in a duplicate group:
// an element that shares its tree position without occurrences (same local identities all the way to the
// root; for an anonymous element, the same subtree too) with another element of its capture could be told from it only by its occurrence index or geometry,
// and duplicate occurrence is never identity evidence (T16 review fixes 2). Such an element is marked
// occurrenceOnly and gets a new key on every capture, even when its group is unchanged, so its old refs are
// stale. Everything else unmatched also gets a new key, minted deterministically from the session, the
// sequence and the element's tier-3/tier-4 signatures, distinct from every key in this capture and in every
// retained capture.

const tiers = 4

type sigs [tiers]string // "" when the tier does not apply

// enc joins fields with length prefixes so no two field lists encode alike.
func enc(fields ...string) string {
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(strconv.Itoa(len(f)))
		b.WriteByte(':')
		b.WriteString(f)
	}
	return b.String()
}

func boundsString(e *distiller.Element) string {
	b := e.Bounds
	return strconv.Itoa(b[0]) + "," + strconv.Itoa(b[1]) + "," + strconv.Itoa(b[2]) + "," + strconv.Itoa(b[3])
}

// fullName and fullText return the untruncated values from the identity evidence, falling back to the
// element fields.
func fullName(e *distiller.Element) string {
	return firstNonEmpty(e.Identity.Name, e.FullName, e.Name)
}

func fullText(e *distiller.Element) string {
	return firstNonEmpty(e.Identity.Text, e.FullText, e.Text)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// textEvidence is the element's text identity; a sensitive element contributes only a marker.
func textEvidence(e *distiller.Element) string {
	if e.Sensitive {
		return "sensitive"
	}
	return enc("text", fullName(e), fullText(e))
}

// digest hashes fields to a fixed-size string, so per-element signatures stay constant-size however deep or
// wide the tree is (review finding 3: copying whole structural paths per node was quadratic).
func digest(fields ...string) string {
	h := sha256.Sum256([]byte(enc(fields...)))
	return string(h[:])
}

// structure returns, per element, two digests of its tree position, each built from its parent's digest
// plus its own segment (linear in tree size):
//   - pos: every step is the local identity and its occurrence among earlier siblings with the same local
//     identity (the tier-3 signature);
//   - ident: the same without occurrences. Elements that share it cannot be told apart by anything but
//     their order and geometry: they are one duplicate group.
func structure(els []distiller.Element) (pos, ident []string) {
	type sibling struct {
		parent int
		local  string
	}
	locals := localIdentities(els)
	seen := make(map[sibling]int)
	pos = make([]string, len(els))
	ident = make([]string, len(els))
	for i := range els { // parents precede children (validated), so pos[p] and ident[p] are ready
		e := &els[i]
		local := locals[i]
		k := sibling{e.ParentIndex, local}
		occ := strconv.Itoa(seen[k])
		seen[k]++
		parentPos, parentIdent := "", ""
		if p := e.ParentIndex; p >= 0 {
			parentPos, parentIdent = pos[p], ident[p]
		}
		pos[i] = digest("pos", parentPos, local, occ)
		ident[i] = digest("ident", parentIdent, local)
	}
	return pos, ident
}

// signatures returns the tier signatures and the duplicate-group digest of every element.
func signatures(els []distiller.Element) ([]sigs, []string) {
	pos, ident := structure(els)
	out := make([]sigs, len(els))
	for i := range els {
		e := &els[i]
		role := string(e.Role)
		rid, aid := usableIDs(e)
		ancestry := digest(e.Identity.AncestorPath...)
		if rid != "" {
			out[i][0] = digest("1", role, rid)
		}
		if aid != "" {
			out[i][1] = digest("2", role, aid, ancestry)
		}
		out[i][2] = digest("3", pos[i])
		out[i][3] = digest("4", role, e.Identity.Class, ancestry, textEvidence(e), boundsString(e))
	}
	return out, ident
}

func countOf(v []string) map[string]int {
	n := make(map[string]int, len(v))
	for _, s := range v {
		n[s]++
	}
	return n
}

// usableIDs returns the element's IDs, or none when an ID was redacted.
func usableIDs(e *distiller.Element) (rid, aid string) {
	if e.IDRedacted {
		return "", ""
	}
	return e.ResourceID, e.AccessibilityID
}

// anonymous reports whether an element carries no identity of its own: no usable ID, no name or text, and not
// sensitive (a sensitive element's marker is identity enough and must not pull in its subtree).
func anonymous(e *distiller.Element) bool {
	rid, aid := usableIDs(e)
	return rid == "" && aid == "" && !e.Sensitive && fullName(e) == "" && fullText(e) == ""
}

// localIdentities returns each element's local identity: role, class, IDs and text. An anonymous element with
// children that shares its own identity with a sibling (list rows, cards labelled by a child) also takes its
// subtree's identities and text, so rows that differ only in their children are told apart; rows with identical
// subtrees still share it and stay one duplicate group. A unique anonymous wrapper keeps its own identity, so a
// change inside it does not move the keys below it. Built bottom-up (children follow their parents), so it is
// linear in the tree size.
func localIdentities(els []distiller.Element) []string {
	own := make([]string, len(els))
	children := make([][]int, len(els))
	for i := range els {
		e := &els[i]
		rid, aid := usableIDs(e)
		own[i] = digest(string(e.Role), e.Identity.Class, rid, aid, textEvidence(e))
		if p := e.ParentIndex; p >= 0 {
			children[p] = append(children[p], i)
		}
	}
	sub := make([]string, len(els))
	for i := len(els) - 1; i >= 0; i-- {
		fields := make([]string, 0, 2+len(children[i]))
		fields = append(fields, "sub", own[i])
		for _, c := range children[i] {
			fields = append(fields, sub[c])
		}
		sub[i] = digest(fields...)
	}
	type sib struct {
		parent int
		own    string
	}
	shared := make(map[sib]int, len(els))
	for i := range els {
		shared[sib{els[i].ParentIndex, own[i]}]++
	}
	local := make([]string, len(els))
	for i := range els {
		if anonymous(&els[i]) && len(children[i]) > 0 && shared[sib{els[i].ParentIndex, own[i]}] > 1 {
			local[i] = digest("anon", sub[i])
		} else {
			local[i] = own[i]
		}
	}
	return local
}

// assignKeys returns one key per element of cur, and whether each key is occurrenceOnly: the element is in
// a duplicate group, so only its occurrence among indistinguishable siblings could have identified it, and
// its key is always new. prev is the lineage base (nil for none). used holds every key that minted keys must
// avoid; it is extended.
func assignKeys(prev *Snapshot, cur []distiller.Element, used map[string]bool, sessionID string, seq int) (keys []string, occurrenceOnly []bool) {
	keys = make([]string, len(cur))
	newSigs, newGroup := signatures(cur)
	newGroupSize := countOf(newGroup)
	occurrenceOnly = make([]bool, len(cur))
	for i := range cur {
		occurrenceOnly[i] = newGroupSize[newGroup[i]] > 1
	}
	if prev != nil {
		oldSigs, oldGroup := signatures(prev.Elements)
		oldGroupSize := countOf(oldGroup)
		// distinguishable reports whether new element i may correspond to old element j at all: only when
		// neither is in a duplicate group. Equal group digests and sizes are no evidence (review fixes 2,
		// finding 1): a member may have been removed and an identical one inserted between captures.
		distinguishable := func(i, j int) bool {
			return newGroupSize[newGroup[i]] == 1 && oldGroupSize[oldGroup[j]] == 1
		}
		oldTaken := make([]bool, len(prev.Elements))
		for t := 0; t < tiers; t++ {
			newCount := make(map[string]int)
			for i := range newSigs {
				if s := newSigs[i][t]; s != "" {
					newCount[s]++
				}
			}
			oldAt := make(map[string]int) // index, or -1 when the signature repeats
			for j := range oldSigs {
				s := oldSigs[j][t]
				if s == "" {
					continue
				}
				if _, dup := oldAt[s]; dup {
					oldAt[s] = -1
				} else {
					oldAt[s] = j
				}
			}
			for i := range cur {
				s := newSigs[i][t]
				if keys[i] != "" || s == "" || newCount[s] != 1 {
					continue
				}
				if j, ok := oldAt[s]; ok && j >= 0 && !oldTaken[j] && distinguishable(i, j) {
					keys[i] = prev.Elements[j].Key
					oldTaken[j] = true
				}
			}
		}
	}
	for _, k := range keys {
		if k != "" {
			used[k] = true
		}
	}
	occurrence := make(map[string]int)
	for i := range cur {
		if keys[i] != "" {
			continue
		}
		basis := enc(newSigs[i][2], newSigs[i][3])
		occurrence[basis]++
		for n := 0; ; n++ {
			h := sha256.Sum256([]byte(enc("fahis-key", sessionID, strconv.Itoa(seq), basis,
				strconv.Itoa(occurrence[basis]), strconv.Itoa(n))))
			k := "k_" + hex.EncodeToString(h[:4])
			if !used[k] {
				used[k] = true
				keys[i] = k
				break
			}
		}
	}
	return keys, occurrenceOnly
}
