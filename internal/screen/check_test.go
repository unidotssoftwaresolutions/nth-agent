package screen

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ── THE ELEMENT A CHECK READS ────────────────────────────────────────────────────────────────────────────────────────

func anyText(string) bool { return true }

func TestAWholeValue(t *testing.T) {
	for _, c := range []struct {
		text, value string
		holds       bool
	}{
		{"Total: $28.00", "$28.00", true}, {"$28.00", "28.00", true}, {"$28.00 USD", "$28.00", true}, {"$28.00.", "$28.00", true}, {"(3)", "3", true},
		{"$128.00", "$28.00", false}, {"$128.00", "28.00", false}, {"$28.00", "$28", false}, {"28.50", "28", false}, {"1,028", "028", false}, {"12kg", "12", false},
		{"10:28", "28", false}, {"1 128.00", "128.00", false}, {"28 000", "28", false}, {"1’128", "128", false}, {"-$28.00", "$28.00", false}, {"−5", "5", false},
		{"Dec 4 2026", "Dec 4", true}, {"Table-4", "4", true}, {"3/10", "3", true}, {"2-1", "2-1", true}, {"$128.00 $28.00", "$28.00", true},
		{"28,00 ₺", "28,00 ₺", true}, {"128,00 ₺", "28,00 ₺", false}, {"OKAY", "OK", false}, {"All OK", "OK", true}, {"١٢٨", "٢٨", false}, {"x", "", false},
	} {
		if got := holdsValue(fold(c.text), fold(c.value)); got != c.holds {
			t.Errorf("%q holds %q: %v", c.text, c.value, got)
		}
	}
	if !holdsValue(fold("Total 1 128,00\u00a0€"), fold("1\u202f128,00 €")) {
		t.Error("another kind of space is another value")
	}
}

// ── A READER OF ITS OWN ──────────────────────────────────────────────────────────────────────────────────────────────

var (
	aStep     = regexp.MustCompile(`^(/\.\.|//\*\[@([\w-]+)="([^"]*)"\]|/(following|preceding)-sibling::\*\[(\d+)\]|/\*\[(\d+)\])`)
	aBegin    = regexp.MustCompile(`^xpath=//(\*|[\w.]+)\[@([\w-]+)=(?:"([^"]*)"|'([^']*)')\]`)
	counted   = regexp.MustCompile(`^uiautomator=new UiSelector\(\)\.(resourceId|description)\("([^"]*)"\)\.instance\((\d+)\)$`)
	chained   = regexp.MustCompile("^classchain=\\*\\*/(\\*|\\w+)\\[`(name|label|placeholderValue) == \"([^\"]*)\"`\\](?:\\[(\\d+)\\])?$")
	ownAnswer = map[string]string{"resourceId": "resource-id", "description": "content-desc"}
)

// finds is what the address of a check finds on a described screen.
func finds(t *testing.T, selector string, all []*xnode) (found []*xnode) {
	t.Helper()
	with := func(tag, attr, value string) (is []*xnode) {
		for _, n := range all {
			if (tag == "*" || n.tag == tag || n.attr["class"] == tag) && n.attr[attr] == value {
				is = append(is, n)
			}
		}
		return is
	}
	nth := func(of []*xnode, n string) []*xnode {
		i, _ := strconv.Atoi(n)
		if i < 0 || i >= len(of) {
			return nil
		}
		return of[i : i+1]
	}
	if id, ok := strings.CutPrefix(selector, "resource-id="); ok {
		return with("*", "resource-id", id)
	}
	if name, ok := strings.CutPrefix(selector, "accessibility-id="); ok {
		return append(with("*", "content-desc", name), with("*", "name", name)...)
	}
	if m := counted.FindStringSubmatch(selector); m != nil {
		return nth(with("*", ownAnswer[m[1]], m[2]), m[3])
	}
	if m := chained.FindStringSubmatch(selector); m != nil {
		if found = with(m[1], m[2], m[3]); m[4] != "" {
			i, _ := strconv.Atoi(m[4])
			return nth(found, strconv.Itoa(i-1))
		}
		return found
	}
	m := aBegin.FindStringSubmatch(selector)
	if m == nil {
		t.Fatalf("no reader here for %s", selector)
	}
	found = with(m[1], m[2], m[3]+m[4])
	for rest := selector[len(m[0]):]; rest != ""; {
		s := aStep.FindStringSubmatch(rest)
		if s == nil {
			t.Fatalf("no reader here for %s of %s", rest, selector)
		}
		rest = rest[len(s[0]):]
		var next []*xnode
		for _, n := range found {
			switch {
			case s[0] == "/..":
				next = append(next, n.parent)
			case s[2] != "":
				for _, in := range n.within() {
					if in.attr[s[2]] == s[3] {
						next = append(next, in)
					}
				}
			case s[6] != "":
				i, _ := strconv.Atoi(s[6])
				next = append(next, nth(n.kids, strconv.Itoa(i-1))...)
			case n.parent != nil:
				at, _ := strconv.Atoi(s[5])
				if s[4] == "preceding" {
					at = -at
				}
				for i, k := range n.parent.kids {
					if k == n {
						next = append(next, nth(n.parent.kids, strconv.Itoa(i+at))...)
					}
				}
			}
		}
		found = next
	}
	return found
}

