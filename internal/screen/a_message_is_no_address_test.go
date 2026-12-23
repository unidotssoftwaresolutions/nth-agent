package screen

import (
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ── A MESSAGE IS NO ADDRESS ──────────────────────────────────────────────────────────────────────────────────────────
//
// An element's own text is its address up to the length of a name, the bound a name taken from inside an element has had since 0.8.0. A longer one is
// something to read: it is found by a text near it, else by its place, and no part of it stands in an address.

// message is a text of that many bytes, its words told apart by who.
func message(who string, long int) string {
	return (who + strings.Repeat(" word", long))[:long]
}

func TestATextIsAnAddressOnlyAsLongAsAName(t *testing.T) {
	name, long := message("name", lentLong), message("long", lentLong+1)
	for _, c := range []struct{ what, id, text, desc, class, want string }{
		{"a text of a name's length", "", name, "", "Button", "text=" + name},
		{"one byte more", "", long, "", "Button", `uiautomator=new UiSelector().className("android.widget.Button").instance(0)`},
		{"a description of a name's length", "", "", name, "Button", "accessibility-id=" + name},
		{"one byte more", "", "", long, "Button", `uiautomator=new UiSelector().className("android.widget.Button").instance(0)`},
		{"a long description beside a short text", "", "Pay", long, "Button", "text=Pay"},
		{"a long text with an id", "com.example.shop:id/note", long, "", "Button", "resource-id=com.example.shop:id/note"},
		{"a long text that no touch is for", "", long, "", "TextView", `uiautomator=new UiSelector().className("android.widget.TextView").instance(0)`},
		{"a field's long description", "", "", long, "EditText", `uiautomator=new UiSelector().className("android.widget.EditText").instance(0)`},
	} {
		tree := parsed(t, box("[0,0][1080,2400]", node("android.widget."+c.class, c.id, c.text, c.desc, "[0,400][1080,900]", `clickable="`+strconv.FormatBool(c.class == "Button")+`"`, "")))
		a := tree.AddressAt(500, 600)
		if c.class == "EditText" {
			a = tree.FieldAddress(tree.Fields()[0])
		}
		if a.Selector != c.want {
			t.Errorf("%s: %s, want %s", c.what, a.Selector, c.want)
		}
		if byClass := strings.Contains(c.want, "className"); byClass != a.ByPlace || byClass == a.Unique {
			t.Errorf("%s: by its place %v, unique %v", c.what, a.ByPlace, a.Unique)
		}
	}
}

// A CONVERSATION: who wrote stands beside what they wrote, and that is what the message is found by. Read back by an XPath reader over the same screen,
// each address finds its own message and no other.
func TestAMessageIsFoundByTheTextBesideIt(t *testing.T) {
	who := []string{"Ada", "Grace", "Edith"}
	var android, apple strings.Builder
	for i, name := range who {
		top := 100 + 300*i
		at := func(x1, x2 int) string {
			return "[" + strconv.Itoa(x1) + "," + strconv.Itoa(top) + "][" + strconv.Itoa(x2) + "," + strconv.Itoa(top+200) + "]"
		}
		android.WriteString(box(at(0, 1080), words("", name, at(0, 300)), words("", message(name, 300), at(300, 1080))))
		place := func(x, w int) string {
			return ` x="` + strconv.Itoa(x) + `" y="` + strconv.Itoa(top) + `" width="` + strconv.Itoa(w) + `" height="200"`
		}
		said := message(name, 300)
		apple.WriteString(kind("Other", place(0, 400), kind("StaticText", `name="`+name+`" label="`+name+`"`+place(0, 100), "")+
			kind("StaticText", `name="`+said+`" label="`+said+`"`+place(100, 300), "")))
	}
	page := node("android.widget.ListView", "", "", "", "[0,0][1080,2400]", `scrollable="true"`, android.String())
	for what, tree := range map[string]*Tree{"Android": parsed(t, page), "iOS": appleScreen(t, kind("Table", `x="0" y="0" width="400" height="2000"`, apple.String()))} {
		found := 0
		for _, n := range tree.Nodes {
			if len(n.Text) != 300 {
				continue
			}
			x, y := n.Box.Center()
			a := tree.AddressOf(n, x, y)
			name, _, _ := strings.Cut(n.Text, " ")
			if a.Anchor != name || a.ByPlace || !a.Unique || strings.Contains(a.Selector, "word") || !strings.HasSuffix(a.AnchorSelector, "="+name) {
				t.Errorf("%s: %s's message: %+v", what, name, a)
			}
			if got := tree.TextsIn(a.Selector); !slices.Equal(got, []string{name}) {
				t.Errorf("%s: %s is found by %q", what, a.Selector, got)
			}
			if what == "Android" {
				if at := finds(t, a.Selector, described(t, "<hierarchy>"+page+"</hierarchy>")); len(at) != 1 || at[0].attr["text"] != n.Text {
					t.Errorf("%s finds %d elements", a.Selector, len(at))
				}
			}
			found++
		}
		if found != len(who) {
			t.Fatalf("%s: %d messages", what, found)
		}
	}
}

func TestALongLabelOnAnIPhoneIsNoAddress(t *testing.T) {
	long := message("long", lentLong+1)
	const at = ` x="0" y="0" width="300" height="40"`
	for _, c := range []struct{ what, kind, attrs, want string }{
		{"a label", "Button", `name="` + long + `" label="` + long + `"`, "classchain=**/XCUIElementTypeButton[1]"},
		{"a text", "StaticText", `name="` + long + `" label="` + long + `"`, "classchain=**/XCUIElementTypeStaticText[1]"},
		{"a label that only its case tells from the name", "Button", `name="` + strings.ToUpper(long) + `" label="` + long + `"`, "classchain=**/XCUIElementTypeButton[1]"},
		{"a name a programmer set", "Button", `name="shop.note" label="` + long + `"`, "accessibility-id=shop.note"},
		{"a long one", "Button", `name="` + long + `" label="Pay"`, "accessibility-id=" + long},
		{"what an empty field says", "TextField", `placeholderValue="` + long + `"`, "classchain=**/XCUIElementTypeTextField[1]"},
	} {
		tree := appleScreen(t, kind(c.kind, c.attrs+` traits=""`+at, ""))
		a := tree.AddressAt(20, 20)
		if c.kind == "TextField" {
			a = tree.FieldAddress(tree.Fields()[0])
		}
		if a.Selector != c.want || a.ByPlace == strings.HasPrefix(c.want, "accessibility-id=") {
			t.Errorf("%s: %+v, want %s", c.what, a, c.want)
		}
	}
}

// Nor does a check read by one: what shows a number may be described by a paragraph.
func TestACheckIsNotFoundByAParagraph(t *testing.T) {
	long := message("long", lentLong+1)
	tree := parsed(t, box("[0,0][1080,2400]", node("android.widget.TextView", "", "$28.00", long, "[0,400][300,500]", "", "")))
	if a := tree.CheckAddress(tree.Showing("$28.00", Scale{})[0], "$28.00", anyText); a.Selector != "" {
		t.Errorf("the check on Android reads %s", a.Selector)
	}
	apple := appleScreen(t, kind("StaticText", `name="`+long+`" label="`+long+`" value="$28.00" x="0" y="0" width="300" height="40"`, ""))
	for _, n := range apple.Showing("$28.00", Scale{}) {
		if a := apple.CheckAddress(n, "$28.00", anyText); strings.Contains(a.Selector, "long") {
			t.Errorf("the check on iOS reads %s", a.Selector)
		}
	}
}

// ── WHICH TEXTS STAND IN AN ADDRESS ──────────────────────────────────────────────────────────────────────────────────

// EVERY FORM AN ADDRESS HAS is read back to the texts it holds. A text with quotes, a backslash or a backtick in it is told like any other, an id
// is no text, and a text that is part of another's is not told for it.
func TestTheTextsOfAnAddressAreToldWhateverItsForm(t *testing.T) {
	for _, text := range []string{"Pay", `Say "now"`, `back\slash`, "Ada's `note`"} {
		var esc strings.Builder
		_ = xml.EscapeText(&esc, []byte(text))
		e := esc.String()
		tree := parsed(t, words("", "Pa", "[0,0][10,10]")+words("com.example.shop:id/Total", e, "[0,10][10,20]")+node("android.widget.Button", "", "", e, "[0,20][10,30]", "", ""))
		for _, selector := range []string{"text=" + text, "accessibility-id=" + text, "uiautomator=new UiSelector().text(" + quoted(text) + ").instance(1)",
			"uiautomator=new UiSelector().description(" + quoted(text) + ").fromParent(new UiSelector().className(\"x\"))"} {
			if got := tree.TextsIn(selector); !slices.Equal(got, []string{text}) {
				t.Errorf("%s holds %q", selector, got)
			}
		}
		if lit, ok := xpathLiteral(text); ok {
			if got := tree.TextsIn("xpath=//*[@text=" + lit + "]/..//*[@resource-id=\"Total\"]"); !slices.Equal(got, []string{text}) {
				t.Errorf("an XPath by %s holds %q", lit, got)
			}
		}
		if got := tree.TextsIn("resource-id=com.example.shop:id/Total"); got != nil {
			t.Errorf("an id holds %q", got)
		}

		var attr strings.Builder
		_ = xml.EscapeText(&attr, []byte(text))
		apple := appleScreen(t, kind("Button", `name="pay.button" label="`+attr.String()+`" x="0" y="0" width="30" height="40"`, "")+
			kind("Button", `name="`+attr.String()+`" label="`+attr.String()+`" x="0" y="50" width="30" height="40"`, ""))
		for selector, want := range map[string][]string{
			"accessibility-id=" + text:                                                       {text},
			"accessibility-id=pay.button":                                                    nil,
			"classchain=**/*[`name == \"" + chainLiteral(text) + "\"`][2]":                   {text},
			"classchain=**/XCUIElementTypeButton[`label == \"" + chainLiteral(text) + "\"`]": {text},
			"classchain=**/XCUIElementTypeButton[2]":                                         nil,
		} {
			if got := apple.TextsIn(selector); !slices.Equal(got, want) {
				t.Errorf("%s holds %q", selector, got)
			}
		}
	}
}
