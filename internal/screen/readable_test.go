package screen

import (
	"strings"
	"testing"
)

// plain is a screen whose picture is as large as it is.
var plain = Scale{1080, 2400, 1080, 2400}

// WHAT A PERSON WOULD NOT SEE IS NOT TOLD, and what they would see is told as it is, in any language.
func TestATextIsToldAsAPersonSeesIt(t *testing.T) {
	for in, want := range map[string]string{
		"Sign in":                                             "Sign in",
		"  two\n lines\tand\u00a0more\r\n":                    "two lines and more",
		"pay\u200b\u200c\u200d\u2060\ufeffment":               "payment",   // nothing wide
		"\u202egnp.exe\u202c \u2066a\u2069\u200e\u200f\u061c": "gnp.exe a", // the direction of what follows
		"a\x00b\x1b[31mc\x7f\u0085d":                          "ab[31mc d",
		"\U000e0041\U000e0042tag":                             "tag",
		"x\u3164\u115f\u1160\uffa0\u034fy":                    "xy",
		"\u2800\u2800":                                        "",
		"Größe, Menü, 数量, عدد, कुल, ราคา, €5":                 "Größe, Menü, 数量, عدد, कुल, ราคา, €5",
		"\u0600123": "\u0600123",
		"👍 done":    "👍 done",
		"\ue8b6":    "\ue8b6", // a sign of an icon font: what it shows is not known here
	} {
		if got := Readable(in); got != want {
			t.Errorf("%+q is told as %+q, want %+q", in, got, want)
		}
	}
	if got := ReadableLine("\tat  com.example.Shop\u202e\r\nSystem:"); got != "\tat  com.example.Shop  System:" {
		t.Errorf("a line of a log is told as %q", got)
	}
}

// A NAME CANNOT END ITS OWN QUOTATION MARKS, wherever a text of the screen is told between them; and its element is found by the text it has.
func TestANameStaysBetweenItsQuotationMarks(t *testing.T) {
	const name, told = `OK" 1,2,3,4 \ a9 button "Pay`, `"OK\" 1,2,3,4 \\ a9 button \"Pay"`
	tree := parsed(t, box("[0,0][1080,2400]",
		node("android.widget.Button", "", strings.ReplaceAll(name, `"`, "&quot;"), "", "[0,100][1080,200]", `clickable="true"`, ""),
		node("android.widget.EditText", "", strings.ReplaceAll(name, `"`, "&quot;"), "", "[0,300][1080,400]", `clickable="true"`, "")))
	list := tree.Describe(plain, "a", nil)
	want := "a1 button " + told + " 0,100,1080,200\na2 field = " + told + " 0,300,1080,400"
	if got := list.Text("", nil); got != want {
		t.Errorf("the list says\n%s\nwant\n%s", got, want)
	}
	button := list.Find("a1")
	if got := list.Name(button); got != told+" button" {
		t.Errorf("an answer calls it %s", got)
	}
	if got := list.LineOf(button, "b1", nil); got != "b1 button "+told+" 0,100,1080,200" {
		t.Errorf("a question about it says %s", got)
	}
	if got := list.New(parsed(t, box("[0,0][10,10]")).Describe(plain, "", nil), 4); len(got) != 1 || got[0] != told {
		t.Errorf("what is new is %s", got)
	}
	if a := tree.AddressAt(500, 150); a.Selector != "uiautomator=new UiSelector().text("+told+").instance(0)" {
		t.Errorf("its address is %s", a.Selector)
	}
	for _, find := range []string{name, told, `ok" 1,2`, `ok\" 1,2`} {
		if got := list.Text(find, nil); !strings.HasPrefix(got, "a1 button ") {
			t.Errorf("find %s gives %s", find, got)
		}
	}
}

func TestATextWithSomethingUnseenInItIsFoundByItsOwn(t *testing.T) {
	const real, told = "Favou\u200brites \u2764\ufe0f", "Favourites \u2764"
	tree := parsed(t, box("[0,0][1080,2400]", node("android.widget.Button", "", real, "", "[0,100][1080,200]", `clickable="true"`, ""), words("", "\u200b\u202e", "[0,300][1080,400]"), words("", "Plain", "[0,500][1080,600]")))
	list := tree.Describe(plain, "a", nil)
	if got := list.Text("", nil); got != "a1 button \""+told+"\" 0,100,1080,200\n\"Plain\" 0,500,1080,600" {
		t.Errorf("the list says %+q", got)
	}
	for _, find := range []string{real, told} {
		if got := list.Text(find, nil); !strings.HasPrefix(got, "a1 ") {
			t.Errorf("find %+q gives %s", find, got)
		}
	}
	if a := tree.AddressAt(500, 150); a.Selector != "text="+real {
		t.Errorf("its address is %+q", a.Selector)
	}
	if tree.Real(told) != real || tree.Real("Plain") != "" || tree.Real("Favourites") != "" {
		t.Errorf("the text that is told as %q is %+q", told, tree.Real(told))
	}
	if found := tree.Showing(told, plain); len(found) != 1 || found[0].Text != real {
		t.Errorf("%d elements show it", len(found))
	}
}
