package screen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ON AN iPhone AN ADDRESS IS IN APPLE'S FORM: accessibility-id=, classchain= or predicate=, which NthCase's runs find there. Android's forms
// (resource-id=, text=, uiautomator=) find nothing on an iPhone.

// shopPage is a screen of the design's recorded session (testdata/ios-shop), in points.
func shopPage(t *testing.T, name string) *Tree {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ios-shop", name))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ParseApple(string(b), 1)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// iosForm says whether an address is one an iPhone's run reads. An XPath reads Apple's attributes, never Android's.
func iosForm(selector string) bool {
	if strings.HasPrefix(selector, "xpath=") {
		return !strings.Contains(selector, "@text=") && !strings.Contains(selector, "@content-desc=") && !strings.Contains(selector, "@resource-id=") &&
			!strings.Contains(selector, "@class=")
	}
	for _, form := range []string{"accessibility-id=", "classchain=", "predicate="} {
		if strings.HasPrefix(selector, form) {
			return true
		}
	}
	return false
}

// The five addresses of the design's session, each where it was touched on the screen it was touched on, are the design's to the letter: four
// as NthCase's Recorder writes them, and a field with no name by what it says while empty.
// AMENDED (M3 round 6c): the Add of page 6 is found by the text of its row, xpath=//*[@label="Tray 12"]/..//*[@name="Add"]. WAS
// classchain=**/*[`name == "Add"`][2], its place among the screen's Adds.
func TestTheRecordedSessionsAddressesAreApples(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "ios-shop", "addresses.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want []struct {
		Page, Kind, Selector string
		X, Y                 int
	}
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != 5 {
		t.Fatalf("%d addresses", len(want))
	}
	for _, w := range want {
		tree := shopPage(t, w.Page)
		got := tree.AddressAt(w.X, w.Y)
		if w.Kind == "type" {
			got = tree.FieldAddress(got.Node)
		}
		if got.Selector != w.Selector || !iosForm(got.Selector) {
			t.Errorf("%s at %d,%d: %q, want %q", w.Page, w.X, w.Y, got.Selector, w.Selector)
		}
	}
}

// The scroll's list was written in Android's form on iOS (round 4: resource-id=shop_list). It is Apple's now; one with no name is told by its
// kind and its place.
func TestAListIsToldInApplesForm(t *testing.T) {
	tree := shopPage(t, "page-6.xml")
	if got := tree.ScrollerAt(201, 500); got.Selector != "accessibility-id=shop_list" {
		t.Errorf("the list is %q", got.Selector)
	}
	nameless := appleScreen(t, kind("Table", `x="0" y="0" width="400" height="400"`, "")+
		kind("CollectionView", `x="0" y="400" width="400" height="400"`, kind("Button", `name="Go" label="Go" x="0" y="400" width="100" height="40"`, ""))+
		kind("CollectionView", `x="0" y="800" width="400" height="10"`, ""))
	if got := nameless.ScrollerAt(400, 1200); got.Selector != "classchain=**/XCUIElementTypeCollectionView[1]" {
		t.Errorf("a list with no name is %q", got.Selector)
	}
}

func TestEachOfApplesAddresses(t *testing.T) {
	for _, c := range []struct {
		what, inside string
		x, y         int
		want         string
		unique       bool
	}{
		{"a name", kind("Button", `name="buy" label="Buy" x="0" y="0" width="100" height="40"`, ""), 50, 20, "accessibility-id=buy", true},
		{"a name others have, counted among every kind and those out of sight",
			kind("StaticText", `name="Add" label="Add" x="0" y="0" width="100" height="40"`, "") +
				kind("Button", `name="Add" label="Add" x="0" y="900" width="100" height="40"`, "") +
				kind("Button", `name="Add" label="Add" x="0" y="100" width="100" height="40"`, ""),
			50, 120, "classchain=**/*[`name == \"Add\"`][3]", false},
		{"what has no size is not counted",
			kind("Button", `name="Add" label="Add" x="0" y="0" width="0" height="0"`, "") +
				kind("Button", `name="Add" label="Add" x="0" y="100" width="100" height="40"`, ""),
			50, 120, "accessibility-id=Add", true},
		{"a label with no name", kind("Button", `label="Say &quot;hi&quot; to `+"`me`"+`" x="0" y="0" width="100" height="40"`, ""), 50, 20,
			"classchain=**/XCUIElementTypeButton[`label == \"Say \\\"hi\\\" to ``me``\"`]", true},
		{"a label two of its kind have",
			kind("Cell", `label="Row" x="0" y="0" width="100" height="40"`, "") + kind("Cell", `label="Row" x="0" y="100" width="100" height="40"`, ""),
			50, 120, "classchain=**/XCUIElementTypeCell[`label == \"Row\"`][2]", false},
		{"a field with neither, by its placeholder", kind("TextField", `value="Gift card code" placeholderValue="Gift card code" x="0" y="0" width="100" height="40"`, ""),
			50, 20, "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`]", true},
		{"a placeholder two fields say",
			kind("TextField", `name="code" placeholderValue="Code" x="0" y="0" width="100" height="40"`, "") +
				kind("TextField", `placeholderValue="Code" x="0" y="100" width="100" height="40"`, ""),
			50, 120, "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Code\"`][2]", false},
		{"a field that says nothing, by its place",
			kind("SecureTextField", `x="0" y="0" width="100" height="40"`, "") + kind("SecureTextField", `x="0" y="100" width="100" height="40"`, ""),
			50, 120, "classchain=**/XCUIElementTypeSecureTextField[2]", false},
		{"a control that says nothing, by its place", kind("Switch", `value="1" x="0" y="0" width="100" height="40"`, ""), 50, 20,
			"classchain=**/XCUIElementTypeSwitch[1]", true},
		{"a row that says nothing takes its title's address",
			kind("Cell", `x="0" y="0" width="400" height="60"`, kind("StaticText", `name="Settings" label="Settings" x="10" y="10" width="100" height="40"`, "")),
			300, 30, "accessibility-id=Settings", true},
	} {
		tree := appleScreen(t, c.inside)
		at := tree.AddressAt(c.x*2, c.y*2)
		if at.Node != nil && at.Node.Editable() {
			at = tree.FieldAddress(at.Node)
		}
		if at.Selector != c.want || at.Unique != c.unique {
			t.Errorf("%s: %q, unique %v; want %q, %v", c.what, at.Selector, at.Unique, c.want, c.unique)
		}
	}
}

// NO ADDRESS ON ANY SCREEN OF APPLE'S IS IN ANDROID'S FORM: every element of every recorded screen, and every list.
func TestNoAddressOnAnIPhoneIsAndroids(t *testing.T) {
	pages, _ := filepath.Glob(filepath.Join("testdata", "ios-shop", "page-*.xml"))
	more, _ := filepath.Glob(filepath.Join("testdata", "ios-*.xml"))
	if len(pages) != 6 || len(more) < 4 {
		t.Fatalf("%d and %d screens", len(pages), len(more))
	}
	for _, path := range append(pages, more...) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		tree, err := ParseApple(string(b), 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range tree.Nodes {
			if n.Box.Empty() {
				continue
			}
			x, y := n.Box.Center()
			for _, a := range []Address{tree.AddressAt(x, y), tree.AddressOf(n, x, y), tree.FieldAddress(n), tree.ScrollerAt(x, y)} {
				if a.Selector != "" && !iosForm(a.Selector) {
					t.Errorf("%s: %q", filepath.Base(path), a.Selector)
				}
			}
		}
	}
}
