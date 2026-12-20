// Package screen reads a phone's screen as its accessibility tree describes it (tree.go: Android; apple.go: iOS), for `nth-agent mcp`: what is on it, in the
// few words an AI tool needs (list.go); whether an element named a moment ago is still there (same.go); and the address
// NthCase's Recorder would give it (address.go). It talks to no phone.
package screen

import (
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Box is a rectangle in the phone's own pixels: left, top, right, bottom.
type Box struct{ X1, Y1, X2, Y2 int }

// Width, Height and Area of the box; Empty is a box with nothing in it.
func (b Box) Width() int  { return b.X2 - b.X1 }
func (b Box) Height() int { return b.Y2 - b.Y1 }
func (b Box) Area() int   { return b.Width() * b.Height() }
func (b Box) Empty() bool { return b.X2 <= b.X1 || b.Y2 <= b.Y1 }

// Center is the point a tap on the box goes to.
func (b Box) Center() (x, y int) { return b.X1 + b.Width()/2, b.Y1 + b.Height()/2 }

// Holds says whether the point is in the box, its edges included, as the Recorder reads it.
func (b Box) Holds(x, y int) bool { return x >= b.X1 && x <= b.X2 && y >= b.Y1 && y <= b.Y2 }

// Encloses says whether in lies wholly inside b.
func (b Box) Encloses(in Box) bool {
	return in.X1 >= b.X1 && in.Y1 >= b.Y1 && in.X2 <= b.X2 && in.Y2 <= b.Y2
}

// Within is the part of b inside of.
func (b Box) Within(of Box) Box {
	return Box{max(b.X1, of.X1), max(b.Y1, of.Y1), min(b.X2, of.X2), min(b.Y2, of.Y2)}
}

// String is the box as Android writes it, and as the Recorder keeps it: [left,top][right,bottom].
func (b Box) String() string {
	return "[" + strconv.Itoa(b.X1) + "," + strconv.Itoa(b.Y1) + "][" + strconv.Itoa(b.X2) + "," + strconv.Itoa(b.Y2) + "]"
}

// Node is one element of the tree.
type Node struct {
	// Index is its place in document order, the order UiSelector's instance() counts in.
	Index                                          int
	Class, ResourceID, Desc, Text, Package         string
	Hint                                           string // a field's own words for what goes into it, where Android says them (16 does)
	Clickable, LongClickable, Checkable, Checked   bool
	Enabled, Focused, Scrollable, Password, Chosen bool
	// Over is a bar a platform draws over the content beside it, which takes every touch on it: what lies under it cannot be touched there.
	Over     bool
	Box      Box
	Parent   *Node
	Children []*Node

	raw int // of a screen of Apple's: its place among every element the screen was described with (Tree.apple)
}

// Tree is one screen: every element, in document order.
type Tree struct {
	Nodes    []*Node
	Rotation int // quarter turns, as the phone said it

	// apple is every element of a screen of Apple's as it was described, in document order, those this package leaves out included (the
	// keyboard, the status bar): what an address of Apple's form counts among (appleaddress.go). nil for Android's.
	apple []appled
}

// Bounds on what one screen may hold: a deeper or a larger tree is not read. A busy screen is a few hundred elements, thirty deep.
const (
	maxNodes = 20000
	maxDepth = 400
)

// ErrNoTree is an answer with no screen in it.
var ErrNoTree = errors.New("the phone gave no description of its screen")

var bounds = regexp.MustCompile(`^\[(-?\d{1,7}),(-?\d{1,7})\]\[(-?\d{1,7}),(-?\d{1,7})\]$`)

// Parse reads the XML `uiautomator dump` writes. Whatever stands before or after it is skipped: uiautomator prints a line of its own.
// An element is known by its class attribute, not by its tag.
func Parse(text string) (*Tree, error) {
	from := strings.Index(text, "<hierarchy")
	if from < 0 {
		return nil, ErrNoTree
	}
	tree := &Tree{}
	var at *Node
	depth := 0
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
			if depth > maxDepth || len(tree.Nodes) > maxNodes {
				return nil, errors.New("the screen holds more than this agent reads")
			}
			if el.Name.Local == "hierarchy" {
				for _, a := range el.Attr {
					if a.Name.Local == "rotation" {
						tree.Rotation, _ = strconv.Atoi(a.Value)
					}
				}
				continue
			}
			n := read(el)
			n.Index, n.Parent = len(tree.Nodes), at
			if at != nil {
				at.Children = append(at.Children, n)
			}
			tree.Nodes = append(tree.Nodes, n)
			at = n
		case xml.EndElement:
			depth--
			if el.Name.Local == "hierarchy" {
				if len(tree.Nodes) == 0 {
					return nil, ErrNoTree
				}
				return tree, nil
			}
			if at != nil {
				at = at.Parent
			}
		}
	}
}

