package screen

import (
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
)

// ── AN ADDRESS IN APPLE'S FORM ───────────────────────────────────────────────────────────────────────────────────────
//
// On a screen of Apple's an address is one that NthCase's runs find on an iPhone, in the three forms they read there: `accessibility-id=…`,
// `classchain=…` and `predicate=…`. Android's forms (`resource-id=`, `text=`, `uiautomator=`) find nothing there. Which element an action was on is
// chosen as on Android (address.go); how it is written is the Recorder's own rule for iOS:
//   - an element with a name: accessibility-id=name; when others have that name too, classchain=**/*[`name == "…"`][N];
//   - with no name, a label: classchain=**/Kind[`label == "…"`], with [N] when others of its kind have that label;
//   - a field with neither: its placeholder, classchain=**/Kind[`placeholderValue == "…"`], with [N] when others of its kind say it too. The
//     Recorder counts the field's place among its kind instead; what an empty field says stays what it is when another field comes above it;
//   - a field or a control with none of these: its kind and its place among that kind, classchain=**/Kind[N].
//
// N COUNTS FROM 1, in document order, among every element of the description that has a size: the keyboard's and those scrolled out of sight
// included, as the Recorder counts them. A name is what Apple gives: the identifier a programmer set, else the label.

// appled is an element as Apple described it, before anything was left out.
type appled struct {
	kind, name, label, placeholder string
	value                          string // what a run reads of it, before its label (check.go)
	sized                          bool   // it has a width and a height, in whole points, as the Recorder reads them
	parent, end                    int    // the element it stands in (-1 for the first), and the place after the last element inside it
}

func rawApple(el xml.StartElement) appled {
	a := appled{kind: el.Name.Local}
	whole := func(v string) bool { n, err := strconv.Atoi(v); return err == nil && n > 0 }
	w, h := false, false
	for _, at := range el.Attr {
		switch at.Name.Local {
		case "type":
			if strings.HasPrefix(at.Value, apple) {
				a.kind = at.Value
			}
		case "name":
			a.name = at.Value
		case "label":
			a.label = at.Value
		case "value":
			a.value = at.Value
		case "placeholderValue":
			a.placeholder = at.Value
		case "width":
			w = whole(at.Value)
		case "height":
			h = whole(at.Value)
		}
	}
	a.sized = w && h
	return a
}

// fieldKinds are what a person types into; controlKinds, what may be told by its kind and place alone.
var (
	fieldKinds   = []string{"TextField", "SecureTextField", "SearchField", "TextView"}
	controlKinds = []string{"Button", "Cell", "Link", "Tab", "MenuItem", "Switch", "Toggle", "Key", "TextField", "SecureTextField", "SearchField",
		"Slider", "Stepper", "SegmentedControl", "PageIndicator", "Picker", "PickerWheel", "DatePicker"}
)

// byName, byLabel and byPlaceholder are what of a its address may be, "" for what may not: a text of the screen is one only as long as a name is
// (lentLong). A NAME THAT IS THE LABEL AGAIN IS SUCH A TEXT; any other is an identifier a programmer set, however long.
func (a appled) byName() string {
	if fold(a.name) == fold(a.label) {
		return short(a.name)
	}
	return a.name
}

func (a appled) byLabel() string { return short(a.label) }

func (a appled) byPlaceholder() string {
	if !a.is(fieldKinds) {
		return ""
	}
	return short(a.placeholder)
}

func (a appled) is(kinds []string) bool {
	return slices.Contains(kinds, strings.TrimPrefix(a.kind, apple))
}

// IsApple says whether t is a screen of Apple's, whose addresses are of Apple's form.
func (t *Tree) IsApple() bool { return t.apple != nil }

// rankOf is n's place among the elements that say yes, counted from 1, and how many do. 0 when n is not among them.
func (t *Tree) rankOf(n *Node, yes func(appled) bool) (place, of int) {
	for i, a := range t.apple {
		if !a.sized || !yes(a) {
			continue
		}
		if of++; i == n.raw {
			place = of
		}
	}
	return place, of
}

// chainLiteral is a value as it stands between the quotes of a class chain's condition: a backslash and a quote escaped, and the backtick that
// would end the condition doubled.
func chainLiteral(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "``").Replace(s)
}

