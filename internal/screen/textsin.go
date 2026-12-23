package screen

import (
	"slices"
	"strings"
)

// TextsIn is the texts of this screen that an address finds its element by, in document order: what a person may read there, or hear. AN ID IS NONE, nor
// is a name on a screen of Apple's that its element does not show. It is read back off the address, whatever form that has, so that no form can be
// forgotten where it is written.
func (t *Tree) TextsIn(selector string) []string {
	var texts []string
	add := func(text string, written ...string) {
		if blank(text) || slices.Contains(texts, text) {
			return
		}
		for _, w := range written {
			if whole, ok := strings.CutPrefix(w, "="); ok && selector == whole || !ok && strings.Contains(selector, w) {
				texts = append(texts, text)
				return
			}
		}
	}
	attr := func(name, text string) []string { // a condition of an XPath's
		literal, ok := xpathLiteral(text)
		if !ok {
			return nil
		}
		return []string{"[@" + name + "=" + literal + "]"}
	}
	if t.IsApple() {
		for _, a := range t.apple {
			if fold(a.name) == fold(a.label) {
				add(a.name, append(attr("name", a.name), "=accessibility-id="+a.name, "[`name == \""+chainLiteral(a.name)+"\"`]")...)
			}
			add(a.label, append(attr("label", a.label), "[`label == \""+chainLiteral(a.label)+"\"`]")...)
			add(a.placeholder, "[`placeholderValue == \""+chainLiteral(a.placeholder)+"\"`]")
		}
		return texts
	}
	for _, n := range t.Nodes {
		add(n.Desc, append(attr("content-desc", n.Desc), "=accessibility-id="+n.Desc, ".description("+quoted(n.Desc)+")")...)
		add(n.Text, append(attr("text", n.Text), "=text="+n.Text, ".text("+quoted(n.Text)+")")...)
	}
	return texts
}
