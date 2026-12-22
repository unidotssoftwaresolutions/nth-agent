package screen

import (
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

// ── A SCREEN OF AN iPhone OR AN iPad ─────────────────────────────────────────────────────────────────────────────────
//
// WebDriverAgent gives the same kind of tree in other words: an element's kind is one of Apple's own (XCUIElementTypeButton), its place is in
// points, and what it can do is a list of traits. ParseApple turns it into a Tree, whose rules are then every platform's:
//   - label is what an element is called; name is its identifier when somebody gave it one, and repeats the label when nobody did;
//   - value is what a field holds, where a slider stands, and "1" or "0" for a switch; of an empty field it repeats the placeholder;
//   - a password's value is dots, and so many of them as it has characters.
//
// WHAT IS NOT THE APP'S IS LEFT OUT, as Android leaves it out: the keyboard and what it covers, the status bar, and the scroll bars Apple
// draws for somebody who cannot see. Each is known by its kind and its place in the tree, never by its name, which is in the phone's language.

// apple begins the name of each of Apple's kinds.
const apple = "XCUIElementType"

// isApple says whether n is of one of these kinds of Apple's, exactly. No Android class has such a name.
func (n *Node) isApple(kinds ...string) bool {
	kind, ok := strings.CutPrefix(n.Class, apple)
	if !ok {
		return false
	}
	for _, k := range kinds {
		if kind == k {
			return true
		}
	}
	return false
}

// bars are drawn over what scrolls beside them, and take the touches that land on them.
var bars = []string{"NavigationBar", "TabBar", "Toolbar"}

// asks is whether n is one of iOS's own panels that ask something first: while it is there, nothing behind it can be touched.
func (n *Node) asks() bool { return n.isApple("Alert", "Sheet") }

// pressed is the kinds a person touches to make something happen, whatever their traits say.
var pressed = []string{"Button", "Link", "Icon", "MenuItem", "MenuButton", "PopUpButton", "Tab", "Switch", "Toggle", "CheckBox", "RadioButton", "Stepper"}

// ParseApple reads the XML WebDriverAgent gives of a screen. scale is how many pixels a point is. The first element is the app, and its box the
// whole screen's as it is turned now.
func ParseApple(text string, scale float64) (*Tree, error) {
	from := strings.Index(text, "<"+apple)
	if from < 0 {
		return nil, ErrNoTree
	}
	tree := &Tree{}
	var at *Node
	var keyboards []Box
	app, depth, skipped := "", 0, 0 // skipped is the depth of what is being left out, 0 when nothing is
	var open []int                  // the elements not yet closed, as places in tree.apple
	d := xml.NewDecoder(strings.NewReader(text[from:]))
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil, errors.New("the description of the screen stops before its end")
		}
		if err != nil {
			return nil, err
		}
		switch el := token.(type) {
		case xml.StartElement:
			depth++
			if depth > maxDepth || len(tree.apple) > maxNodes {
				return nil, errors.New("the screen holds more than this agent reads")
			}
			raw := rawApple(el)
			raw.parent = -1
			if len(open) > 0 {
				raw.parent = open[len(open)-1]
			}
			open = append(open, len(tree.apple))
			tree.apple = append(tree.apple, raw)
			if skipped > 0 {
				continue
			}
			n, size := readApple(el, scale)
			n.raw = open[len(open)-1]
			if at == nil {
				app = attr(el, "bundleId")
			}
			if n.isApple("Keyboard") {
				keyboards = append(keyboards, n.Box)
			}
			if n.isApple("Keyboard", "StatusBar") || n.scrollBar(at, size) {
				skipped = depth
				continue
			}
			n.Package = app
			n.Index, n.Parent = len(tree.Nodes), at
			if at != nil {
				at.Children = append(at.Children, n)
			}
			tree.Nodes = append(tree.Nodes, n)
			at = n
		case xml.EndElement:
			depth--
			if len(open) > 0 {
				tree.apple[open[len(open)-1]].end = len(tree.apple)
				open = open[:len(open)-1]
			}
			if skipped > 0 {
				if depth < skipped {
					skipped = 0
				}
				continue
			}
			if at != nil {
				at = at.Parent
			}
			if depth == 0 {
				if len(tree.Nodes) == 0 {
					return nil, ErrNoTree
				}
				tree.tidyApple(keyboards)
				return tree, nil
			}
		}
	}
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// readApple is one element, and the size it has in points.
func readApple(el xml.StartElement, scale float64) (n *Node, size [2]float64) {
	n = &Node{Class: el.Name.Local, Enabled: true}
	var label, name, value string
	var place [4]float64 // left, top, width, height
	traits := map[string]bool{}
	for _, a := range el.Attr {
		number := func() float64 { f, _ := strconv.ParseFloat(a.Value, 64); return f }
		switch a.Name.Local {
		case "type":
			if strings.HasPrefix(a.Value, apple) {
				n.Class = a.Value
			}
		case "label":
			label = a.Value
		case "name":
			name = a.Value
		case "value":
			value = a.Value
		case "placeholderValue":
			n.Hint = a.Value
		case "enabled":
			n.Enabled = strings.EqualFold(a.Value, "true")
		case "focused": // where the keyboard types; the agent's own helper says it (internal/simhelper/WebDriverAgent/CHANGES.md)
			n.Focused = strings.EqualFold(a.Value, "true")
		case "x":
			place[0] = number()
		case "y":
			place[1] = number()
		case "width":
			place[2] = number()
		case "height":
			place[3] = number()
		case "traits":
			for t := range strings.SplitSeq(a.Value, ",") {
				traits[strings.TrimSpace(t)] = true
			}
		}
	}
	px := func(points float64) int {
		const far = 1 << 20 // a place nobody can look at; a number that is none is one too
		if v := math.Round(points * scale); v > -far && v < far {
			return int(v)
		}
		return 0
	}
	n.Box = Box{px(place[0]), px(place[1]), px(place[0] + place[2]), px(place[1] + place[3])}
	if name != label {
		n.ResourceID = name
	}
	n.Password = n.isApple("SecureTextField")
	n.Over = n.isApple(bars...) || n.asks()
	n.Chosen = traits["Selected"]
	n.Scrollable = n.isApple("ScrollView", "Table", "CollectionView")
	n.Clickable = n.isApple(pressed...) || traits["Button"] || traits["Link"] || (n.isApple("Cell") && !traits["Header"])
	switch {
	case n.Editable():
		n.Desc = label
		if value != n.Hint {
			n.Text = value
		}
	case n.isApple("Switch", "Toggle", "CheckBox", "RadioButton"):
		n.Desc, n.Checkable, n.Checked = label, true, value == "1"
	case n.Slider() || n.isApple("PickerWheel"):
		n.Desc, n.Text = label, value
	case n.isApple("StaticText"):
		if n.Text = label; label == "" {
			n.Text = value
		}
	case !n.isApple("Application", "Window", "NavigationBar"): // whose names are their title's, which is an element of its own
		n.Desc = label
	}
	return n, [2]float64{place[2], place[3]}
}

