package screen

import (
	"strings"
)

// ── AN ELEMENT NAMED LIKE OTHERS, FOUND BY THE TEXT AROUND IT ────────────────────────────────────────────────────────
//
// An element whose handle others share was found by its place among them: the third "Add" of a list. A place depends on how far the list
// scrolled, on the screen's size and on the device, so the same address finds another element on another phone. Such an element is found
// instead the way NthCase's runs find the element of a list item that has no handle of its own: by a text near it that no other element shows,
// then from that text to it. Not by its place.
//   - THE CONTAINER is the nearest element around it that holds such a text outside the element itself: a row's title, a card's name. It
//     holds no other element named like it: one that does is the list, and what it shows names no one row.
//   - THE TEXT is one there that one element alone of the whole description shows, first in the order the screen is described. It is no
//     control, no field and no value, and is a name's length (lentLong). On iOS it is read by its label; on Android by its text, else its
//     description: what NthCase's runs read an item's name by.
//   - THE WAY is up from the text to the smallest element that holds both, then down to the element by what it is: on iOS its name, else its
//     kind and its label, else its kind; on Android its description, its id, its text, else its class. On Android, where the element stands
//     under the text's own parent, UiAutomator's search from a parent; else, on both, an XPath.
//   - EACH ADDRESS IS READ BACK off the whole description, what this package leaves out included, before it is kept: it finds this element and
//     no other. When none does, the element keeps its place among the others, and says so (ByPlace).
//
// It reads the screen's structure alone: no word of any language, and no rule for one app.
//
// A SCROLL UNTIL SUCH AN ELEMENT SHOWS scrolls until its text shows (AnchorSelector): NthCase's runs read the end of such a scroll off the page
// by the forms of an element's own handle, and the text's is one.

// anchored is a, found by the text around it when its address counts its place among others.
func (t *Tree) anchored(a Address) Address {
	if a.Selector == "" || (a.alike < 2 && !a.wordy) || a.Node == nil || a.like == nil {
		return a
	}
	var found Address
	ok := false
	if a.wordy && a.alike < 2 { // the only one of its kind here, which says nothing of another screen
		found, ok = t.beside(a.Node, tellsShortly, tellsShortly)
	} else if t.IsApple() {
		found, ok = t.appleAnchored(a.Node, a.like, a.self)
	} else {
		found, ok = t.androidAnchored(a.Node, a.like, a.self)
	}
	if !ok && a.wordy && a.alike > 1 { // among several of its kind, step by step from the text beside it, as a check's element is found
		found, ok = t.beside(a.Node, tellsShortly, tellsShortly)
	}
	if !ok {
		a.ByPlace = true
		return a
	}
	return found
}

// tellsShortly says whether a text can stand in an address.
func tellsShortly(text string) bool { return short(text) != "" }

// xpathLiteral is a value as an XPath writes it: between double quotes, else single ones. Not ok when it holds both.
func xpathLiteral(v string) (string, bool) {
	switch {
	case !strings.Contains(v, `"`):
		return `"` + v + `"`, true
	case !strings.Contains(v, `'`):
		return `'` + v + `'`, true
	}
	return "", false
}

// anchorLong is the longest text an element is found by: a paragraph is no name.
const anchorLong = lentLong

// ── iOS ──────────────────────────────────────────────────────────────────────────────────────────────────────────────

// appleAnchored is n's address through the text of the nearest container around it, on a screen of Apple's.
func (t *Tree) appleAnchored(n *Node, like func(int) bool, self int) (Address, bool) {
	raw, target := t.apple, n.raw
	if target < 0 || target >= len(raw) {
		return Address{}, false
	}
	labels, names := map[string]int{}, map[string]int{}
	for _, a := range raw {
		if a.label != "" {
			labels[a.label]++
		}
		if a.name != "" {
			names[a.name]++
		}
	}
	nodeAt := make(map[int]*Node, len(t.Nodes))
	for _, m := range t.Nodes {
		nodeAt[m.raw] = m
	}
	inside := func(i, of int) bool { return i >= of && i < raw[of].end }
	own := raw[target]
	var steps []func(appled) bool
	var written []string
	if lit, ok := xpathLiteral(own.name); ok && own.byName() != "" {
		steps, written = append(steps, func(o appled) bool { return o.name == own.name }), append(written, "*[@name="+lit+"]")
	}
	if lit, ok := xpathLiteral(own.label); ok && own.byLabel() != "" {
		steps = append(steps, func(o appled) bool { return o.kind == own.kind && o.label == own.label })
		written = append(written, own.kind+"[@label="+lit+"]")
	}
	if own.kind != "" {
		steps, written = append(steps, func(o appled) bool { return o.kind == own.kind }), append(written, own.kind)
	}

	below := target
	for up := raw[target].parent; up >= 0; below, up = up, raw[up].parent {
		for j := up + 1; j < raw[up].end; j++ {
			if j != self && like(j) { // the list: what it shows names no one row
				return Address{}, false
			}
		}
		for i := up + 1; i < raw[up].end; i++ {
			a, m := raw[i], nodeAt[i]
			if inside(i, below) || m == nil || !m.names() || blank(a.label) || labels[a.label] != 1 || len(a.label) > anchorLong {
				continue
			}
			lit, ok := xpathLiteral(a.label)
			if !ok {
				continue
			}
			levels := 0
			for p := i; p != up; p = raw[p].parent {
				levels++
			}
			for s, step := range steps {
				found := 0
				for j := up + 1; j < raw[up].end; j++ {
					if step(raw[j]) {
						if found++; j != target {
							found = 2
						}
					}
				}
				if found != 1 {
					continue
				}
				return Address{Selector: "xpath=//*[@label=" + lit + "]" + strings.Repeat("/..", levels) + "//" + written[s], Unique: true, Node: n,
					Anchor: a.label, AnchorSelector: t.appleTextAddress(i, names)}, true
			}
		}
	}
	return Address{}, false
}