// reads is the text a run reads of an element.
func reads(n *xnode) string {
	for _, by := range []string{"text", "content-desc", "value", "label"} {
		if !blank(n.attr[by]) {
			return n.attr[by]
		}
	}
	return ""
}

// EVERY TEXT OF EVERY SCREEN THERE IS A RECORD OF: where a check on it gets an address, that address finds the element it was made for and no other,
// holds nothing of the text, and still finds it once the element shows something else.
func TestTheAddressOfACheckFindsItsElementWhateverItShows(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.xml"))
	if err != nil {
		t.Fatal(err)
	}
	more, _ := filepath.Glob(filepath.Join("testdata", "*", "*.xml"))
	phones, _ := filepath.Glob(filepath.Join("..", "drive", "fakephone", "*.xml"))
	made, forms := 0, map[string]int{}
	for _, file := range append(append(files, more...), phones...) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		page := string(b)
		tree, err := Parse(page)
		if err != nil {
			if tree, err = ParseApple(page, 3); err != nil {
				continue
			}
		} else {
			page = page[strings.Index(page, "<hierarchy"):]
		}
		page = page[:strings.LastIndex(page, ">")+1]
		var all []*xnode
		for _, n := range described(t, page) {
			if n.tag != "hierarchy" {
				if n.parent != nil && n.parent.tag == "hierarchy" {
					n.parent = nil
				}
				all = append(all, n)
			}
		}
		for _, n := range tree.Nodes {
			for _, text := range tree.shown(n) {
				if blank(text) {
					continue
				}
				a := tree.CheckAddress(n, text, anyText)
				if a.Selector == "" {
					continue
				}
				made++
				form, _, _ := strings.Cut(a.Selector, "=")
				forms[form]++
				if holdsValue(fold(a.Selector), fold(text)) {
					t.Errorf("%s: %q is read at %s, which holds it", file, text, a.Selector)
				}
				at := n.Index
				if tree.IsApple() {
					at = n.raw
				}
				found := finds(t, a.Selector, all)
				if len(found) != 1 || (found[0] != all[at] && (!contains(found[0].within(), all[at]) || fold(reads(found[0])) != fold(reads(all[at])))) {
					t.Errorf("%s: %q at %s finds %d elements", file, text, a.Selector, len(found))
					continue
				}
				was := map[*xnode]map[string]string{}
				for _, o := range []*xnode{found[0], all[at]} { // the same, or the one around it that shows the very same text
					was[o] = o.attr
				}
				for o, attr := range was {
					o.attr = map[string]string{}
					for k, v := range attr {
						if fold(v) == fold(text) {
							v = "something else"
						}
						o.attr[k] = v
					}
				}
				if again := finds(t, a.Selector, all); len(again) != 1 || again[0] != found[0] {
					t.Errorf("%s: %q at %s is lost once it shows something else", file, text, a.Selector)
				}
				for o, attr := range was {
					o.attr = attr
				}
			}
		}
	}
	if made < 100 || len(forms) < 3 {
		t.Errorf("only %d addresses, of the forms %v", made, forms)
	}
}

// ── WHICH ELEMENT, AND HOW IT IS FOUND ───────────────────────────────────────────────────────────────────────────────

func words(id, text, at string) string {
	return node("android.widget.TextView", id, text, "", at, "", "")
}

func box(at string, inside ...string) string {
	return node("android.widget.LinearLayout", "", "", "", at, "", strings.Join(inside, ""))
}

