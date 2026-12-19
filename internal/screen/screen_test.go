package screen

import (
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden files")

func busy(t *testing.T) *Tree {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "busy-screen.xml"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func parsed(t *testing.T, nodes string) *Tree {
	t.Helper()
	tree, err := Parse(`<hierarchy rotation="0">` + nodes + `</hierarchy>`)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func node(class, id, text, desc, bounds, more, inside string) string {
	return `<node class="` + class + `" resource-id="` + id + `" text="` + text + `" content-desc="` + desc + `" package="com.example.shop" enabled="true" bounds="` +
		bounds + `" ` + more + `>` + inside + `</node>`
}

// THE MEASURE OF THE LIST: a busy screen of a real phone, whole. A change to how a screen is told is read here before it ships.
func TestABusyScreenIsTold(t *testing.T) {
	path := filepath.Join("testdata", "busy-screen.golden.txt")
	got := busy(t).Describe(ScaleOf(1080, 2400), "a", nil).Text("", nil) + "\n"
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("the screen is told as:\n%s", got)
	}
	xml, _ := os.ReadFile(filepath.Join("testdata", "busy-screen.xml"))
	if len(got)*15 > len(xml) {
		t.Fatalf("the list is %d bytes of %d: it is no longer compact", len(got), len(xml))
	}
}

func TestAFieldSaysWhatItHoldsAndAPasswordDoesNot(t *testing.T) {
	tree := parsed(t, node("android.widget.EditText", "com.example.shop:id/email", "ada@example.com", "Email", "[0,0][100,50]", `focused="true"`, "")+
		node("android.widget.EditText", "com.example.shop:id/password", "hunter2", "", "[0,60][100,110]", `password="true"`, "")+
		node("android.widget.CheckBox", "", "Remember me", "", "[0,120][100,150]", `checkable="true" clickable="true"`, ""))
	got := tree.Describe(ScaleOf(100, 200), "a", nil).Text("", nil)
	want := `a1 field "Email" = "ada@example.com" focused 0,0,100,50
a2 password field "#password" filled 0,60,100,110
a3 checkbox "Remember me" off 0,120,100,150`
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestFindAndAnEmptyScreen(t *testing.T) {
	l := busy(t).Describe(ScaleOf(1080, 2400), "a", nil)
	if got := l.Text("candle", nil); strings.Count(got, "\n") != 2 {
		t.Fatalf("three candles:\n%s", got)
	}
	if got := l.Text("giraffe", nil); got != `Nothing on this screen holds "giraffe".` {
		t.Fatal(got)
	}
	empty := parsed(t, node("android.view.View", "", "", "", "[0,0][100,200]", "", ""))
	if got := empty.Describe(ScaleOf(100, 200), "a", nil).Text("", nil); !strings.Contains(got, "Call screen") {
		t.Fatal(got)
	}
}

func TestAnAddressIsTheRecorders(t *testing.T) {
	tree := busy(t)
	for _, c := range []struct {
		x, y int
		want string
	}{{980, 426, "accessibility-id=Reset"}, {170, 900, "accessibility-id=Tea Mug"}, {74, 216, "accessibility-id=Back"}} {
		if at := tree.AddressAt(c.x, c.y); at.Selector != c.want || !at.Unique {
			t.Fatalf("%d,%d: %+v", c.x, c.y, at)
		}
	}
	if at := tree.ScrollerAt(540, 1900); at.Selector != "resource-id=lobby_row_2" {
		t.Fatalf("%+v", at)
	}
}

// A SEARCH SCREEN, as phones draw it: the box is an AutoCompleteTextView, and a suggestion stands over its middle. Typing was once kept as
// a tap on the suggestion (text=lamp), which is gone the next time.
func TestTypingIsTheAddressOfItsOwnField(t *testing.T) {
	const searchBox, plate = "android.widget.AutoCompleteTextView", "com.example.shop:id/search_plate"
	search := func(id, text, more string) *Tree {
		return parsed(t, node("android.widget.LinearLayout", plate, "", "", "[60,1150][800,1310]", `clickable="true"`,
			node(searchBox, id, text, "", "[100,1170][760,1290]", `focused="true" `+more, ""))+
			node("android.widget.LinearLayout", "", "", "", "[301,1160][516,1250]", `clickable="true"`, node("android.widget.TextView", "", "lamp", "", "[320,1170][500,1240]", "", "")))
	}
	for _, c := range []struct{ id, text, want string }{
		{"com.example.shop:id/search_text", "", "resource-id=com.example.shop:id/search_text"},
		{"com.example.shop:id/search_text", "lamp", "resource-id=com.example.shop:id/search_text"},
		{"", "lamp", `uiautomator=new UiSelector().className("android.widget.AutoCompleteTextView").instance(0)`},
		{"", "oak", `uiautomator=new UiSelector().className("android.widget.AutoCompleteTextView").instance(0)`},
	} {
		tree := search(c.id, c.text, "")
		if at := tree.FieldAddress(tree.Fields()[0]); at.Selector != c.want || !at.Unique {
			t.Fatalf("%+v: %+v", c, at)
		}
		// A tap on the box, at the same point, is the box's too and not the suggestion's.
		if at := tree.AddressOf(tree.Fields()[0], 430, 1230); strings.Contains(at.Selector, "lamp") {
			t.Fatalf("%+v: a tap on the box is kept as %s", c, at.Selector)
		}
	}
	// Android 16 says a field's hint, and gives it as the text of an empty one.
	empty := search("", "Search settings", `hint="Search settings"`)
	if got := empty.Describe(ScaleOf(1080, 2400), "a", nil).Text("field", nil); !strings.Contains(got, `field "Search settings" empty focused`) {
		t.Fatal(got)
	}
	full := search("", "oak", `hint="Search settings"`)
	if f := full.Fields()[0]; f.Called() != "Search settings" || f.Text != "oak" {
		t.Fatalf("%q holds %q", f.Called(), f.Text)
	}
	// An app that describes its field by what is in it.
	if n := parsed(t, node("android.widget.EditText", "", "oak", "oak", "[0,0][9,9]", "", "")).Nodes[0]; n.OwnName() != "" {
		t.Fatalf("what was typed is called the field's name: %q", n.OwnName())
	}
}

func TestATextThatChangesWhenUsedIsNoAddress(t *testing.T) {
	for _, c := range []struct{ class, text, inside string }{
		{"android.widget.Switch", "ON", ""},
		{"android.widget.ToggleButton", "OFF", ""},
		{"android.widget.SeekBar", "40.0", ""},
		{"android.widget.EditText", "ada", ""},
		{"android.widget.AutoCompleteTextView", "ada", ""},
		{"android.widget.Spinner", "", node("android.widget.TextView", "", "English", "", "[10,10][90,40]", "", "")},
		{"android.view.ViewGroup", "", node("android.widget.Switch", "", "ON", "", "[10,10][90,40]", "", "")},
	} {
		tree := parsed(t, node(c.class, "", c.text, "", "[0,0][100,50]", `clickable="true"`, c.inside))
		if at := tree.AddressAt(50, 25); strings.Contains(at.Selector, "text=") {
			t.Errorf("%s: %s", c.class, at.Selector)
		}
		if called := tree.Nodes[0].Called(); called != "" {
			t.Errorf("%s is called %q", c.class, called)
		}
	}
}

func TestAnElementIsCalledAsAPersonWould(t *testing.T) {
	inside := node("android.widget.TextView", "", "Display", "", "[0,0][50,20]", "", "") + node("android.widget.TextView", "", "Dark mode, font size", "", "[0,20][50,40]", "", "")
	for want, n := range map[string]string{
		"Search":       node("android.widget.ImageButton", "x:id/a", "", "Search", "[0,0][50,50]", "", ""),
		"Display":      node("android.widget.LinearLayout", "x:id/row", "", "", "[0,0][50,50]", "", inside),
		"search plate": node("android.widget.LinearLayout", "x:id/search_plate", "", "", "[0,0][50,50]", "", ""),
		"sign in":      node("android.view.View", "signIn", "", "", "[0,0][50,50]", "", ""),
		"":             node("android.view.View", "x:id/0_resource_name_obfuscated", "", "", "[0,0][50,50]", "", ""),
	} {
		at := parsed(t, n).Nodes[0]
		got := at.Called()
		if got == "" {
			got = at.IDWords()
		}
		if got != want {
			t.Errorf("called %q, want %q", got, want)
		}
	}
}

// A ROW OF A SETTINGS SCREEN, as phones draw it: the title stands deeper than the line under it, which says the row's state.
func TestARowIsAddressedByItsTitleNeverByItsState(t *testing.T) {
	row := func(top int, title, state, more string) string {
		at := func(y1, y2 int) string { return "[80," + strconv.Itoa(top+y1) + "][600," + strconv.Itoa(top+y2) + "]" }
		box := func(inside string) string {
			return node("android.widget.RelativeLayout", "", "", "", at(0, 150), "", inside)
		}
		under := ""
		if state != "" {
			under = node("android.widget.TextView", "x:id/summary", state, "", at(80, 120), "", "")
		}
		return node("android.widget.LinearLayout", "", "", "", "[0,"+strconv.Itoa(top)+"][1080,"+strconv.Itoa(top+150)+"]", `clickable="true"`,
			box(box(node("android.widget.TextView", "x:id/title", title, "", at(10, 70), "", ""))+under)+more)
	}
	knob := func(top int, of string) string {
		return node("android.widget.Switch", "x:id/knob", "", of, "[860,"+strconv.Itoa(top)+"][990,"+strconv.Itoa(top+150)+"]", `clickable="true" checkable="true"`, "")
	}
	tree := parsed(t, row(0, "Wi-Fi", "Example Wi-Fi", knob(0, "Wi-Fi"))+row(200, "Battery", "81%", "")+row(400, "Sound", "", "")+
		row(600, "Update", "Today", "")+row(800, "Update", "Yesterday", ""))
	for _, c := range []struct {
		what, want, called string
		x, y               int
		unique             bool
	}{
		{"on the title", "text=Wi-Fi", "Wi-Fi", 200, 40, true},
		{"on its state", "text=Wi-Fi", "Wi-Fi", 200, 100, true},
		{"on nothing in the row", "text=Battery", "Battery", 800, 275, true},
		{"on its state", "text=Battery", "Battery", 200, 300, true},
		{"a row without one", "text=Sound", "Sound", 500, 475, true},
		{"on the switch in a row", "accessibility-id=Wi-Fi", "Wi-Fi", 900, 75, true},
		{"one title on two rows, the first", `uiautomator=new UiSelector().text("Update").instance(0)`, "Update", 500, 675, false},
		{"one title on two rows, the second, whose state names it alone", `uiautomator=new UiSelector().text("Update").instance(1)`, "Update", 500, 900, false},
	} {
		at := tree.AddressAt(c.x, c.y)
		if at.Selector != c.want || at.Unique != c.unique || at.Node.Called() != c.called {
			t.Errorf("%s: %+v, called %q", c.what, at, at.Node.Called())
		}
	}
}

func TestAnElementThatMovedIsFoundWhereItIsNow(t *testing.T) {
	form := func(shift string) *Tree {
		return parsed(t, node("android.widget.TextView", "", "Welcome", "", "[0,0][100,20]", "", "")+
			node("android.widget.Button", "", "Sign in", "", shift, `clickable="true"`, ""))
	}
	l := form("[0,100][100,150]").Describe(ScaleOf(100, 200), "a", nil)
	now := form("[0,40][100,90]") // a keyboard pushed it up
	n := l.Still(l.Find("a1"), now)
	if n == nil || n.Box.Y1 != 40 {
		t.Fatalf("%+v", n)
	}
	gone := parsed(t, node("android.widget.Button", "", "Pay now", "", "[0,100][100,150]", `clickable="true"`, ""))
	if n := l.Still(l.Find("a1"), gone); n != nil {
		t.Fatalf("another button stands there, and it was taken for the one listed: %+v", n)
	}
}

func TestTheSameButtonOfTwoRowsIsToldByItsRow(t *testing.T) {
	row := func(name, y1, y2 string) string {
		return node("android.view.ViewGroup", "", "", "", "[0,"+y1+"][100,"+y2+"]", "", node("android.widget.TextView", "", name, "", "[0,"+y1+"][50,"+y2+"]", "", "")+
			node("android.widget.Button", "", "Buy", "", "[50,"+y1+"][100,"+y2+"]", `clickable="true"`, ""))
	}
	l := parsed(t, row("Mug", "0", "40")+row("Fern", "40", "80")).Describe(ScaleOf(100, 200), "a", nil)
	now := parsed(t, row("Sale", "0", "40")+row("Mug", "40", "80")+row("Fern", "80", "120"))
	n := l.Still(l.Find("a2"), now)
	if n == nil || n.Box.Y1 != 80 {
		t.Fatalf("the fern's button is the third now: %+v", n)
	}
}

func TestACoveredElementIsNotTapped(t *testing.T) {
	tree := parsed(t, node("android.widget.Button", "", "Pay", "", "[0,100][100,150]", `clickable="true"`, "")+
		node("android.widget.Button", "", "Chat", "", "[0,90][100,160]", `clickable="true"`, ""))
	if _, _, covered := tree.Reach(tree.Nodes[0], ScaleOf(100, 200)); !covered {
		t.Fatal("Chat is over all of Pay")
	}
	tree = parsed(t, node("android.widget.Button", "", "Pay", "", "[0,100][100,150]", `clickable="true"`, "")+
		node("android.widget.Button", "", "Chat", "", "[40,110][100,160]", `clickable="true"`, ""))
	x, y, covered := tree.Reach(tree.Nodes[0], ScaleOf(100, 200))
	if covered || tree.Nodes[1].Box.Holds(x, y) || !tree.Nodes[0].Box.Holds(x, y) {
		t.Fatalf("%d,%d covered=%v", x, y, covered)
	}
}

func TestThePictureAndThePhoneAgree(t *testing.T) {
	for _, size := range [][2]int{{1080, 2400}, {2400, 1080}, {720, 1280}, {600, 1000}, {1600, 2560}} {
		s := ScaleOf(size[0], size[1])
		if max(s.PictureW, s.PictureH) > PictureLong {
			t.Fatalf("%v: %+v", size, s)
		}
		x, y, ok := s.ToPhone(float64(s.PictureW)-1, float64(s.PictureH)-1)
		if !ok || x >= size[0] || y >= size[1] || x < size[0]-5 || y < size[1]-5 {
			t.Fatalf("%v: the last corner is %d,%d", size, x, y)
		}
		if _, _, ok := s.ToPhone(float64(s.PictureW), 0); ok {
			t.Fatal("outside is outside")
		}
	}
}

func TestWhatIsNoScreenIsRefused(t *testing.T) {
	for _, s := range []string{"", "ERROR: null root node returned by UiTestAutomationBridge.", "<hierarchy", strings.Repeat("<node>", 2000), `<hierarchy rotation="0"></hierarchy>`} {
		if _, err := Parse(s); err == nil {
			t.Fatalf("%.40q was read as a screen", s)
		}
	}
}

func FuzzAScreenNeverBreaksTheReader(f *testing.F) {
	f.Add(`<hierarchy rotation="0"><node class="a" bounds="[0,0][1,1]" text="x"/></hierarchy>`)
	f.Fuzz(func(t *testing.T, s string) {
		tree, err := Parse(s)
		if err != nil {
			return
		}
		l := tree.Describe(ScaleOf(1080, 2400), "a", nil)
		_ = l.Text("", nil)
		for _, item := range l.Items {
			_ = l.Still(item.Node, tree)
			_, _, _ = tree.Reach(item.Node, l.Scale)
		}
		_ = tree.AddressAt(5, 5)
	})
}
