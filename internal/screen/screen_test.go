package screen

import (
	"flag"
	"os"
	"path/filepath"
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
		if at := tree.AddressAt(c.x, c.y, ForTap); at.Selector != c.want || !at.Unique {
			t.Fatalf("%d,%d: %+v", c.x, c.y, at)
		}
	}
	if at := tree.ScrollerAt(540, 1900); at.Selector != "resource-id=lobby_row_2" {
		t.Fatalf("%+v", at)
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
		_ = tree.AddressAt(5, 5, ForTap)
	})
}
