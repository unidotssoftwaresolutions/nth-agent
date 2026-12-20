package screen

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ── A BUTTON BY ITS ROW ──────────────────────────────────────────────────────────────────────────────────────────────
//
// The live run of 2026-12-20: the person tapped the Add of Tray 22, and the test kept classchain=**/*[`name == "Add"`][3], the third Add on
// the screen. NthCase's run scrolled the list to another place, where the third Add was Tray 25's, and the check failed as it should. An
// element named like others is now found by the text of the nearest container around it that no other element shows: Tray 22's Add as Tray
// 22's, wherever the list stands. Each address here is read back by an XPath reader of this file's own, over the screen as it was described.

// listAt is the design's list page with every tray's number moved by: the list scrolled that many rows further down.
func listAt(t *testing.T, by int) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ios-shop", "page-6.xml"))
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`Tray (\d+)`).ReplaceAllStringFunc(string(b), func(s string) string {
		n, _ := strconv.Atoi(strings.TrimPrefix(s, "Tray "))
		return "Tray " + strconv.Itoa(n+by)
	})
}

func appleTree(t *testing.T, page string) *Tree {
	t.Helper()
	tree, err := ParseApple(page, 1)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// ── A READER OF ITS OWN ──────────────────────────────────────────────────────────────────────────────────────────────

// xnode is an element of a description, as XML gives it.
type xnode struct {
	tag    string
	attr   map[string]string
	parent *xnode
	kids   []*xnode
}

// described is every element of a description, in document order.
func described(t *testing.T, page string) []*xnode {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(page))
	var all []*xnode
	var at *xnode
	for {
		token, err := d.Token()
		if err == io.EOF {
			return all
		}
		if err != nil {
			t.Fatal(err)
		}
		switch el := token.(type) {
		case xml.StartElement:
			n := &xnode{tag: el.Name.Local, attr: map[string]string{}, parent: at}
			for _, a := range el.Attr {
				n.attr[a.Name.Local] = a.Value
			}
			if at != nil {
				at.kids = append(at.kids, n)
			}
			all = append(all, n)
			at = n
		case xml.EndElement:
			at = at.parent
		}
	}
}

func (n *xnode) within() []*xnode {
	var in []*xnode
	for _, k := range n.kids {
		in = append(in, k)
		in = append(in, k.within()...)
	}
	return in
}

var (
	byText   = regexp.MustCompile(`^xpath=//\*\[@([\w-]+)=(?:"([^"]*)"|'([^']*)')\]((?:/\.\.)*)//(\*|[\w.]+)(?:\[@([\w-]+)=(?:"([^"]*)"|'([^']*)')\])?$`)
	byParent = regexp.MustCompile(`^uiautomator=new UiSelector\(\)\.(text|description)\("((?:\\.|[^"\\])*)"\)\.fromParent\(new UiSelector\(\)\.(\w+)\("((?:\\.|[^"\\])*)"\)\)$`)
	byPlace  = regexp.MustCompile("^classchain=\\*\\*/\\*\\[`name == \"([^\"]*)\"`\\]\\[(\\d+)\\]$")
)

// findAll is what an address finds on a described screen, in document order.
func findAll(t *testing.T, selector string, all []*xnode) []*xnode {
	t.Helper()
	var found []*xnode
	if m := byText.FindStringSubmatch(selector); m != nil {
		text, ups := m[2]+m[3], strings.Count(m[4], "/..")
		for _, n := range all {
			if n.attr[m[1]] != text {
				continue
			}
			for range ups {
				n = n.parent
			}
			for _, in := range n.within() {
				if (m[5] == "*" || in.tag == m[5]) && (m[6] == "" || in.attr[m[6]] == m[7]+m[8]) && !contains(found, in) {
					found = append(found, in)
				}
			}
		}
		return found
	}
	if m := byParent.FindStringSubmatch(selector); m != nil {
		attr := map[string]string{"text": "text", "description": "content-desc", "resourceId": "resource-id", "className": "class"}
		unquote := func(s string) string { return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s) }
		for _, n := range all {
			if n.attr[attr[m[1]]] != unquote(m[2]) || n.parent == nil {
				continue
			}
			for _, in := range n.parent.within() {
				if in.attr[attr[m[3]]] == unquote(m[4]) && !contains(found, in) {
					found = append(found, in)
				}
			}
		}
		return found
	}
	if m := byPlace.FindStringSubmatch(selector); m != nil { // the old address: the Nth element of that name that has a size
		want, _ := strconv.Atoi(m[2])
		for _, n := range all {
			if n.attr["name"] == m[1] && n.attr["width"] != "0" && n.attr["height"] != "0" {
				if want--; want == 0 {
					return []*xnode{n}
				}
			}
		}
		return nil
	}
	t.Fatalf("no reader here for %s", selector)
	return nil
}

