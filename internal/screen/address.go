package screen

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ── THE ADDRESS NthCase's RECORDER GIVES AN ELEMENT ──────────────────────────────────────────────────────────────────
//
// The session log names what each action touched the way NthCase's Recorder names it when a person taps the same element by
// hand, so a session can later become a scenario of recorded steps. The forms are Appium's own: `accessibility-id=…`,
// `resource-id=…`, `text=…`, and `uiautomator=new UiSelector()….instance(N)`, N counted from 0 in document order.
//
// THE RULES, the Recorder's:
//   - a handle that names exactly one element wins, in the order description, id, text; then the same order whatever it names;
//   - a text that is a value is never an address: what somebody typed into a field, where a slider stands. The Recorder stops there;
//     here a switch's and a dropdown's are values too, since using one changes it (Node.Changes);
//   - a nameless control takes the name of the first element inside it that has one (title), which is the name a person reads it by and
//     the one its step's words use. NEVER A LATER ONE: what stands under a row's title is often its state, the network it is on or how full it
//     is, and that is another text tomorrow. The Recorder looks three levels down and takes the first name there that is on the screen once, so a
//     title one level deeper loses to the line under it; here it does not;
//   - a handle several elements share is given the instance of the one meant;
//   - a tap at a point means the smallest control there that has a handle; then the smallest control known by its class; then
//     whatever has a handle around it. A tap on an element known by its id is that element's, or that of a control inside it under the
//     finger, never a stranger's that overlaps it; and typing is the address of its own field, whatever stands over that (AddressOf).

// Address is where an action went, in the Recorder's form.
type Address struct {
	Selector string // "" when nothing under the action has an address
	Unique   bool   // the handle named one element before an instance was added
	Node     *Node  // the element it names

	// Anchor is the text an element named like others is found by instead of its place among them: the one its nearest container shows and no
	// other element does (anchor.go). AnchorSelector is that text's own address. Both "" for an element found by its own handle.
	Anchor, AnchorSelector string
	// ByPlace: others are named like it, nothing near it shows a text of its own, and so it is found by its place among them, which another
	// screen may give another element.
	ByPlace bool

	alike int // how many elements share its handle, when its address counts its place among them; 0 when it does not
	// like says whether the element at a place is one of those alike: on a screen of Apple's a place in Tree.apple, on Android in Tree.Nodes.
	// self is the place of the one the address counted, which is the element's title when it takes its address from inside it.
	like func(int) bool
	self int
	// wordy: its own words are too long to be its address.
	wordy bool
}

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

