package screen

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ── THE ELEMENT A CHECK READS ────────────────────────────────────────────────────────────────────────────────────────
//
// A check on a price, a count or a date is made on one element: a run finds it by an address and compares the text it reads there. So the
// address must find that element WHATEVER IT SHOWS. The address of a step may be the element's own text; for a check that would only find what
// it is meant to prove. In this order, none of them holding the value:
//   - THE ELEMENT'S OWN, when it names that element alone: its id, else its description; on iOS its name, else its label or a field's placeholder.
//     An element around it that shows the very same text may lend its own;
//   - BESIDE A TEXT, as anchor.go finds one of several alike: from a text near it that no other element shows, such as "Total", then by its id
//     among what stands around the two, else step by step through the elements between them;
//   - its own, counted among those that share it.
//
// A run reads one text of an element: on Android its text, else its description; on iOS its value, else its label. An element that shows the value
// in another way has no address here.

// Showing is the elements that show value, in document order: those that show exactly it, else those whose text holds it as a whole value. Of two
// that show it one inside the other, it is the inner one.
func (t *Tree) Showing(value string, scale Scale) []*Node {
	value = fold(value)
	if value == "" {
		return nil
	}
	whole := Box{0, 0, scale.Width, scale.Height}
	for _, shows := range []func(string) bool{
		func(s string) bool { return s == value },
		func(s string) bool { return holdsValue(s, value) },
	} {
		found := map[*Node]bool{}
		for _, n := range t.Nodes {
			seen := !n.Box.Empty() && (scale.Width == 0 || !n.Box.Within(whole).Empty())
			if seen && !n.Password && slices.ContainsFunc(t.shown(n), func(s string) bool { return shows(fold(s)) }) {
				found[n] = true
				for p := n.Parent; p != nil; p = p.Parent {
					delete(found, p)
				}
			}
		}
		if len(found) > 0 {
			return slices.DeleteFunc(slices.Clone(t.Nodes), func(n *Node) bool { return !found[n] })
		}
	}
	return nil
}

// shown is the texts a person sees of n.
func (t *Tree) shown(n *Node) []string {
	texts := []string{n.Text, n.Desc}
	if t.IsApple() && n.isApple("StaticText", "Other") {
		texts = append(texts, t.apple[n.raw].value)
	}
	return texts
}

// read is the text a run reads of n.
func (t *Tree) read(n *Node) string {
	own, other := n.Text, n.Desc
	if t.IsApple() {
		own, other = t.apple[n.raw].value, t.apple[n.raw].label
	}
	if blank(own) {
		return other
	}
	return own
}

// CheckAddress is an address a run reads value at: n's, which shows it. may says whether a text may stand in an address at all. One with no Selector
// when there is none.
func (t *Tree) CheckAddress(n *Node, value string, may func(string) bool) Address {
	value = fold(value)
	if n.InWebPage() || !holdsValue(fold(t.read(n)), value) {
		return Address{Node: n}
	}
	usable := without(value, may)
	own := func(s string) bool { return usable(s) && !tells(fold(s), value) }
	if a, ok := t.ownAddress(n, own); ok {
		return a
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if fold(t.read(p)) == fold(t.read(n)) && !p.Password {
			if a, ok := t.ownAddress(p, own); ok {
				return a
			}
		}
	}
	if a, ok := t.beside(n, usable, own); ok {
		return a
	}
	a := Address{}
	switch {
	case t.IsApple() && own(t.apple[n.raw].byName()):
		a = t.appleMint(n)
	case !t.IsApple() && own(n.ResourceID):
		a = t.placed(n, "resource-id", n.ResourceID)
	case !t.IsApple() && own(short(n.Desc)):
		a = t.placed(n, "accessibility-id", n.Desc)
	}
	a.Node = n
	return a
}

// Beside is the text near n that a person would tell it by, "" when there is none.
func (t *Tree) Beside(n *Node, value string, may func(string) bool) string {
	usable := without(fold(value), may)
	a, _ := t.beside(n, usable, usable)
	return a.Anchor
}

