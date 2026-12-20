package screen

import (
	"sort"
	"strconv"
	"strings"
)

// ── IS THE ELEMENT AN ID NAMED STILL THERE? ──────────────────────────────────────────────────────────────────────────
//
// An AI tool thinks for seconds between reading a screen and acting on it, and the screen may move on meanwhile. So an id is
// never turned into a place from memory: the screen is read again, and the element is looked for on it. It is used only when
//   - the same app is in front, and at least half of what was listed is still on the screen: it is still that screen;
//   - exactly one element has the same class, id, description and text (for a field, all but what was typed into it), and,
//     where several did on the list or do now, the same words around it.
// It is then touched where it stands NOW: a keyboard that opened may have moved it. Anything else is refused as an old id.
// Nothing is ever touched because it stands where the element used to.

// identity is what makes an element itself, wherever it stands.
func (n *Node) identity() string {
	text := n.Text
	if n.Editable() || n.Slider() {
		text = ""
	}
	return strings.Join([]string{n.Class, n.ResourceID, n.Desc, text}, "\x00")
}

// around is the words of the nearest element around n that holds words other than n's own: the row a button stands in.
func (n *Node) around() string {
	own := map[*Node]bool{}
	var mark func(of *Node)
	mark = func(of *Node) {
		own[of] = true
		for _, in := range of.Children {
			mark(in)
		}
	}
	mark(n)
	for p := n.Parent; p != nil; p = p.Parent {
		var words []string
		var walk func(of *Node)
		walk = func(of *Node) {
			if own[of] {
				return
			}
			if name := of.OwnName(); name != "" {
				words = append(words, name)
			}
			for _, in := range of.Children {
				walk(in)
			}
		}
		walk(p)
		if len(words) > 0 {
			return strings.Join(words, "\x00")
		}
	}
	return ""
}

// inside is the words n holds: a row with no name of its own is known by them.
func (n *Node) inside() string {
	var words []string
	var walk func(of *Node)
	walk = func(of *Node) {
		for _, in := range of.Children {
			if name := in.OwnName(); name != "" {
				words = append(words, name)
			}
			walk(in)
		}
	}
	walk(n)
	return strings.Join(words, "\x00")
}

// Still is the element n of the list, on the screen as it is now; nil when it cannot be told to be the same one.
func (l *List) Still(n *Node, now *Tree) *Node {
	if l.Tree.Package() != now.Package() || !l.sameScreen(now) {
		return nil
	}
	who, holds := n.identity(), n.inside()
	var found []*Node
	for _, o := range now.Nodes {
		if !o.Box.Empty() && o.identity() == who && o.inside() == holds {
			found = append(found, o)
		}
	}
	before := 0
	for _, o := range l.Tree.Nodes {
		if !o.Box.Empty() && o.identity() == who && o.inside() == holds {
			before++
		}
	}
	if len(found) == 1 && before == 1 {
		return found[0]
	}
	// Several are alike: the one that stands among the same words, and only when that is one of them both times.
	row := n.around()
	alike := func(all []*Node) (one *Node, many int) {
		for _, o := range all {
			if !o.Box.Empty() && o.identity() == who && o.inside() == holds && o.around() == row {
				one = o
				many++
			}
		}
		return one, many
	}
	_, then := alike(l.Tree.Nodes)
	one, many := alike(now.Nodes)
	if then == 1 && many == 1 {
		return one
	}
	// Alike in everything, words around them too: told apart only while nothing at all has moved.
	if l.Tree.Fingerprint() == now.Fingerprint() && n.Index < len(now.Nodes) {
		return now.Nodes[n.Index]
	}
	return nil
}

// sameScreen says whether at least half of what was listed is still there.
func (l *List) sameScreen(now *Tree) bool {
	there := map[string]int{}
	for _, n := range now.Nodes {
		if !n.Box.Empty() {
			there[n.identity()]++
		}
	}
	listed, still := 0, 0
	for _, item := range l.Items {
		if item.Name == "" && item.Node.OwnName() == "" && blank(item.Node.ResourceID) {
			continue // it says nothing to know it by
		}
		listed++
		if who := item.Node.identity(); there[who] > 0 {
			there[who]--
			still++
		}
	}
	return listed == 0 || still*2 >= listed
}

