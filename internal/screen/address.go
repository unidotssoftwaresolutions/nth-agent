package screen

import (
	"sort"
	"strconv"
	"strings"
)

// ── THE ADDRESS NthCase's RECORDER GIVES AN ELEMENT ──────────────────────────────────────────────────────────────────
//
// The session log names what each action touched the way NthCase's Recorder names it when a person taps the same element by
// hand, so a session can later become a scenario of recorded steps. The forms are Appium's own: `accessibility-id=…`,
// `resource-id=…`, `text=…`, and `uiautomator=new UiSelector()….instance(N)`, N counted from 0 in document order.
//
// THE RULES, the Recorder's:
//   - a handle that names exactly one element wins, in the order description, id, text; then the same order whatever it names;
//   - a field's text is what somebody typed, so it is never its address; nor is a slider's, which is its value;
//   - a nameless control takes the name of one element inside it, when that name is on the screen once;
//   - a handle several elements share is given the instance of the one meant;
//   - a tap at a point means the smallest control there that has a handle; then the smallest control known by its class; then
//     whatever has a handle around it.

// Address is where an action went, in the Recorder's form.
type Address struct {
	Selector string // "" when nothing under the action has an address
	Unique   bool   // the handle named one element before an instance was added
	Node     *Node  // the element it names
}

// Kinds of address: what a tap means and what typing means.
const (
	ForTap  = "tap"
	ForType = "type"
)

// counts is how many elements carry each value.
type counts struct{ desc, id, text map[string]int }