func contains(of []*xnode, n *xnode) bool {
	for _, o := range of {
		if o == n {
			return true
		}
	}
	return false
}

// trayOf is the tray whose row an element stands in, "" when none.
func trayOf(n *xnode) string {
	for _, k := range n.parent.kids {
		if strings.HasPrefix(k.attr["label"], "Tray ") {
			return k.attr["label"]
		}
	}
	return ""
}

// ── iOS ──────────────────────────────────────────────────────────────────────────────────────────────────────────────

// THE ADD OF EACH TRAY, on every page of the list from Tray 1 to Tray 50, is found by an address that finds that tray's Add, and only it, on
// every page of the list that shows the tray, and nothing on every page that does not.
func TestEachTraysAddIsFoundAsItsOwnOnEveryPageOfTheList(t *testing.T) {
	var pages []string
	var read [][]*xnode
	for by := -10; by <= 27; by++ { // page-6 shows Trays 11 to 23
		pages = append(pages, listAt(t, by))
		read = append(read, described(t, pages[len(pages)-1]))
	}
	shows := func(page []*xnode, tray string) bool {
		for _, n := range page {
			if n.attr["label"] == tray {
				return true
			}
		}
		return false
	}
	addresses := 0
	for p, page := range pages {
		tree := appleTree(t, page)
		for _, n := range tree.Nodes {
			if n.Desc != "Add" || n.Box.Empty() {
				continue
			}
			x, y := n.Box.Center()
			a := tree.AddressOf(n, x, y)
			tray := ""
			for _, k := range n.Parent.Children {
				if strings.HasPrefix(k.Text, "Tray ") {
					tray = k.Text
				}
			}
			want := `xpath=//*[@label="` + tray + `"]/..//*[@name="Add"]`
			if a.Selector != want || !a.Unique || a.ByPlace || a.Anchor != tray || a.AnchorSelector != "accessibility-id="+tray || a.Node != n {
				t.Fatalf("page %d, %s's Add: %+v", p, tray, a)
			}
			addresses++
			for q, other := range read {
				found := findAll(t, a.Selector, other)
				switch {
				case shows(other, tray) && (len(found) != 1 || found[0].attr["name"] != "Add" || trayOf(found[0]) != tray):
					t.Errorf("%s on page %d finds %d elements", a.Selector, q, len(found))
				case !shows(other, tray) && len(found) != 0:
					t.Errorf("%s on page %d, which does not show %s, finds %s's Add", a.Selector, q, tray, trayOf(found[0]))
				}
			}
		}
	}
	if addresses < 38*10 {
		t.Fatalf("%d addresses", addresses)
	}
}

// THE LIVE RUN'S TWO PLACES. On the person's page the third Add was Tray 22's; on the run's, after two scrolls that stopped further down,
// Tray 25's. The old address tapped Tray 25's there. The new one finds Tray 22's where the page shows it, and nothing where it does not.
func TestTheLiveRunsTapFindsTray22sAddOrNothing(t *testing.T) {
	person := listAt(t, 9) // Trays 20 to 32: the third Add with a size is Tray 22's
	tree := appleTree(t, person)
	var add *Node
	for _, n := range tree.Nodes {
		if n.Desc == "Add" && n.Parent != nil && n.Parent.Children[0].Text == "Tray 22" {
			add = n
		}
	}
	if add == nil {
		t.Fatal("no Add of Tray 22")
	}
	was := tree.appleMint(add)
	if was.Selector != "classchain=**/*[`name == \"Add\"`][3]" {
		t.Fatalf("the old address is %q", was.Selector)
	}
	x, y := add.Box.Center()
	now := tree.AddressOf(add, x, y)
	if now.Selector != `xpath=//*[@label="Tray 22"]/..//*[@name="Add"]` || now.AnchorSelector != "accessibility-id=Tray 22" {
		t.Fatalf("the new address is %+v", now)
	}

	run := described(t, listAt(t, 12)) // Trays 23 to 35, as the run's page
	if old := findAll(t, was.Selector, run); len(old) != 1 || trayOf(old[0]) != "Tray 25" {
		t.Fatalf("the old address on the run's page: %d elements", len(old))
	}
	if found := findAll(t, now.Selector, run); len(found) != 0 {
		t.Errorf("on the run's page the new address finds %s's Add", trayOf(found[0]))
	}
	for _, by := range []int{0, 3, 9, 11} { // pages that show Tray 22, each at another place among the Adds
		page := described(t, listAt(t, by))
		if found := findAll(t, now.Selector, page); len(found) != 1 || trayOf(found[0]) != "Tray 22" {
			t.Errorf("the list moved by %d: %d elements", by, len(found))
		}
	}
}