// Fingerprint is the whole screen in one string: two trees with the same one show the same thing in the same places.
func (t *Tree) Fingerprint() string {
	var b strings.Builder
	for _, n := range t.Nodes {
		b.WriteString(n.identity())
		b.WriteByte(1)
		b.WriteString(n.Text)
		b.WriteByte(1)
		b.WriteString(n.Box.String())
		b.WriteString(strconv.FormatBool(n.Checked) + strconv.FormatBool(n.Chosen) + strconv.FormatBool(n.Enabled) + strconv.FormatBool(n.Focused))
		b.WriteByte(2)
	}
	return b.String()
}

// New is the names on l that were not on before, in the order they stand, at most most of them.
func (l *List) New(before *List, most int) []string {
	had := map[string]int{}
	for _, item := range before.Items {
		had[item.Name]++
	}
	var fresh []Item
	for _, item := range l.Items {
		if item.Name == "" || strings.HasPrefix(item.Name, "#") {
			continue
		}
		if had[item.Name] > 0 {
			had[item.Name]--
			continue
		}
		fresh = append(fresh, item)
	}
	sort.SliceStable(fresh, func(i, j int) bool { return fresh[i].Box.Y1 < fresh[j].Box.Y1 })
	var names []string
	for _, item := range fresh {
		if len(names) == most {
			break
		}
		names = append(names, clip(item.Name, 60))
	}
	return names
}

// Reach is a point of n a tap would land on n at: its middle, or a quarter of the way in from a corner when something drawn over it
// is in the way. covered is true when every one of them is.
func (t *Tree) Reach(n *Node, s Scale) (x, y int, covered bool) {
	box := n.Box
	if s.Width > 0 {
		box = box.Within(Box{0, 0, s.Width, s.Height})
	}
	family := n.family()
	var bar *Node // the bar n is in, which is drawn over all that stands beside it
	for p := n; p != nil && bar == nil; p = p.Parent {
		if p.Over {
			bar = p
		}
	}
	beside := func(o *Node) bool { // o stands beside bar, under it
		if bar == nil || bar.Parent == nil {
			return false
		}
		inBar, byBar := false, false
		for p := o; p != nil; p = p.Parent {
			inBar = inBar || p == bar
			byBar = byBar || p == bar.Parent
		}
		return byBar && !inBar
	}
	cx, cy := box.Center()
	qx, qy := box.Width()/4, box.Height()/4
	for _, at := range [][2]int{{cx, cy}, {box.X1 + qx, box.Y1 + qy}, {box.X2 - qx, box.Y1 + qy}, {box.X1 + qx, box.Y2 - qy}, {box.X2 - qx, box.Y2 - qy}} {
		free := true
		for _, o := range t.Nodes[n.Index:] { // what is later in the tree is drawn over what is earlier
			if !family[o] && !o.Box.Empty() && (o.Clickable || o.Editable() || o.Control()) && o.Box.Holds(at[0], at[1]) && !beside(o) {
				free = false
				break
			}
		}
		for _, o := range t.Nodes { // and a bar over what stands beside it, wherever it is in the tree
			if free && o.Over && !family[o] && o.Parent != nil && family[o.Parent] && o.Box.Holds(at[0], at[1]) {
				free = false
				break
			}
		}
		if free {
			return at[0], at[1], false
		}
	}
	return cx, cy, true
}

// family is n, everything it stands in, and everything that stands in it.
func (n *Node) family() map[*Node]bool {
	family := map[*Node]bool{}
	for p := n; p != nil; p = p.Parent {
		family[p] = true
	}
	var down func(of *Node)
	down = func(of *Node) {
		family[of] = true
		for _, in := range of.Children {
			down(in)
		}
	}
	down(n)
	return family
}