func (t *Tree) count() counts {
	c := counts{map[string]int{}, map[string]int{}, map[string]int{}}
	for _, n := range t.Nodes {
		if n.Desc != "" {
			c.desc[n.Desc]++
		}
		if n.ResourceID != "" {
			c.id[n.ResourceID]++
		}
		if n.Text != "" {
			c.text[n.Text]++
		}
	}
	return c
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// handle is n's best handle that is not its bare class, or "".
func (t *Tree) handle(n *Node, c counts) string {
	desc, id, text := n.Desc, n.ResourceID, n.Text
	if blank(desc) {
		desc = ""
	}
	if blank(id) {
		id = ""
	}
	if n.Editable() || n.Slider() {
		text = ""
	}
	switch {
	case desc != "" && c.desc[desc] == 1:
		return "accessibility-id=" + desc
	case id != "" && c.id[id] == 1:
		return "resource-id=" + id
	case text != "" && c.text[text] == 1:
		return "text=" + text
	case desc != "":
		return "accessibility-id=" + desc
	case id != "":
		return "resource-id=" + id
	case text != "":
		return "text=" + text
	}
	if n.Text == "" {
		if _, selector := n.lent(c); selector != "" {
			return selector
		}
	}
	// Two fields with no handle of their own are each the field of that class, by its place among them.
	if n.Editable() && !n.Password {
		if _, of := t.among(n, func(o *Node) bool { return o.Class == n.Class }); of > 1 {
			return t.byClass(n)
		}
	}
	return ""
}

// The furthest below a control its name may stand, and the longest name it may take.
const (
	lentDepth = 3
	lentLong  = 64
)

// lent is the name a nameless control takes from one element inside it, and that element's own handle.
func (n *Node) lent(c counts) (label, selector string) {
	if !n.Clickable || n.Box.Empty() {
		return "", ""
	}
	var walk func(of *Node, left int) bool
	walk = func(of *Node, left int) bool {
		if left == 0 {
			return false
		}
		for _, in := range of.Children {
			if !in.Box.Empty() && n.Box.Encloses(in.Box) {
				switch {
				case !blank(in.Desc) && len(in.Desc) <= lentLong && c.desc[in.Desc] == 1:
					label, selector = in.Desc, "accessibility-id="+in.Desc
					return true
				case !blank(in.Text) && len(in.Text) <= lentLong && !in.Editable() && c.text[in.Text] == 1:
					label, selector = in.Text, "text="+in.Text
					return true
				}
			}
			if walk(in, left-1) {
				return true
			}
		}
		return false
	}
	walk(n, lentDepth)
	return label, selector
}

func quoted(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// among is n's place among the elements that say yes, and how many do.
func (t *Tree) among(n *Node, yes func(*Node) bool) (place, of int) {
	place = -1
	for _, other := range t.Nodes {
		if !yes(other) {
			continue
		}
		if other == n {
			place = of
		}
		of++
	}
	return place, of
}

func (t *Tree) byClass(n *Node) string {
	place, _ := t.among(n, func(o *Node) bool { return o.Class == n.Class })
	if n.Class == "" || place < 0 {
		return ""
	}
	return "uiautomator=new UiSelector().className(" + quoted(n.Class) + ").instance(" + strconv.Itoa(place) + ")"
}

// mint is n's whole address, with its instance when its handle is shared.
func (t *Tree) mint(n *Node, c counts) Address {
	h := t.handle(n, c)
	attr, value, _ := strings.Cut(h, "=")
	var same func(*Node) bool
	method := ""
	switch attr {
	case "accessibility-id":
		same, method = func(o *Node) bool { return o.Desc == value }, "description"
	case "resource-id":
		same, method = func(o *Node) bool { return o.ResourceID == value }, "resourceId"
	case "text":
		same, method = func(o *Node) bool { return o.Text == value }, "text"
	case "uiautomator":
		return Address{Selector: h, Unique: true, Node: n}
	default:
		if n.Control() {
			_, of := t.among(n, func(o *Node) bool { return o.Class == n.Class })
			return Address{Selector: t.byClass(n), Unique: of == 1, Node: n}
		}
		return Address{Node: n}
	}
	place, of := t.among(n, same)
	if of <= 1 || place < 0 {
		return Address{Selector: h, Unique: true, Node: n}
	}
	return Address{Selector: "uiautomator=new UiSelector()." + method + "(" + quoted(value) + ").instance(" + strconv.Itoa(place) + ")", Node: n}
}

// smallestFirst is every element under the point, the smallest first.
func (t *Tree) smallestFirst(x, y int) []*Node {
	var under []*Node
	for _, n := range t.Nodes {
		if !n.Box.Empty() && n.Box.Holds(x, y) {
			under = append(under, n)
		}
	}
	sort.SliceStable(under, func(i, j int) bool { return under[i].Box.Area() < under[j].Box.Area() })
	return under
}

// AddressAt is what a tap (or typing) at the point means, as the Recorder would keep it.
func (t *Tree) AddressAt(x, y int, kind string) Address {
	c, under := t.count(), t.smallestFirst(x, y)
	for _, n := range under {
		fits := n.Clickable || n.Control()
		if kind == ForType {
			fits = n.classHas("EditText")
		}
		if fits && t.handle(n, c) != "" {
			return t.mint(n, c)
		}
	}
	for _, n := range under {
		fits := n.Control()
		if kind == ForType {
			fits = n.classHas("EditText")
		}
		if fits && t.handle(n, c) == "" {
			if a := t.mint(n, c); a.Selector != "" {
				return a
			}
		}
	}
	for _, n := range under {
		if t.handle(n, c) != "" {
			return t.mint(n, c)
		}
	}
	if len(under) > 0 {
		return Address{Node: under[0]}
	}
	return Address{}
}

// ScrollerAt is the innermost element that scrolls under the point, as the Recorder names a scroll's container.
func (t *Tree) ScrollerAt(x, y int) Address {
	for _, n := range t.smallestFirst(x, y) {
		if n.Scrolls() {
			return t.ScrollerOf(n)
		}
	}
	return Address{}
}

// ScrollerOf is n as a scroll's container, for a caller that knows which element it meant: a list can stand under a row of its own
// that scrolls the other way, and the row is what is under the finger.
func (t *Tree) ScrollerOf(n *Node) Address {
	c := t.count()
	if t.handle(n, c) != "" {
		return t.mint(n, c)
	}
	return Address{Selector: t.byClass(n), Node: n}
}

// Noun is what the Recorder calls n in a step's words.
func (n *Node) Noun() string {
	switch {
	case n.classHas("EditText"):
		return "field"
	case n.classHas("Button"):
		return "button"
	case n.classHas("CheckBox"):
		return "checkbox"
	case n.classHas("Switch"):
		return "switch"
	}
	return ""
}

// OwnName is what n says itself: its description, else its text, never what is typed into a field.
func (n *Node) OwnName() string {
	if !blank(n.Desc) {
		return strings.TrimSpace(n.Desc)
	}
	if !blank(n.Text) && !n.Editable() {
		return strings.TrimSpace(n.Text)
	}
	return ""
}
