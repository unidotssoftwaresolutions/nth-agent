package screen

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// ── WHAT AN AI TOOL IS TOLD OF A SCREEN ──────────────────────────────────────────────────────────────────────────────
//
// The tree a phone gives for one busy screen is some 70 KB of XML. An AI tool that acts needs a line for each thing a person
// could touch, and the words on the screen. So:
//   - an element a person can act on is a line with an id; its name is its own, then the words inside it, each once;
//   - words nobody can act on are a line without an id;
//   - what is neither (a container, a picture with no name) is not said;
//   - words that only repeat the name of the control beside them are not said twice;
//   - a field says what is in it, except a password field, which says only whether it is empty;
//   - every place is in the pixels of the picture `screen` sends (Scale), so one set of numbers serves both.

// Item is one line of the list.
type Item struct {
	Node *Node
	ID   string // "" for words nobody can act on
	Role string
	Name string
	Box  Box // in the picture's pixels
}

// List is a screen as it was told, and the ids it was told with.
type List struct {
	Tree  *Tree
	Scale Scale
	Items []Item
	byID  map[string]*Node
}

// PictureLong is the longer side of the picture `screen` sends, in pixels. Larger costs an AI tool tokens and shows it nothing
// the elements do not say; smaller, and a label on a phone can no longer be read.
const PictureLong = 1024

// Scale turns the phone's pixels into the picture's, and back.
type Scale struct {
	Width, Height      int // the phone's screen, as it is turned now
	PictureW, PictureH int
}

// ScaleOf is the Scale of a screen that size. A screen no longer than PictureLong is not scaled.
func ScaleOf(width, height int) Scale {
	s := Scale{width, height, width, height}
	if long := max(width, height); long > PictureLong {
		s.PictureW = max(1, int(math.Round(float64(width)*PictureLong/float64(long))))
		s.PictureH = max(1, int(math.Round(float64(height)*PictureLong/float64(long))))
	}
	return s
}

// ToPicture is a box of the phone's in the picture.
func (s Scale) ToPicture(b Box) Box {
	if s.Width == 0 || s.Height == 0 {
		return b
	}
	x := func(v int) int { return int(math.Round(float64(v) * float64(s.PictureW) / float64(s.Width))) }
	y := func(v int) int { return int(math.Round(float64(v) * float64(s.PictureH) / float64(s.Height))) }
	return Box{x(b.X1), y(b.Y1), x(b.X2), y(b.Y2)}
}

// ToPhone is a point of the picture's on the phone; ok is false for a point outside the picture.
func (s Scale) ToPhone(x, y float64) (px, py int, ok bool) {
	if x < 0 || y < 0 || x >= float64(s.PictureW) || y >= float64(s.PictureH) {
		return 0, 0, false
	}
	return int(x * float64(s.Width) / float64(s.PictureW)), int(y * float64(s.Height) / float64(s.PictureH)), true
}

// Bounds on one list: the longest name, and the most lines.
const (
	nameLong  = 100
	listLines = 150
	mergeMost = 8 // a control that holds more words than this is a region, and its words are lines of their own
)

func (n *Node) actionable() bool {
	return n.Clickable || n.LongClickable || n.Checkable || n.Editable() || n.Control() || n.Slider()
}