// without is may, for a text that also says something and does not hold the value: neither as it is written nor without the signs around it, as
// an id would have it.
func without(value string, may func(string) bool) func(string) bool {
	core := strings.TrimFunc(value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return func(s string) bool {
		return !blank(s) && may(s) && !holdsValue(fold(s), value) && (core == "" || !holdsValue(fold(s), core))
	}
}

// tells says whether a name an element has of its own says one of the numbers of value: "28 dollars" for "$28.00", which is the value read aloud. The
// text beside it may, since the tray of row 12 can cost $12.00.
func tells(name, value string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(value, func(r rune) bool { return !unicode.IsDigit(r) }), func(number string) bool {
		return strings.Trim(number, "0") != "" && holdsValue(name, number)
	})
}

// ownAddress is n's address by a handle of its own that no other element has.
func (t *Tree) ownAddress(n *Node, usable func(string) bool) (Address, bool) {
	selector := ""
	if t.IsApple() {
		a := t.apple[n.raw]
		alone := func(yes func(appled) bool) bool {
			first := slices.IndexFunc(t.apple, yes)
			return first == n.raw && !slices.ContainsFunc(t.apple[first+1:], yes)
		}
		switch {
		case usable(a.byName()) && alone(func(o appled) bool { return o.name == a.name }):
			selector = "accessibility-id=" + a.name
		case usable(a.byLabel()) && alone(func(o appled) bool { return o.kind == a.kind && o.label == a.label }):
			selector = "classchain=**/" + a.kind + "[`label == \"" + chainLiteral(a.label) + "\"`]"
		case usable(a.byPlaceholder()) && alone(func(o appled) bool { return o.kind == a.kind && o.placeholder == a.placeholder }):
			selector = "classchain=**/" + a.kind + "[`placeholderValue == \"" + chainLiteral(a.placeholder) + "\"`]"
		}
	} else {
		c := t.count()
		switch {
		case usable(n.ResourceID) && c.id[n.ResourceID] == 1:
			selector = "resource-id=" + n.ResourceID
		case usable(short(n.Desc)) && c.desc[n.Desc] == 1:
			selector = "accessibility-id=" + n.Desc
		}
	}
	return Address{Selector: selector, Unique: true, Node: n}, selector != ""
}

// ── BESIDE A TEXT ────────────────────────────────────────────────────────────────────────────────────────────────────

// spot is an element as an XPath counts it: every one of the description, those this package leaves out included.
type spot struct {
	parent, end   int
	kind, id      string
	attr, says    string // the text a person may tell something else by, and the attribute it is
	node          *Node  // nil for one that was left out
	scrolls, seen bool
}

func (t *Tree) spots() []spot {
	var all []spot
	if t.IsApple() {
		all = make([]spot, len(t.apple))
		for i, a := range t.apple {
			all[i] = spot{parent: a.parent, end: a.end, kind: a.kind, id: a.byName(), attr: "label", says: a.label}
		}
		for _, n := range t.Nodes {
			all[n.raw].node = n
		}
	} else {
		all = make([]spot, len(t.Nodes))
		for i, n := range t.Nodes {
			all[i] = spot{parent: -1, end: i + 1, kind: n.Class, id: n.ResourceID, attr: "text", says: n.Text, node: n}
			if blank(n.Text) {
				all[i].attr, all[i].says = "content-desc", n.Desc
			}
			if n.Parent != nil {
				all[i].parent = n.Parent.Index
			}
		}
		for i := len(all) - 1; i > 0; i-- {
			if p := all[i].parent; p >= 0 {
				all[p].end = max(all[p].end, all[i].end)
			}
		}
	}
	for i, s := range all {
		all[i].scrolls, all[i].seen = s.node != nil && s.node.Scrolls(), s.node != nil && !s.node.Box.Empty()
	}
	return all
}