// NameInChain is the name, the label or the placeholder that a class chain this agent writes finds its element by, as the element says it: the
// way back from chainLiteral. "" for any other address, and for a class chain by kind and place alone.
func NameInChain(selector string) string {
	chain, ok := strings.CutPrefix(selector, "classchain=**/")
	if !ok {
		return ""
	}
	_, cond, ok := strings.Cut(chain, "[`")
	if !ok {
		return ""
	}
	var literal string
	for _, by := range []string{"name", "label", "placeholderValue"} {
		if literal, ok = strings.CutPrefix(cond, by+` == "`); ok {
			break
		}
	}
	if !ok {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(literal); i++ {
		switch c := literal[i]; {
		case c == '\\' && i+1 < len(literal):
			i++
			b.WriteByte(literal[i])
		case c == '`' && i+1 < len(literal) && literal[i+1] == '`':
			i++
			b.WriteByte(c)
		case c == '"':
			if strings.HasPrefix(literal[i+1:], "`]") {
				return b.String()
			}
			return ""
		default:
			b.WriteByte(c)
		}
	}
	return ""
}

// appleHandle says whether n has an address of its own on a screen of Apple's: a name, a label, or, of a field, a placeholder; or words too long to be
// one, which are found by their kind and place.
func (t *Tree) appleHandle(n *Node) bool {
	a := t.apple[n.raw]
	return a.byName() != "" || a.byLabel() != "" || a.byPlaceholder() != "" || t.wordy(n)
}

// appleMint is n's address on a screen of Apple's; one with no Selector when it has none.
func (t *Tree) appleMint(n *Node) Address {
	a := t.apple[n.raw]
	numbered := func(selector string, yes func(appled) bool) Address {
		place, of := t.rankOf(n, yes)
		if of <= 1 || place == 0 {
			return Address{Selector: selector, Unique: true, Node: n}
		}
		return Address{Selector: selector + "[" + strconv.Itoa(place) + "]", Node: n, alike: of, like: func(i int) bool { return yes(t.apple[i]) }, self: n.raw}
	}
	switch {
	case a.byName() != "":
		place, of := t.rankOf(n, func(o appled) bool { return o.name == a.name })
		if of <= 1 || place == 0 {
			return Address{Selector: "accessibility-id=" + a.name, Unique: true, Node: n}
		}
		return Address{Selector: "classchain=**/*[`name == \"" + chainLiteral(a.name) + "\"`][" + strconv.Itoa(place) + "]", Node: n, alike: of,
			like: func(i int) bool { return t.apple[i].name == a.name }, self: n.raw}
	case a.byLabel() != "":
		return numbered("classchain=**/"+a.kind+"[`label == \""+chainLiteral(a.label)+"\"`]", func(o appled) bool { return o.kind == a.kind && o.label == a.label })
	case a.byPlaceholder() != "":
		return numbered("classchain=**/"+a.kind+"[`placeholderValue == \""+chainLiteral(a.placeholder)+"\"`]", func(o appled) bool {
			return o.kind == a.kind && o.placeholder == a.placeholder // a run's class chain finds a named one that says it too
		})
	case a.is(fieldKinds) || a.is(controlKinds) || t.wordy(n):
		if s := t.appleByKind(n); s != "" {
			_, of := t.rankOf(n, func(o appled) bool { return o.kind == a.kind })
			at := Address{Selector: s, Unique: of == 1, Node: n, alike: alike(of), like: func(i int) bool { return t.apple[i].kind == a.kind }, self: n.raw}
			if t.wordy(n) {
				return t.ofWordy(n, at)
			}
			return at
		}
	}
	return Address{Node: n}
}

// appleByKind is n's address by its kind and its place among that kind, "" when it has no place.
func (t *Tree) appleByKind(n *Node) string {
	a := t.apple[n.raw]
	place, _ := t.rankOf(n, func(o appled) bool { return o.kind == a.kind })
	if place == 0 || a.kind == "" {
		return ""
	}
	return "classchain=**/" + a.kind + "[" + strconv.Itoa(place) + "]"
}