func TestHowACheckFindsItsElement(t *testing.T) {
	const amount = "[800,500][1000,560]"
	card := func(top int, title, price string) string {
		at := func(from, to int) string {
			return "[0," + strconv.Itoa(top+from) + "][1080," + strconv.Itoa(top+to) + "]"
		}
		return box(at(0, 200), words("", title, at(0, 60)), words("", price, at(80, 140)))
	}
	priced := func(top int, title, price string) string {
		at := func(x1, x2 int) string {
			return "[" + strconv.Itoa(x1) + "," + strconv.Itoa(top) + "][" + strconv.Itoa(x2) + "," + strconv.Itoa(top+100) + "]"
		}
		return box(at(0, 1080), words("", title, at(0, 500)), words("price", price, at(800, 1000)))
	}
	for _, c := range []struct{ what, inside, value, want string }{
		{"labels in one column and amounts in the next", box("[0,400][1080,560]", box("[0,400][400,560]", words("", "Items", "[0,400][400,460]"), words("", "Total", "[0,500][400,560]")),
			box("[800,400][1000,560]", words("", "$20.00", "[800,400][1000,460]"), words("", "$28.00", amount))), "$28.00",
			`xpath=//*[@text="Total"]/../following-sibling::*[1]/*[2]`},
		{"the amount before its name", box("[0,500][1080,560]", words("", "3", "[0,500][60,560]"), words("", "items", "[80,500][300,560]")), "3",
			`xpath=//*[@text="items"]/preceding-sibling::*[1]`},
		{"each wrapped on its own, one above the other", box("[0,400][1080,600]", box("[0,400][1080,460]", words("", "Total", "[0,400][400,460]")),
			box("[0,500][1080,560]", words("", "$28.00", "[0,500][400,560]"))), "$28.00", `xpath=//*[@text="Total"]/../following-sibling::*[1]/*[1]`},
		{"an id that every row has", box("[0,0][1080,400]", priced(0, "Oak Tray", "$12.00"), priced(200, "Mug", "$28.00")), "$28.00",
			`xpath=//*[@text="Mug"]/..//*[@resource-id="price"]`},
		{"a row whose title others have too is not found by another row's", box("[0,0][1080,600]", card(0, "Mug", "$28.00"), card(200, "Mug", "$30.00"), card(400, "Cup", "$12.00")), "$30.00", ""},
		{"nor counted, unless its own id is", box("[0,0][1080,400]", priced(0, "Mug", "$12.00"), priced(200, "Mug", "$28.00")), "$28.00",
			`uiautomator=new UiSelector().resourceId("price").instance(1)`},
		{"a text with a number is taken last", box("[0,500][1080,560]", words("", "Total", "[0,500][200,560]"), words("", "4 items", "[600,500][780,560]"), words("", "$28.00", amount)), "$28.00",
			`xpath=//*[@text="Total"]/following-sibling::*[2]`},
		{"a text far off is not near", box("[0,0][1080,1500]", words("", "Welcome", "[0,0][1080,60]"), words("", "17", "[0,1400][100,1460]")), "17", ""},
		{"a text that holds it too is no way to it", box("[0,500][1080,560]", words("", "You pay $28.00", "[0,500][700,560]"), words("", "$28.00", amount)), "$28.00", ""},
		{"a button's words are no name of what stands beside it", box("[0,500][1080,560]", node("android.widget.Button", "", "Remove", "", "[0,500][400,560]", `clickable="true"`, ""),
			words("", "$28.00", amount)), "$28.00", ""},
		{"its description", node("android.widget.TextView", "", "$28.00", "Total price", amount, "", ""), "$28.00", "accessibility-id=Total price"},
		{"a description that is the amount read aloud", node("android.widget.TextView", "", "$28.00", "28 dollars", amount, "", ""), "$28.00", ""},
		{"a row whose number is in the amount too", box("[0,0][1080,400]", priced(0, "Mug", "$12.00"), priced(200, "Tray 28", "$28.00")), "$28.00", `xpath=//*[@text="Tray 28"]/..//*[@resource-id="price"]`},
		{"a description that is all it says", box("[0,500][1080,560]", node("android.view.View", "", "", "Total", "[0,500][400,560]", "", ""), node("android.view.View", "", "", "$28.00", amount, "", "")),
			"$28.00", `xpath=//*[@content-desc="Total"]/following-sibling::*[1]`},
		{"an id that holds it", words("item-28.00", "$28.00", amount), "$28.00", ""},
		{"a button around it that says the same", node("android.widget.Button", "pay", "", "$28.00", "[0,500][1080,560]", `clickable="true"`, words("", "$28.00", amount)), "$28.00", "resource-id=pay"},
		{"what is typed into a field", node("android.widget.EditText", "qty", "2", "", amount, `clickable="true"`, ""), "2", "resource-id=qty"},
	} {
		tree := parsed(t, c.inside)
		found := tree.Showing(c.value, Scale{})
		if len(found) != 1 {
			t.Errorf("%s: %d elements show %s", c.what, len(found), c.value)
			continue
		}
		if a := tree.CheckAddress(found[0], c.value, anyText); a.Selector != c.want {
			t.Errorf("%s: %q, want %q", c.what, a.Selector, c.want)
		}
	}
}