// Describe is the list of what is on t, its ids beginning with letter. mask takes out of a text what must not be told.
func (t *Tree) Describe(scale Scale, letter string, mask func(string) string) *List {
	if mask == nil {
		mask = func(s string) string { return s }
	}
	l := &List{Tree: t, Scale: scale, byID: map[string]*Node{}}
	whole := Box{0, 0, scale.Width, scale.Height}
	shown := func(n *Node) bool {
		return !n.Box.Empty() && (scale.Width == 0 || !n.Box.Within(whole).Empty())
	}
	told := map[*Node]bool{} // words already said as part of a control's name
	number := 0
	var walk func(n *Node)
	walk = func(n *Node) {
		if shown(n) && !told[n] {
			item := Item{Node: n, Box: scale.ToPicture(n.Box.Within(whole))}
			switch {
			case n.Scrollable && !n.Editable(): // a list whose contents all fit scrolls nowhere, and says so
				item.Role, item.Name = n.role(), n.OwnName()
			case n.actionable():
				item.Role = n.role()
				item.Name = n.nameWith(told, shown)
			case n.OwnName() != "":
				item.Role, item.Name = "text", n.OwnName()
			}
			if item.Role != "" {
				if item.Role != "text" {
					number++
					item.ID = fmt.Sprintf("%s%d", letter, number)
					l.byID[item.ID] = n
					if Readable(item.Name) == "" && !blank(n.ResourceID) {
						item.Name = "#" + n.ResourceID[strings.LastIndex(n.ResourceID, "/")+1:]
					}
				}
				if item.Name = clip(Readable(mask(item.Name)), nameLong); item.Name != "" || item.ID != "" {
					l.Items = append(l.Items, item)
				}
			}
		}
		for _, in := range n.Children {
			walk(in)
		}
	}
	for _, n := range t.Nodes {
		if n.Parent == nil {
			walk(n)
		}
	}
	l.dropRepeats()
	return l
}

// nameWith is a control's own name, then the words inside it that belong to no control of their own. The words it takes are
// marked as told. A control that holds a great many is a region: it takes none.
func (n *Node) nameWith(told map[*Node]bool, shown func(*Node) bool) string {
	var words []*Node
	var inside func(of *Node)
	inside = func(of *Node) {
		for _, in := range of.Children {
			if in.actionable() || in.Scrolls() {
				continue
			}
			if in.OwnName() != "" && shown(in) {
				words = append(words, in)
			}
			inside(in)
		}
	}
	inside(n)
	name := n.OwnName()
	if len(words) > mergeMost {
		return name
	}
	said := map[string]bool{strings.ToLower(name): true}
	parts := []string{}
	if name != "" {
		parts = append(parts, name)
	}
	for _, in := range words {
		told[in] = true
		w := in.OwnName()
		if said[strings.ToLower(w)] || strings.Contains(strings.ToLower(name), strings.ToLower(w)) {
			continue
		}
		said[strings.ToLower(w)] = true
		parts = append(parts, w)
	}
	return strings.Join(parts, " · ")
}

// dropRepeats takes out words that only say again the name of a control on the same line of the screen.
func (l *List) dropRepeats() {
	kept := l.Items[:0:0]
	for _, item := range l.Items {
		repeat := false
		if item.ID == "" {
			for _, other := range l.Items {
				if other.ID != "" && strings.EqualFold(other.Name, item.Name) && other.Box.Y1 < item.Box.Y2 && item.Box.Y1 < other.Box.Y2 {
					repeat = true
					break
				}
			}
		}
		if !repeat {
			kept = append(kept, item)
		}
	}
	l.Items = kept
}

func (n *Node) role() string {
	switch {
	case n.Password:
		return "password field"
	case n.Editable():
		return "field"
	case n.classHas("CheckBox"):
		return "checkbox"
	case n.classHas("Switch", "ToggleButton") || n.isApple("Toggle"):
		return "switch"
	case n.classHas("RadioButton"):
		return "radio"
	case n.Slider():
		return "slider"
	case n.classHas("Spinner"):
		return "dropdown"
	case n.isApple("PickerWheel"):
		return "picker"
	case n.isApple("Link"):
		return "link"
	case n.isApple("Icon"):
		return "icon"
	case n.Scrolls():
		if n.classHas("Horizontal") {
			return "sideways list"
		}
		return "list"
	case n.classHas("Button"):
		return "button"
	}
	return "item"
}

// state is what is worth knowing of n beyond its name.
func (n *Node) state() string {
	var s []string
	if n.Checked {
		s = append(s, "on")
	} else if n.classHas("CheckBox", "Switch", "ToggleButton") || n.isApple("Toggle") {
		s = append(s, "off")
	}
	if n.Chosen {
		s = append(s, "selected")
	}
	if n.Focused && n.Editable() {
		s = append(s, "focused")
	}
	if !n.Enabled {
		s = append(s, "disabled")
	}
	return strings.Join(s, " ")
}