// appleTextAddress is the own address of the text at i, whose label no other element has: its name when no other element has that, else its
// kind and its label, the forms a run reads off the page.
func (t *Tree) appleTextAddress(i int, names map[string]int) string {
	a := t.apple[i]
	if a.name != "" && names[a.name] == 1 {
		return "accessibility-id=" + a.name
	}
	return "classchain=**/" + a.kind + "[`label == \"" + chainLiteral(a.label) + "\"`]"
}

// names says whether n is an element whose words may name what stands around it: it says something, and is no control, no field and no
// value.
func (n *Node) names() bool {
	return !n.actionable() && !n.Editable() && !n.Control() && !n.Changes() && !n.Scrolls()
}

// ── ANDROID ──────────────────────────────────────────────────────────────────────────────────────────────────────────

// androidAnchored is n's address through the text of the nearest container around it, on Android.
func (t *Tree) androidAnchored(n *Node, like func(int) bool, self int) (Address, bool) {
	c := t.count()
	type handle struct{ attr, method, value string }
	var owns []handle
	if short(n.Desc) != "" {
		owns = append(owns, handle{"content-desc", "description", n.Desc})
	}
	if !blank(n.ResourceID) {
		owns = append(owns, handle{"resource-id", "resourceId", n.ResourceID})
	}
	if short(n.Text) != "" && !n.Changes() {
		owns = append(owns, handle{"text", "text", n.Text})
	}
	if n.Class != "" {
		owns = append(owns, handle{"class", "className", n.Class})
	}
	valueOf := func(o *Node, attr string) string {
		switch attr {
		case "content-desc":
			return o.Desc
		case "resource-id":
			return o.ResourceID
		case "text":
			return o.Text
		}
		return o.Class
	}
	// alone says whether, among what of holds, n is the one element whose attr is value.
	alone := func(of *Node, h handle) bool {
		found := 0
		var walk func(*Node)
		walk = func(p *Node) {
			for _, in := range p.Children {
				if valueOf(in, h.attr) == h.value {
					if found++; in != n {
						found = 2
					}
				}
				walk(in)
			}
		}
		walk(of)
		return found == 1
	}

	below := n
	for up := n.Parent; up != nil; below, up = up, up.Parent {
		var texts []*Node
		var walk func(*Node)
		walk = func(p *Node) {
			for _, in := range p.Children {
				if in == below {
					continue
				}
				texts = append(texts, in)
				walk(in)
			}
		}
		walk(up)
		for _, m := range all(up) {
			if m.Index != self && like(m.Index) { // the list: what it shows names no one row
				return Address{}, false
			}
		}
		for _, m := range texts {
			if !m.names() {
				continue
			}
			by, method, said := "", "", ""
			switch {
			case !blank(m.Text) && c.text[m.Text] == 1 && len(m.Text) <= anchorLong:
				by, method, said = "text", "text", m.Text
			case !blank(m.Desc) && c.desc[m.Desc] == 1 && len(m.Desc) <= anchorLong:
				by, method, said = "content-desc", "description", m.Desc
			default:
				continue
			}
			anchorAt := "text=" + said
			if by == "content-desc" {
				anchorAt = "accessibility-id=" + said
			}
			for _, h := range owns {
				if m.Parent == up && alone(up, h) { // the element stands under the text's own parent: UiAutomator's own search from there
					return Address{Selector: "uiautomator=new UiSelector()." + method + "(" + quoted(said) + ").fromParent(new UiSelector()." + h.method + "(" +
						quoted(h.value) + "))", Unique: true, Node: n, Anchor: said, AnchorSelector: anchorAt}, true
				}
				lit, ok := xpathLiteral(said)
				own, ownOK := xpathLiteral(h.value)
				if !ok || !ownOK || !alone(up, h) {
					continue
				}
				levels := 0
				for p := m; p != up; p = p.Parent {
					levels++
				}
				return Address{Selector: "xpath=//*[@" + by + "=" + lit + "]" + strings.Repeat("/..", levels) + "//*[@" + h.attr + "=" + own + "]", Unique: true,
					Node: n, Anchor: said, AnchorSelector: anchorAt}, true
			}
		}
	}
	return Address{}, false
}

// all is every element inside of, in document order.
func all(of *Node) []*Node {
	var in []*Node
	var walk func(*Node)
	walk = func(p *Node) {
		for _, c := range p.Children {
			in = append(in, c)
			walk(c)
		}
	}
	walk(of)
	return in
}

// alike is how many share a handle, as an Address keeps it: 0 when one alone has it.
func alike(of int) int {
	if of < 2 {
		return 0
	}
	return of
}