// tidyApple is what can be said only once the whole tree is read. An element nobody can see or touch loses its box, and so is not told.
//
// A LIST SHOWS ONLY WHAT IS WITHIN IT. Apple gives an element that was scrolled past the list's edge the place it would have, where something
// else is drawn; so its box is cut to the lists it is in, as Android's already is. One that is wholly outside them loses its box.
func (t *Tree) tidyApple(keyboards []Box) {
	whole := t.Nodes[0].Box
	for _, n := range t.Nodes[1:] {
		for in := n.Parent; in != nil; in = in.Parent {
			if in.Scrollable && !in.Box.Empty() {
				if n.Box = n.Box.Within(in.Box); n.Box.Empty() {
					n.Box = Box{}
				}
			}
		}
	}
	for _, k := range keyboards {
		if k.Width() >= whole.Width()*9/10 { // one that floats covers itself alone; this one has keys of its own below it
			k = Box{whole.X1 - whole.X2, k.Y1, 2 * whole.X2, 2 * whole.Y2}
		}
		for _, n := range t.Nodes {
			if k.Encloses(n.Box) {
				n.Box = Box{}
			}
		}
	}
	for _, n := range t.Nodes {
		n.Clickable = n.Clickable && !n.onlyHolds()
		for i, in := range n.Children { // Apple names some buttons twice, at one place
			for _, before := range n.Children[:i] {
				if in.Clickable && in.Box == before.Box && in.identity() == before.identity() {
					in.Box = Box{}
				}
			}
		}
	}
}

// scrollBar: Apple gives each list two bars of 30 points, drawn or not, for somebody who moves it by voice.
func (n *Node) scrollBar(in *Node, size [2]float64) bool {
	return in != nil && in.Scrollable && n.isApple("Other") && n.Desc != "" && (size[0] == 30 || size[1] == 30)
}

// onlyHolds says whether n is a row that only holds controls: a touch on it does what one of them does, and it has no words of its own.
func (n *Node) onlyHolds() bool {
	if !n.isApple("Cell") || n.OwnName() != "" {
		return false
	}
	controls, words := 0, 0
	var walk func(of *Node)
	walk = func(of *Node) {
		for _, in := range of.Children {
			switch {
			case in.Clickable || in.Editable() || in.Control():
				controls++
				continue
			case in.OwnName() != "":
				words++
			}
			walk(in)
		}
	}
	walk(n)
	return controls > 0 && words == 0
}