// Line is the item as it is told: its id, role, name, state, and where it is.
func (i Item) Line(mask func(string) string) string {
	var b strings.Builder
	if i.ID != "" {
		b.WriteString(i.ID + " " + i.Role + " ")
	}
	if i.Name != "" {
		b.WriteString(Quoted(i.Name, nameLong) + " ")
	}
	if i.Node.Editable() {
		if v := i.Node.Contents(mask); v != "" {
			b.WriteString(v + " ")
		}
	}
	if s := i.Node.state(); s != "" {
		b.WriteString(s + " ")
	}
	fmt.Fprintf(&b, "%d,%d,%d,%d", i.Box.X1, i.Box.Y1, i.Box.X2, i.Box.Y2)
	return b.String()
}

// LineOf is the line that tells of n, under another id: its own, or that of the control whose name says n's words too.
func (l *List) LineOf(n *Node, id string, mask func(string) string) string {
	item := Item{Node: n, Role: "text", Name: clip(Readable(masked(n.OwnName(), mask)), nameLong), Box: l.Scale.ToPicture(n.Box)}
	for p := n; p != nil; p = p.Parent {
		if i := slices.IndexFunc(l.Items, func(i Item) bool { return i.Node == p }); i >= 0 && (p == n || !p.Scrolls()) {
			item = l.Items[i]
			break
		}
	}
	item.ID = id
	return item.Line(mask)
}

// Contents is what a field holds, in the words of the list. A password's is never said. An iPhone gives it as dots, one for each character, and
// is told as four whatever it holds: how long it is stays untold too.
func (n *Node) Contents(mask func(string) string) string {
	switch {
	case n.Text == "":
		return "empty"
	case n.isApple("SecureTextField"):
		return `= "••••"`
	case n.Password:
		return "filled"
	}
	text := n.Text
	if mask != nil {
		text = mask(text)
	}
	return "= " + Quoted(text, nameLong)
}

// Text is the whole list, one line an element. find keeps only the lines that hold it, whatever their case.
func (l *List) Text(find string, mask func(string) string) string {
	var lines []string
	left := 0
	for _, item := range l.Items {
		line := item.Line(mask)
		if find != "" && !item.holds(find, line, mask) {
			continue
		}
		if len(lines) == listLines {
			left++
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		if find != "" {
			return fmt.Sprintf("Nothing on this screen holds %q.", masked(clip(find, nameLong), mask))
		}
		return "The screen names nothing that can be touched or read. Call screen to see it, and tap by x and y."
	}
	if left > 0 {
		lines = append(lines, fmt.Sprintf("… and %d more. Pass find to see only the lines that hold a word.", left))
	}
	return strings.Join(lines, "\n")
}

// holds says whether find is in the item's line or in the text the line was made from, whatever its case.
func (i Item) holds(find, line string, mask func(string) string) bool {
	texts := []string{line, i.Name, masked(i.Node.OwnName(), mask)}
	if i.Node.Editable() && !i.Node.Password {
		texts = append(texts, masked(i.Node.Text, mask))
	}
	return slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(strings.ToLower(text), strings.ToLower(find)) })
}

// Find is the element an id names, or nil.
func (l *List) Find(id string) *Node { return l.byID[id] }

// Name is what an answer calls n: its name in quotes and its role, or its role alone.
func (l *List) Name(n *Node) string {
	for _, item := range l.Items {
		if item.Node == n {
			role := item.Role
			switch {
			case item.Name == "" && role == "text":
				return "the screen"
			case item.Name == "":
				return "a " + role
			case role == "item" || role == "text":
				return Quoted(item.Name, 60)
			}
			return Quoted(item.Name, 60) + " " + role
		}
	}
	return ""
}

// At is the item under a point of the phone's: the smallest one that can be acted on, else the smallest with words.
func (l *List) At(x, y int) *Node {
	var best, words *Node
	for _, item := range l.Items {
		n := item.Node
		if !n.Box.Holds(x, y) {
			continue
		}
		at := &best
		if item.ID == "" {
			at = &words
		}
		if *at == nil || n.Box.Area() < (*at).Box.Area() {
			*at = n
		}
	}
	if best != nil && !best.Scrolls() {
		return best
	}
	if words != nil {
		return words
	}
	return best
}

func masked(s string, mask func(string) string) string {
	if mask == nil {
		return s
	}
	return mask(s)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func clip(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:most-1])) + "…"
}