func TestHowACheckFindsItsElementOnIOS(t *testing.T) {
	label := func(name, text, at string) string {
		return kind("StaticText", `name="`+name+`" label="`+text+`" value="`+text+`" `+at, "")
	}
	const left, right = `x="16" y="300" width="100" height="20"`, `x="300" y="300" width="86" height="20"`
	around := func(text, at, inside string) string {
		return kind("Other", `name="`+text+`" label="`+text+`" `+at, inside)
	}
	for _, c := range []struct{ what, inside, value, want string }{
		{"a name that is the value", label("Total", "Total", left) + label("$28.00", "$28.00", right), "$28.00", `xpath=//*[@label="Total"]/following-sibling::*[1]`},
		{"a name of its own", label("Total", "Total", left) + label("cart_total", "$28.00", right), "$28.00", "accessibility-id=cart_total"},
		{"a name with the value and no sign", label("total-28.00", "$28.00", right), "$28.00", ""},
		{"each text named by what is around it too", around("Total", left, label("Total", "Total", left)) + around("$28.00", right, label("$28.00", "$28.00", right)), "$28.00",
			`xpath=//XCUIElementTypeOther[@label="Total"]/following-sibling::*[1]/*[1]`},
		{"a label that says what the value is", kind("Other", `label="Total cost" value="$28.00" `+right, ""), "$28.00", "classchain=**/XCUIElementTypeOther[`label == \"Total cost\"`]"},
		{"a field", kind("TextField", `label="" value="2" placeholderValue="Quantity" `+right, ""), "2", "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Quantity\"`]"},
		{"a price in a selected button, which a run reads as 1", kind("Button", `name="plan" label="$28.00" value="1" traits="Button, Selected" `+right, ""), "$28.00", ""},
	} {
		tree := appleScreen(t, c.inside)
		found := tree.Showing(c.value, Scale{})
		if len(found) != 1 {
			t.Errorf("%s: %d elements show %s", c.what, len(found), c.value)
			continue
		}
		if a := tree.CheckAddress(found[0], c.value, anyText); a.Selector != c.want {
			t.Errorf("%s: %q, want %q", c.what, a.Selector, c.want)
		}
	}
	// A switch that is on has the value 1, and shows no 1; a password is never looked into.
	tree := appleScreen(t, kind("Switch", `name="s" label="Gift wrap" value="1" x="0" y="0" width="50" height="30"`, "")+
		kind("SecureTextField", `name="p" label="" value="••" x="0" y="50" width="50" height="30"`, ""))
	if len(tree.Showing("1", Scale{})) != 0 || len(tree.Showing("••", Scale{})) != 0 {
		t.Error("a switch shows 1, or a password is read")
	}
}

func TestWhichElementsShowAText(t *testing.T) {
	const a, b = "[0,0][400,60]", "[0,100][400,160]"
	for _, c := range []struct {
		what, inside, value string
		want                int
	}{
		{"exactly before within", words("", "Total $28.00", a) + words("x", "$28.00", b), "$28.00", 1},
		{"twice", words("", "$28.00", a) + words("", "$28.00", b), "$28.00", 2},
		{"within two", words("", "Total $28.00", a) + words("", "Pay $28.00", b), "$28.00", 2},
		{"one inside another is one", node("android.view.View", "", "", "$28.00", a, "", words("", "$28.00", a)), "$28.00", 1},
		{"one with no size is not seen", words("", "$28.00", a) + words("", "$28.00", "[0,0][0,0]"), "$28.00", 1},
		{"a longer number", words("", "$128.00", a), "$28.00", 0},
		{"whatever the space and the case", words("", "28,00\u00a0tl", a), "28,00 TL", 1},
	} {
		if got := len(parsed(t, c.inside).Showing(c.value, Scale{})); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
	if got := len(parsed(t, words("", "$28.00", "[0,3000][400,3060]")).Showing("$28.00", ScaleOf(1080, 2400))); got != 0 {
		t.Errorf("one below the screen is seen %d times", got)
	}
}

// What may not stand in an address is passed over for the next way to the element.
func TestATextThatMayNotBeSentIsNoAddress(t *testing.T) {
	tree := parsed(t, box("[0,500][1080,560]", words("", "Total", "[0,500][200,560]"), words("", "Ada", "[500,500][700,560]"), words("ada_sum", "$28.00", "[800,500][1000,560]")))
	n := tree.Showing("$28.00", Scale{})[0]
	a := tree.CheckAddress(n, "$28.00", func(s string) bool { return !strings.Contains(strings.ToLower(s), "ada") })
	if want := `xpath=//*[@text="Total"]/following-sibling::*[2]`; a.Selector != want {
		t.Errorf("%q, want %q", a.Selector, want)
	}
	if a := tree.CheckAddress(n, "$28.00", func(string) bool { return false }); a.Selector != "" {
		t.Errorf("%q", a.Selector)
	}
}