// beside is n's address from a text near it that no other element shows. THE NEAREST ELEMENT AROUND n THAT HOLDS SUCH A TEXT holds both. Of several
// there it is one on n's own line, then one without a number, since a number is likely to be a value too, then the nearest. One on
// another line that stands far off is not used. A text that belongs to another row is none of n's: one in a part that shows more than itself counts only on n's line, and so does any once n stands in one of
// several rows alike. Beyond a list nothing is looked for.
func (t *Tree) beside(n *Node, usable, own func(string) bool) (Address, bool) {
	all, me := t.spots(), n.Index
	if t.IsApple() {
		me = n.raw
	}
	type said struct{ attr, kind, says string }
	times := map[said]int{} // by any kind, and by each
	for _, s := range all {
		times[said{s.attr, "", s.says}]++
		times[said{s.attr, s.kind, s.says}]++
	}
	texts := func(i int) int { // how many different texts a part shows
		different := map[string]bool{}
		for _, s := range all[i:all[i].end] {
			if s.seen && !blank(s.node.OwnName()) {
				different[s.node.OwnName()] = true
			}
		}
		return len(different)
	}
	under := func(i, up int) int { // the part of up that holds i
		for all[i].parent != up {
			i = all[i].parent
		}
		return i
	}
	for below, up := me, all[me].parent; up >= 0; below, up = up, all[up].parent {
		inRow := false
		if below != me && texts(below) > 1 {
			for i := up + 1; i < all[up].end; i = all[i].end {
				inRow = inRow || i != below && all[i].kind == all[below].kind && all[i].end-i == all[below].end-below
			}
		}
		best, bestLine, bestNumber, bestFar := -1, false, false, 0
		for i := up + 1; i < all[up].end; i++ {
			s := all[i]
			if i >= below && i < all[below].end || !s.seen || !s.node.names() || s.node.InWebPage() || !usable(s.says) || len(s.says) > anchorLong ||
				oneLine(s.says) != s.says || !strings.ContainsFunc(s.says, unicode.IsLetter) {
				continue
			}
			if times[said{s.attr, "", s.says}] != 1 && (!t.IsApple() || times[said{s.attr, s.kind, s.says}] != 1) {
				continue
			}
			if _, ok := xpathLiteral(s.says); !ok {
				continue
			}
			line, number := sameLine(s.node.Box, n.Box), strings.ContainsFunc(s.says, unicode.IsDigit)
			if all[up].scrolls && (below != me || s.parent != up) || !line && (inRow || texts(under(i, up)) > 1) {
				continue
			}
			far := gap(s.node.Box, n.Box)
			if !line && far > 3*max(s.node.Box.Height(), n.Box.Height()) {
				continue
			}
			if best < 0 || line && !bestLine || line == bestLine && (!number && bestNumber || number == bestNumber && far < bestFar) {
				best, bestLine, bestNumber, bestFar = i, line, number, far
			}
		}
		if best >= 0 {
			s := all[best]
			from := "*"
			if times[said{s.attr, "", s.says}] != 1 {
				from = s.kind
			}
			lit, _ := xpathLiteral(s.says)
			path := "xpath=//" + from + "[@" + s.attr + "=" + lit + "]"
			for i := best; all[i].parent != up; i = all[i].parent {
				path += "/.."
			}
			return Address{Selector: path + t.way(all, up, under(best, up), below, me, own), Unique: true, Node: n, Anchor: s.says,
				AnchorSelector: t.ownTextAddress(best, s)}, true
		}
		if inRow || all[up].scrolls {
			break
		}
	}
	return Address{}, false
}

// ownTextAddress is the own address of a text that no other element shows, by the forms a run reads off the page.
func (t *Tree) ownTextAddress(i int, s spot) string {
	switch {
	case t.IsApple():
		names := map[string]int{}
		for _, a := range t.apple {
			names[a.name]++
		}
		return t.appleTextAddress(i, names)
	case s.attr == "text":
		return "text=" + s.says
	}
	return "accessibility-id=" + s.says
}