// handle is n's best handle that is not its bare class, or "". On a screen of Apple's it is its address in Apple's form (appleaddress.go).
func (t *Tree) handle(n *Node, c counts) string {
	if t.IsApple() {
		if !t.appleHandle(n) {
			return ""
		}
		return t.appleMint(n).Selector
	}
	desc, id, text := short(n.Desc), n.ResourceID, short(n.Text)
	if blank(id) {
		id = ""
	}
	if n.Changes() {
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
	if t.wordy(n) {
		return t.byClass(n)
	}
	// Two fields with no handle of their own are each the field of that class, by its place among them.
	if n.Editable() && !n.Password {
		if _, of := t.among(n, func(o *Node) bool { return o.Class == n.Class }); of > 1 {
			return t.byClass(n)
		}
	}
	return ""
}

// lentLong is the longest name a control takes from inside it: a paragraph is not a name.
//
// AN ELEMENT'S OWN TEXT IS ITS ADDRESS UP TO THE SAME BOUND, and so is its description. WAS: whatever its length, so that a step on a message
// carried the whole message, of which the step's sentence shows the beginning. A longer one is found by a text near it, else by its place
// (ofWordy).
const lentLong = 64

// short is a text of the screen as an address may hold it, "" for one that says nothing or is longer than a name.
func short(text string) string {
	if blank(text) || len(text) > lentLong {
		return ""
	}
	return text
}

// wordy says whether n has words of its own and none short enough to be its address. An id, which is a programmer's, is another matter.
func (t *Tree) wordy(n *Node) bool {
	if t.IsApple() {
		a := t.apple[n.raw]
		return a.byName() == "" && a.byLabel() == "" && a.byPlaceholder() == "" && (!blank(a.name) || !blank(a.label) || (a.is(fieldKinds) && !blank(a.placeholder)))
	}
	text := n.Text
	if n.Changes() {
		text = ""
	}
	return blank(n.ResourceID) && short(n.Desc) == "" && short(text) == "" && (!blank(n.Desc) || !blank(text))
}

// title is the element that names n: n itself, or the first one inside it that says something, however deep. A control inside n, such as
// the switch at the end of a row, has a name of its own and does not lend it. nil when nothing names n, or when n holds so many words that
// it is a region.
func (n *Node) title() *Node {
	says := func(of *Node) bool {
		return !blank(of.OwnName()) && !(of.Changes() && blank(of.Desc) && !of.Editable()) // "ON" is no name for a switch
	}
	if says(n) {
		return n
	}
	if n.Scrolls() || n.Changes() { // a dropdown holds its choice, and a list its rows
		return nil
	}
	var first *Node
	words := 0
	var walk func(of *Node)
	walk = func(of *Node) {
		for _, in := range of.Children {
			if in.actionable() || in.Scrolls() {
				continue
			}
			if says(in) {
				words++
				if first == nil {
					first = in
				}
			}
			walk(in)
		}
	}
	walk(n)
	if words > mergeMost {
		return nil
	}
	return first
}

// lent is the address a nameless control takes from its title.
func (t *Tree) lent(n *Node, c counts) (a Address, ok bool) {
	if !n.actionable() || n.Box.Empty() || n.Text != "" || n.Changes() {
		return Address{}, false
	}
	in := n.title()
	if in == nil || in == n || in.Box.Empty() || !n.Box.Encloses(in.Box) {
		return Address{}, false
	}
	desc, text := short(in.Desc), short(in.Text)
	if in.Changes() {
		text = ""
	}
	switch {
	case t.IsApple():
		if a = t.appleMint(in); a.Selector == "" || !t.appleHandle(in) || t.wordy(in) {
			return Address{}, false
		}
	case desc != "" && (c.desc[desc] == 1 || text == "" || c.text[text] > 1):
		a = t.placed(in, "accessibility-id", desc)
	case text != "":
		a = t.placed(in, "text", text)
	default:
		return Address{}, false
	}
	a.Node = n
	return a, true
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

// placed is the address of n by one of its handles, with its place among the elements that share it.
func (t *Tree) placed(n *Node, attr, value string) Address {
	var same func(*Node) bool
	method := ""
	switch attr {
	case "accessibility-id":
		same, method = func(o *Node) bool { return o.Desc == value }, "description"
	case "resource-id":
		same, method = func(o *Node) bool { return o.ResourceID == value }, "resourceId"
	default:
		same, method = func(o *Node) bool { return o.Text == value }, "text"
	}
	place, of := t.among(n, same)
	if of <= 1 || place < 0 {
		return Address{Selector: attr + "=" + value, Unique: true, Node: n}
	}
	return Address{Selector: "uiautomator=new UiSelector()." + method + "(" + quoted(value) + ").instance(" + strconv.Itoa(place) + ")", Node: n, alike: of,
		like: func(i int) bool { return same(t.Nodes[i]) }, self: n.Index}
}

// mint is n's whole address: by its own handle, else by the name it takes from inside it, else by its class and its place.
func (t *Tree) mint(n *Node, c counts) Address {
	if t.IsApple() {
		if t.appleHandle(n) {
			return t.appleMint(n)
		}
		if a, ok := t.lent(n, c); ok {
			return a
		}
		return t.appleMint(n)
	}
	switch attr, value, _ := strings.Cut(t.handle(n, c), "="); attr {
	case "":
	case "uiautomator": // a field by its class and its place, which handle gives only when others are of its class too, or one whose words are too long
		if t.wordy(n) {
			return t.ofWordy(n, t.ofClass(n, Address{Selector: attr + "=" + value, Node: n}))
		}
		return t.ofClass(n, Address{Selector: attr + "=" + value, Unique: true, Node: n})
	default:
		return t.placed(n, attr, value)
	}
	if a, ok := t.lent(n, c); ok {
		return a
	}
	if n.actionable() {
		_, of := t.among(n, func(o *Node) bool { return o.Class == n.Class })
		return t.ofClass(n, Address{Selector: t.byClass(n), Unique: of == 1, Node: n})
	}
	return Address{Node: n}
}

// ofWordy is a, the address by its kind and its place of an element whose own words are too long to be one. IT IS NEVER CALLED UNIQUE, even while no
// other is of its kind here: nothing in the address says which one is meant (anchored looks for a text near it that does).
func (t *Tree) ofWordy(n *Node, a Address) Address {
	a.Unique, a.wordy = false, true
	return a
}

// ofClass is a, an address by n's class and its place among that class.
func (t *Tree) ofClass(n *Node, a Address) Address {
	_, of := t.among(n, func(o *Node) bool { return o.Class == n.Class })
	a.alike, a.like, a.self = alike(of), func(i int) bool { return t.Nodes[i].Class == n.Class }, n.Index
	return a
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

// AddressAt is what a tap at the point means, as the Recorder would keep it.
func (t *Tree) AddressAt(x, y int) Address { return t.anchored(t.address(t.smallestFirst(x, y))) }

// AddressOf is what a tap on n at the point means, for a caller that knows which element it meant: n, or a control inside it that stands
// under the point and takes the tap. Only when n is nothing that can be touched is it what n stands in.
func (t *Tree) AddressOf(n *Node, x, y int) Address {
	family, around := n.family(), map[*Node]bool{}
	for p := n.Parent; p != nil; p = p.Parent {
		around[p] = true
	}
	var in, all []*Node
	for _, o := range t.smallestFirst(x, y) {
		if family[o] {
			all = append(all, o)
			if !around[o] {
				in = append(in, o)
			}
		}
	}
	if n.actionable() {
		if a := t.address(in); a.Selector != "" {
			return t.anchored(a)
		}
	}
	return t.anchored(t.address(all))
}

// FieldAddress is the address of a field that was typed into: its own, and never that of something over or around it.
func (t *Tree) FieldAddress(n *Node) Address { return t.anchored(t.mint(n, t.count())) }

// address is what a touch on these elements, the smallest first, is a touch on.
func (t *Tree) address(under []*Node) Address {
	c := t.count()
	named := func(n *Node) bool {
		if t.handle(n, c) != "" {
			return true
		}
		_, ok := t.lent(n, c)
		return ok
	}
	for _, n := range under {
		if (n.Clickable || n.Control()) && named(n) {
			return t.mint(n, c)
		}
	}
	// A control that nothing names is still what was touched, by its class and place. What stands around it is something else.
	for _, is := range []func(*Node) bool{
		func(n *Node) bool { return n.Control() || n.Editable() },
		func(n *Node) bool { return n.Clickable && !n.Scrolls() },
	} {
		for _, n := range under {
			if is(n) && !named(n) {
				if a := t.mint(n, c); a.Selector != "" {
					return a
				}
			}
		}
	}
	for _, n := range under {
		if named(n) {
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
	if t.IsApple() { // a list is no control, and is told by its kind and place when it has no name
		if a := t.appleMint(n); a.Selector != "" {
			return a
		}
		return Address{Selector: t.appleByKind(n), Node: n}
	}
	c := t.count()
	if t.handle(n, c) != "" {
		return t.mint(n, c)
	}
	return Address{Selector: t.byClass(n), Node: n}
}

// Noun is what the Recorder calls n in a step's words.
func (n *Node) Noun() string {
	switch {
	case n.Editable():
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

// OwnName is what n says itself: its description, else its text, or a field's hint; never what is typed into a field.
func (n *Node) OwnName() string {
	if !blank(n.Desc) {
		return strings.TrimSpace(n.Desc)
	}
	if n.Editable() {
		return strings.TrimSpace(n.Hint)
	}
	return strings.TrimSpace(n.Text)
}

// Called is what a person would call n: its own name, or its title's. "" when nothing names it.
func (n *Node) Called() string {
	if in := n.title(); in != nil {
		return clip(Readable(in.OwnName()), calledLong)
	}
	return ""
}

const calledLong = 60

// IDWords is the words of n's id: "com.example:id/searchPlate" says "search plate". An id with a number in it, or a letter or two long,
// is a programmer's and says nothing.
func (n *Node) IDWords() string {
	id := n.ResourceID
	var b strings.Builder
	before := ' '
	for _, r := range id[strings.LastIndex(id, "/")+1:] {
		switch {
		case unicode.IsDigit(r):
			return ""
		case !unicode.IsLetter(r):
			r = ' '
		case unicode.IsUpper(r) && unicode.IsLower(before):
			b.WriteRune(' ')
		}
		b.WriteRune(unicode.ToLower(r))
		before = r
	}
	if words := oneLine(b.String()); len([]rune(words)) > 2 {
		return clip(words, calledLong)
	}
	return ""
}