// AN ELEMENT WITH NO TEXT NEAR IT THAT NO OTHER SHOWS keeps its place among the others, and says so. So does one whose only such text is
// beyond the list it stands in: what the screen shows around a list names no one row of it.
func TestAnElementWithNoTextOfItsOwnNearItKeepsItsPlace(t *testing.T) {
	row := func(y int, text string) string {
		at := func(x, w int) string {
			return ` x="` + strconv.Itoa(x) + `" y="` + strconv.Itoa(y) + `" width="` + strconv.Itoa(w) + `" height="40"`
		}
		return kind("Cell", at(0, 400), kind("Other", at(0, 400), kind("StaticText", `name="`+text+`" label="`+text+`"`+at(10, 100), "")+
			kind("Button", `name="Add" label="Add" traits="Button"`+at(300, 80), "")))
	}
	for _, c := range []struct{ what, inside string }{
		{"two rows that say the same", kind("Table", `name="list" x="0" y="0" width="400" height="200"`, row(0, "Tray")+row(50, "Tray"))},
		{"a heading above the list alone", kind("StaticText", `name="Trays" label="Trays" x="0" y="0" width="400" height="40"`, "") +
			kind("Table", `name="list" x="0" y="50" width="400" height="200"`, row(50, "Tray")+row(100, "Tray"))},
	} {
		tree := appleScreen(t, c.inside)
		var second *Node
		for _, n := range tree.Nodes {
			if n.Desc == "Add" {
				second = n
			}
		}
		x, y := second.Box.Center()
		a := tree.AddressOf(second, x, y)
		if a.Selector != "classchain=**/*[`name == \"Add\"`][2]" || a.Unique || !a.ByPlace || a.Anchor != "" {
			t.Errorf("%s: %+v", c.what, a)
		}
	}
	// One Add alone is found by its name, as before: nothing to tell it from.
	tree := appleScreen(t, kind("Button", `name="Add" label="Add" traits="Button" x="0" y="0" width="80" height="40"`, ""))
	if a := tree.AddressAt(40, 40); a.Selector != "accessibility-id=Add" || !a.Unique || a.ByPlace {
		t.Errorf("one Add: %+v", a)
	}
}

// A field in a row, typed into, is found by its row's text too; and a text that is a field's, a control's or a value names no row.
func TestAFieldInARowIsFoundByItsRow(t *testing.T) {
	row := func(y int, text string) string {
		at := func(x, w int) string {
			return ` x="` + strconv.Itoa(x) + `" y="` + strconv.Itoa(y) + `" width="` + strconv.Itoa(w) + `" height="40"`
		}
		return kind("Cell", at(0, 400), kind("Button", `name="`+text+`" label="`+text+`" traits="Button"`+at(10, 50), "")+
			kind("StaticText", `name="`+text+` note" label="`+text+` note"`+at(60, 50), "")+
			kind("TextField", `name="qty" label="Quantity"`+at(300, 80), ""))
	}
	tree := appleScreen(t, kind("Table", `name="list" x="0" y="0" width="400" height="200"`, row(0, "Oak")+row(50, "Ash")))
	var ash *Node
	for _, n := range tree.Fields() {
		ash = n
	}
	a := tree.FieldAddress(ash)
	if a.Selector != `xpath=//*[@label="Ash note"]/..//*[@name="qty"]` || a.Anchor != "Ash note" || a.AnchorSelector != "accessibility-id=Ash note" {
		t.Errorf("the field of the second row: %+v", a)
	}
}

// ── ANDROID ──────────────────────────────────────────────────────────────────────────────────────────────────────────