// way is the rest of the path, from one part of up to me, in another: by me's id where no other element of up has it, else from part to part.
func (t *Tree) way(all []spot, up, from, below, me int, own func(string) bool) string {
	if id, ok := xpathLiteral(all[me].id); ok && own(all[me].id) && !all[up].scrolls {
		same := 0
		for _, s := range all[up+1 : all[up].end] {
			if s.id == all[me].id {
				same++
			}
		}
		if same == 1 {
			attr := "resource-id"
			if t.IsApple() {
				attr = "name"
			}
			return "/..//*[@" + attr + "=" + id + "]"
		}
	}
	place := func(i int) (place int) { // i's place among what its parent holds, from 1
		for at := all[i].parent + 1; at <= i; at = all[at].end {
			place++
		}
		return place
	}
	steps := place(below) - place(from)
	path := "/following-sibling::*[" + strconv.Itoa(steps) + "]"
	if steps < 0 {
		path = "/preceding-sibling::*[" + strconv.Itoa(-steps) + "]"
	}
	down := ""
	for i := me; i != below; i = all[i].parent {
		down = "/*[" + strconv.Itoa(place(i)) + "]" + down
	}
	return path + down
}

// sameLine says whether two boxes stand on one line: they share at least half the height of the taller one.
func sameLine(a, b Box) bool {
	return 2*(min(a.Y2, b.Y2)-max(a.Y1, b.Y1)) >= max(a.Height(), b.Height())
}

// gap is how far apart two boxes are, across and down.
func gap(a, b Box) int {
	return max(0, a.X1-b.X2, b.X1-a.X2) + max(0, a.Y1-b.Y2, b.Y1-a.Y2)
}

// ── A WHOLE VALUE ────────────────────────────────────────────────────────────────────────────────────────────────────

// fold is a text as two are compared: whatever its case, and as it is told, since that is how an AI tool gives one back.
func fold(s string) string { return strings.ToLower(Readable(s)) }

// Real is the text of this screen that is told as told is, when what the screen shows is not that very text: it holds something nobody sees. "" when none
// is. What is looked for on a phone is the text it has.
func (t *Tree) Real(told string) string {
	for _, n := range t.Nodes {
		if n.Password {
			continue
		}
		for _, text := range t.shown(n) {
			if own := oneLine(text); own != Readable(text) && Readable(text) == Readable(told) {
				return own
			}
		}
	}
	return ""
}

// holdsValue says whether text holds value whole, both folded: "$28.00" is not in "$128.00", nor "28" in "28.50" or "10:28", "28.00" in "1 128.00", or
// "$28.00" in "-$28.00".
func holdsValue(text, value string) bool {
	in, v := []rune(text), []rune(value)
	if len(v) == 0 {
		return false
	}
	for i := 0; i+len(v) <= len(in); i++ {
		if slices.Equal(in[i:i+len(v)], v) && !joined(in, i, i+len(v)) {
			return true
		}
	}
	return false
}

// joined says whether what stands at from to to is part of a longer word or number.
func joined(in []rune, from, to int) bool {
	at := func(i int) rune {
		if i < 0 || i >= len(in) {
			return ' '
		}
		return in[i]
	}
	word := func(i int) bool { return unicode.IsLetter(at(i)) || unicode.IsDigit(at(i)) }
	digit := func(i int) bool { return unicode.IsDigit(at(i)) }
	within := func(i int) bool { return strings.ContainsRune(".,:'’", at(i)) } // what stands between the digits of one number
	run := func(i, by int) (n int) {                                           // how many digits stand together there
		for ; digit(i); i += by {
			n++
		}
		return n
	}
	switch {
	case word(from-1) || word(to):
		return true
	case strings.ContainsRune("-−", at(from-1)) && !word(from-2):
		return true
	case digit(from) && digit(from-2) && (within(from-1) || at(from-1) == ' ' && run(from, 1) == 3):
		return true
	case digit(to-1) && digit(to+1) && (within(to) || at(to) == ' ' && run(to+1, 1) == 3):
		return true
	}
	return false
}