func read(el xml.StartElement) *Node {
	n := &Node{Class: el.Name.Local, Enabled: true}
	for _, a := range el.Attr {
		v, yes := a.Value, strings.EqualFold(a.Value, "true")
		switch a.Name.Local {
		case "class":
			if v != "" {
				n.Class = v
			}
		case "resource-id":
			n.ResourceID = v
		case "content-desc":
			n.Desc = v
		case "text":
			n.Text = v
		case "hint":
			n.Hint = v
		case "package":
			n.Package = v
		case "clickable":
			n.Clickable = yes
		case "long-clickable":
			n.LongClickable = yes
		case "checkable":
			n.Checkable = yes
		case "checked":
			n.Checked = yes
		case "enabled":
			n.Enabled = yes
		case "focused":
			n.Focused = yes
		case "scrollable":
			n.Scrollable = yes
		case "password":
			n.Password = yes
		case "selected":
			n.Chosen = yes
		case "bounds":
			if m := bounds.FindStringSubmatch(v); m != nil {
				var c [4]int
				for i := range c {
					c[i], _ = strconv.Atoi(m[i+1])
				}
				n.Box = Box{c[0], c[1], c[2], c[3]}
			}
		}
	}
	if n.Editable() {
		if n.Text == n.Hint {
			n.Text = "" // an empty field shows its hint, and Android gives that as its text
		}
		if n.Desc == n.Text {
			n.Desc = "" // an app that describes a field by what is in it: typed words, not a name
		}
	}
	return n
}

// Package is the app whose screen this is: the one its first element belongs to.
func (t *Tree) Package() string {
	for _, n := range t.Nodes {
		if n.Package != "" {
			return n.Package
		}
	}
	return ""
}

// Editable says whether a person can type into n. Its text is then what was typed, never its name.
func (n *Node) Editable() bool {
	class := strings.ToLower(strings.TrimSpace(n.Class))
	return strings.HasSuffix(class, "edittext") || strings.Contains(class, "autocomplete") || n.Password ||
		n.isApple("TextField", "SecureTextField", "SearchField", "TextView")
}

// Changes says whether n's text is its value and not its name: what was typed into a field, where a slider stands, whether a switch
// is on, what a dropdown has chosen. It is another text once a person has used n, so it is never n's address.
func (n *Node) Changes() bool {
	return n.Editable() || n.Slider() || n.classHas("Switch", "ToggleButton", "Spinner") || n.isApple("Toggle", "PickerWheel")
}

// Scrolls says whether n is a list or a page that moves: marked so, or of a class that moves whatever it holds.
func (n *Node) Scrolls() bool {
	return n.Scrollable || n.classHas("ScrollView", "RecyclerView", "ListView", "GridView", "ViewPager") || n.isApple("Table", "CollectionView")
}

func (n *Node) classHas(words ...string) bool {
	class := strings.ToLower(n.Class)
	for _, w := range words {
		if strings.Contains(class, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// WebPage says whether n is a web page an app shows inside itself: Android gives all of them one class, whoever made the page.
func (n *Node) WebPage() bool { return n.classHas("WebView") }

// InWebPage says whether n is a web page or stands in one.
func (n *Node) InWebPage() bool {
	for ; n != nil; n = n.Parent {
		if n.WebPage() {
			return true
		}
	}
	return false
}

// TouchesWebPage says whether a touch at the point, kept as one on n, goes into a web page: n is in one, or is only what stands around one that
// is under the point.
func (t *Tree) TouchesWebPage(n *Node, x, y int) bool {
	if n.InWebPage() {
		return true
	}
	for _, page := range t.Nodes {
		if page.WebPage() && page.Box.Holds(x, y) && (n == nil || page.family()[n]) {
			return true
		}
	}
	return false
}

// Slider is a control whose text is its value, which changes as it moves.
func (n *Node) Slider() bool { return n.classHas("SeekBar", "Slider", "RatingBar") }

// Control is a widget whose class alone says what it is, whether or not it is marked clickable.
func (n *Node) Control() bool {
	return n.classHas("SeekBar", "Switch", "CheckBox", "RadioButton", "RatingBar", "ToggleButton", "Spinner", "EditText") ||
		n.isApple("Toggle", "PickerWheel", "TextField", "SecureTextField", "SearchField", "TextView")
}

// Fields is every field a person types into.
func (t *Tree) Fields() []*Node {
	var out []*Node
	for _, n := range t.Nodes {
		if n.Editable() {
			out = append(out, n)
		}
	}
	return out
}
