package snapshot

import "testing"

// SameContent (L4) tells an iOS tap that changed nothing from one that did. Two captures of one screen are the same
// whatever their refs and keys; a change the JSON leaves out (the untruncated text of a long element, the parent
// index) or a partial page is not.
func TestSameContent(t *testing.T) {
	s := NewStore("sess_01")
	a := mustCapture(t, s, obs("app", "w"), screen(loginScreen()))
	b := mustCapture(t, s, obs("app", "w"), screen(loginScreen()))
	if a.SnapshotID == b.SnapshotID || a.Elements[0].Ref == b.Elements[0].Ref {
		t.Fatal("the two captures share an id or refs; the test proves nothing")
	}
	if !SameContent(a, b) {
		t.Fatal("two captures of one screen differ")
	}
	edit := func(name string, f func(c *Snapshot)) {
		t.Helper()
		c := *b
		c.Elements = append(c.Elements[:0:0], b.Elements...)
		f(&c)
		if SameContent(a, &c) || SameContent(&c, a) {
			t.Fatalf("%s: reported the same", name)
		}
	}
	edit("full text of a truncated element", func(c *Snapshot) {
		a.Elements[1].Truncated, a.Elements[1].FullText = true, "long text, first version"
		c.Elements[1].Truncated, c.Elements[1].FullText = true, "long text, second version"
	})
	a.Elements[1].Truncated, a.Elements[1].FullText = false, ""
	edit("full name of a truncated element", func(c *Snapshot) { c.Elements[1].FullName = "another name" })
	edit("parent index", func(c *Snapshot) { c.Elements[2].ParentIndex++ })
	edit("a partial page", func(c *Snapshot) { c.Complete = false })
	edit("another app", func(c *Snapshot) { c.AppID = "other" })
	edit("one element less", func(c *Snapshot) { c.Elements = c.Elements[:len(c.Elements)-1] })
}