// trayRows is a list of trays on Android, each row its title and an Add button that shares one id with every other; deep puts the title one
// level further down than the button.
func trayRows(trays []string, deep bool) string {
	var rows strings.Builder
	for i, tray := range trays {
		top := i * 200
		at := func(x1, x2 int) string {
			return "[" + strconv.Itoa(x1) + "," + strconv.Itoa(top) + "][" + strconv.Itoa(x2) + "," + strconv.Itoa(top+150) + "]"
		}
		title := node("android.widget.TextView", "com.example.shop:id/title", tray, "", at(0, 500), "", "")
		if deep {
			title = node("android.widget.LinearLayout", "", "", "", at(0, 500), "", title)
		}
		rows.WriteString(node("android.widget.LinearLayout", "", "", "", at(0, 1080), "",
			title+node("android.widget.Button", "com.example.shop:id/add", "Add", "", at(800, 1000), `clickable="true"`, "")))
	}
	return node("androidx.recyclerview.widget.RecyclerView", "com.example.shop:id/list", "", "", "[0,0][1080,2000]", `scrollable="true"`, rows.String())
}

// ANDROID'S LIST OF ALIKE BUTTONS: the Add of a row is found from its row's title, by UiAutomator's own search from the title's parent where
// the button stands under it, else by an XPath up to the row. With no title of its own, by its place, as before, and it says so.
func TestAndroidsAddIsFoundByItsRow(t *testing.T) {
	trays := []string{"Tray 20", "Tray 21", "Tray 22", "Tray 23"}
	for _, c := range []struct {
		what  string
		trays []string
		deep  bool
		want  string
	}{
		{"the title beside the button", trays, false,
			`uiautomator=new UiSelector().text("Tray 22").fromParent(new UiSelector().resourceId("com.example.shop:id/add"))`},
		{"the title one level down", trays, true, `xpath=//*[@text="Tray 22"]/../..//*[@resource-id="com.example.shop:id/add"]`},
		{"rows that say the same", []string{"Tray", "Tray", "Tray", "Tray"}, false,
			`uiautomator=new UiSelector().resourceId("com.example.shop:id/add").instance(2)`},
	} {
		page := `<hierarchy rotation="0">` + trayRows(c.trays, c.deep) + `</hierarchy>`
		tree, err := Parse(page)
		if err != nil {
			t.Fatal(err)
		}
		a := tree.AddressAt(900, 2*200+75)
		if a.Selector != c.want {
			t.Errorf("%s: %q, want %q", c.what, a.Selector, c.want)
			continue
		}
		if a.ByPlace != strings.Contains(c.want, ".instance(") || a.Unique == a.ByPlace {
			t.Errorf("%s: %+v", c.what, a)
		}
		if a.ByPlace {
			continue
		}
		if a.AnchorSelector != "text=Tray 22" {
			t.Errorf("%s: scrolled to by %q", c.what, a.AnchorSelector)
		}
		// On a page scrolled elsewhere it finds Tray 22's Add where Tray 22 shows, and nothing where it does not.
		for _, other := range [][]string{{"Tray 21", "Tray 22", "Tray 23", "Tray 24"}, {"Tray 23", "Tray 24", "Tray 25", "Tray 26"}} {
			found := findAll(t, a.Selector, described(t, `<hierarchy rotation="0">`+trayRows(other, c.deep)+`</hierarchy>`))
			has := strings.Contains(strings.Join(other, ","), "Tray 22")
			switch {
			case has && (len(found) != 1 || found[0].attr["resource-id"] != "com.example.shop:id/add" || androidRowOf(found[0]) != "Tray 22"):
				t.Errorf("%s on %v: %d elements", c.what, other, len(found))
			case !has && len(found) != 0:
				t.Errorf("%s on %v finds %s's Add", c.what, other, androidRowOf(found[0]))
			}
		}
	}
}

// androidRowOf is the title of the row an element stands in.
func androidRowOf(n *xnode) string {
	for _, in := range n.parent.within() {
		if in.attr["resource-id"] == "com.example.shop:id/title" {
			return in.attr["text"]
		}
	}
	return ""
}

// ANDROID STAYS AS IT WAS where an element has an address of its own: a button whose text no other shows, beside alike ones.
func TestAndroidsOwnAddressesStayAsTheyWere(t *testing.T) {
	tree := parsed(t, trayRows([]string{"Tray 1", "Tray 2"}, false)+
		node("android.widget.Button", "com.example.shop:id/checkout", "Checkout", "", "[0,2000][1080,2200]", `clickable="true"`, ""))
	if a := tree.AddressAt(500, 2100); a.Selector != "resource-id=com.example.shop:id/checkout" || !a.Unique || a.Anchor != "" || a.ByPlace {
		t.Errorf("%+v", a)
	}
}
