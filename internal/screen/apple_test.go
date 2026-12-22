package screen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screens of an iPhone 17 simulator as WebDriverAgent gave them: a sign-in page with the keyboard open and a password typed, a list, the
// Home Screen, and a question of iOS's own.
func apples(t *testing.T, name string) *Tree {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ios-"+name+".xml"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ParseApple(string(b), 3)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestAnIPhonesScreenIsToldAsAnAndroidPhonesIs(t *testing.T) {
	for _, name := range []string{"sign-in", "list", "home", "question"} {
		tree := apples(t, name)
		got := tree.Package() + "\n" + tree.Describe(ScaleOf(1206, 2622), "a", nil).Text("", nil) + "\n"
		path := filepath.Join("testdata", "ios-"+name+".txt")
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
		if strings.Count(got, "•") > 4 {
			t.Errorf("%s shows how long a password is", name)
		}
	}
}

func appleScreen(t *testing.T, inside string) *Tree {
	t.Helper()
	tree, err := ParseApple(`<?xml version="1.0"?><XCUIElementTypeApplication type="XCUIElementTypeApplication" x="0" y="0" width="400" height="800" bundleId="com.example.shop-demo">`+
		inside+`</XCUIElementTypeApplication>`, 2)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func kind(name, more, inside string) string {
	return `<XCUIElementType` + name + ` type="XCUIElementType` + name + `" enabled="true" ` + more + `>` + inside + `</XCUIElementType` + name + `>`
}

func TestApplesControlsAreToldByWhatTheyAre(t *testing.T) {
	const at = ` x="10" y="10" width="100" height="40" `
	for _, c := range []struct{ name, in, want string }{
		{"a switch that is on", kind("Switch", `label="Wi-Fi" value="1"`+at, ""), `a1 switch "Wi-Fi" on 13,13,141,64`},
		{"and one that is off", kind("Switch", `label="Wi-Fi" value="0"`+at, ""), `a1 switch "Wi-Fi" off 13,13,141,64`},
		{"a slider", kind("Slider", `label="Volume" value="50%"`+at, ""), `a1 slider "Volume" 13,13,141,64`},
		{"a tab that is chosen", kind("Button", `label="Cart" traits="Button, Selected"`+at, ""), `a1 button "Cart" selected 13,13,141,64`},
		{"one that is off", strings.Replace(kind("Button", `label="Pay" traits="Button, NotEnabled"`+at, ""), `enabled="true"`, `enabled="false"`, 1), `a1 button "Pay" disabled 13,13,141,64`},
		{"a picture that is a button", kind("Image", `label="Heart" traits="Image, Button"`+at, ""), `a1 item "Heart" 13,13,141,64`},
		{"a link", kind("Link", `label="Terms"`+at, ""), `a1 link "Terms" 13,13,141,64`},
		{"one with an identifier alone", kind("Button", `name="close_button"`+at, ""), `a1 button "#close_button" 13,13,141,64`},
		{"a field with something in it", kind("TextField", `label="" value="ada" placeholderValue="Email"`+at, ""), `a1 field "Email" = "ada" 13,13,141,64`},
		{"an empty one", kind("SearchField", `label="Search" value="Search" placeholderValue="Search"`+at, ""), `a1 field "Search" empty 13,13,141,64`},
		{"a password", kind("SecureTextField", `label="Password" value="•••••"`+at, ""), `a1 password field "Password" = "••••" 13,13,141,64`},
		{"an empty password", kind("SecureTextField", `label="" value="Password" placeholderValue="Password"`+at, ""), `a1 password field "Password" empty 13,13,141,64`},
		{"a row", kind("Cell", at, kind("StaticText", `label="Tray 1" value="Tray 1"`+at, "")), `a1 item "Tray 1" 13,13,141,64`},
		{"a row that only holds a field", kind("Cell", at, kind("TextField", `label="Name" value="" placeholderValue=""`+at, "")), `a1 field "Name" empty 13,13,141,64`},
		{"a button named twice", kind("Other", at, kind("Button", `label="Dictate"`+at, "")+kind("Button", `label="Dictate"`+at, "")), `a1 button "Dictate" 13,13,141,64`},
		{"the status bar", kind("StatusBar", at, kind("StaticText", `label="9:41"`+at, "")) + kind("StaticText", `label="Hello"`+at, ""), `"Hello" 13,13,141,64`},
		{"a list's scroll bar", kind("Table", at, kind("Other", `label="Barre de défilement" traits="Adjustable" x="80" y="10" width="30" height="40"`, "")), `a1 list 13,13,141,64`},
		{"what the keyboard covers", kind("Button", `label="Under it" x="10" y="700" width="100" height="40"`, "") + kind("Button", `label="Over it"`+at, "") +
			kind("Keyboard", `x="0" y="500" width="400" height="250"`, kind("Key", `label="q" x="0" y="500" width="30" height="40"`, "")), `a1 button "Over it" 13,13,141,64`},
		{"the field the keyboard types into", kind("TextField", `label="" value="ada" placeholderValue="Email" focused="true"`+at, ""), `a1 field "Email" = "ada" focused 13,13,141,64`},
		{"a row half beyond its list", kind("Table", `x="10" y="10" width="100" height="100"`, kind("Cell", `label="Tray 9" x="10" y="90" width="100" height="40"`, "")),
			`a1 list 13,13,141,141` + "\n" + `a2 item "Tray 9" 13,115,141,141`},
		{"a row all beyond it", kind("Table", `x="10" y="10" width="100" height="100"`, kind("Cell", `label="Tray 9" x="10" y="120" width="100" height="40"`, "")), `a1 list 13,13,141,141`},
		{"an icon of another page", kind("Icon", `label="Maps" x="0" y="0" width="0" height="0"`, "") + kind("Icon", `label="Files"`+at, ""), `a1 icon "Files" 13,13,141,64`},
	} {
		if got := appleScreen(t, c.in).Describe(ScaleOf(800, 1600), "a", nil).Text("", nil); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

func TestWhatIsNoScreenOfAnIPhone(t *testing.T) {
	for _, text := range []string{"", "<hierarchy/>", `<XCUIElementTypeApplication bundleId="a">`, `<XCUIElementTypeKeyboard/>`,
		strings.Repeat("<XCUIElementTypeOther>", maxDepth+2)} {
		if tree, err := ParseApple(text, 3); err == nil {
			t.Errorf("%.40q was read as %d elements", text, len(tree.Nodes))
		}
	}
}

// No rule for Apple's elements reaches an Android one, whose class may hold the same word.
func TestAnAndroidClassIsNotApples(t *testing.T) {
	for _, class := range []string{"android.widget.TextView", "com.example.Table", "TextField", "com.example.XCUIElementTypeTable"} {
		n := &Node{Class: class}
		if n.Editable() || n.Scrolls() || n.Control() || n.Changes() || n.role() != "item" {
			t.Errorf("%s is taken for one of Apple's", class)
		}
	}
}

// A bar of iOS's is drawn over the list that goes on beneath it, and takes every touch there: what is under it is reached below it, or not at all.
func TestABarCoversTheListBeneathIt(t *testing.T) {
	tree := appleScreen(t, kind("NavigationBar", `name="Shop" x="0" y="0" width="400" height="100"`, kind("Button", `name="BackButton" label="Back" x="0" y="20" width="60" height="60"`, ""))+
		kind("Table", `x="0" y="0" width="400" height="800"`,
			kind("Cell", `label="Under" x="0" y="20" width="400" height="60"`, "")+
				kind("Cell", `label="Half" x="0" y="80" width="400" height="60"`, "")+
				kind("Cell", `label="Free" x="0" y="300" width="400" height="60"`, ""))+
		kind("TabBar", `x="0" y="740" width="400" height="60"`, kind("Button", `label="Cart" x="0" y="740" width="100" height="60"`, "")))
	s := ScaleOf(800, 1600)
	for _, c := range []struct {
		label   string
		covered bool
		y1, y2  int // where it may be touched, in pixels
	}{
		{"Under", true, 0, 0}, {"Half", false, 200, 280}, {"Free", false, 600, 720}, {"Back", false, 40, 160}, {"Cart", false, 1480, 1600},
	} {
		var n *Node
		for _, one := range tree.Nodes {
			if one.Text == c.label || one.Desc == c.label {
				n = one
			}
		}
		if n == nil {
			t.Fatalf("no %s", c.label)
		}
		x, y, covered := tree.Reach(n, s)
		if covered != c.covered || !covered && (y < c.y1 || y >= c.y2 || x < 0 || x >= 800) {
			t.Errorf("%s: %d,%d covered %v", c.label, x, y, covered)
		}
	}
}

// A FLOATING BAR STANDS IN A BRANCH OF ITS OWN, beside the one the list is in, and takes every touch in its place: MEASURED on iOS 26.2, also
// between its buttons and around its search field. One that says it is as large as the screen, as iOS 27's does, cannot take them all: it takes
// those from what it holds to the end of the screen it stands at.
func TestARowUnderAFloatingBar(t *testing.T) {
	at := func(kind, label string, x, y, w, h int, inside string) string {
		return fmt.Sprintf(`<XCUIElementType%s type="XCUIElementType%s" enabled="true" label="%s" x="%d" y="%d" width="%d" height="%d">%s</XCUIElementType%s>`, kind, kind, label, x, y, w, h, inside, kind)
	}
	whole := func(inside string) string { return at("Other", "", 0, 0, 402, 874, inside) }
	rows := whole(at("CollectionView", "", 0, 0, 402, 874, at("Cell", "Row 1", 16, 151, 370, 52, "")+at("Cell", "Row 12", 16, 723, 370, 52, "")+
		at("Cell", "Row 13", 16, 775, 370, 52, "")+at("Cell", "Row 14", 16, 827, 370, 52, "")))
	search := at("Other", "", 28, 798, 346, 48, at("SearchField", "Search", 32, 803, 337, 38, ""))
	buttons := at("Other", "", 28, 798, 346, 48, at("Button", "Left", 33, 804, 52, 36, "")+at("Button", "Right", 307, 804, 62, 36, ""))
	above := at("Other", "", 0, 60, 402, 50, at("Button", "Back", 10, 64, 40, 40, ""))
	sheet := whole(at("Other", "", 0, 500, 402, 374, at("Cell", "In a sheet", 16, 800, 370, 60, "")))
	for _, c := range []struct {
		name, tree string
		covered    string
	}{
		{"as large as it is", rows + whole(at("Toolbar", "", 0, 788, 402, 86, search)), "Row 13, Row 14"},
		{"as large as the screen", rows + whole(at("Toolbar", "", 0, 0, 402, 874, whole(search))), "Row 13, Row 14"},
		{"as large as the screen, with buttons", rows + whole(at("Toolbar", "", 0, 0, 402, 874, whole(buttons))), "Row 13, Row 14"},
		{"as large as the screen, with something at both ends", rows + whole(at("Toolbar", "", 0, 0, 402, 874, above+search)), "Row 13, Row 14"},
		{"as large as the screen, beside the list itself", at("Toolbar", "", 0, 0, 402, 874, search) + rows, "Row 13, Row 14"},
		{"as large as the screen, and empty", rows + whole(at("Toolbar", "", 0, 0, 402, 874, whole(""))), ""},
		{"under a sheet", whole(at("Toolbar", "", 0, 788, 402, 86, search)) + sheet, "Search"},
		{"behind a panel that asks something", at("NavigationBar", "", 0, 47, 402, 54, at("Button", "Back", 16, 47, 44, 44, "")) + rows +
			whole(at("Sheet", "Save?", 35, 292, 320, 273, at("Button", "Not Now", 51, 500, 140, 49, "")+at("Button", "Save", 199, 500, 140, 49, ""))), "Back, Row 1, Row 12, Row 13, Row 14"},
		{"behind an alert", rows + whole(at("Alert", "Sure?", 60, 300, 280, 200, at("Button", "Yes", 70, 440, 260, 44, ""))), "Row 1, Row 12, Row 13, Row 14"},
		{"an alert over a panel", whole(at("Sheet", "Save?", 35, 292, 320, 273, at("Button", "Save", 199, 500, 140, 49, ""))) +
			whole(at("Alert", "Sure?", 60, 300, 280, 200, at("Button", "Yes", 70, 440, 260, 44, ""))), "Save"},
		{"no bar", rows, ""},
	} {
		tree, err := ParseApple(at("Application", "Bars", 0, 0, 402, 874, c.tree), 3)
		if err != nil {
			t.Fatal(err)
		}
		s := ScaleOf(1206, 2622)
		var covered []string
		for _, n := range tree.Nodes {
			if n.isApple("Cell") || n.isApple("SearchField") || n.isApple("Button") {
				if _, _, is := tree.Reach(n, s); is {
					covered = append(covered, n.Desc+n.Text)
				}
			}
		}
		if got := strings.Join(covered, ", "); got != c.covered {
			t.Errorf("%s: covered are %q, want %q", c.name, got, c.covered)
		}
	}
}
