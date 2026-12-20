package screen

import "testing"

// AN APPLE ADDRESS WITH A NAME IN IT GIVES THAT NAME: by name, by label or by placeholder, counted or not, as the element says it.
func TestTheNameInAClassChain(t *testing.T) {
	for selector, want := range map[string]string{
		"classchain=**/XCUIElementTypeStaticText[`label == \"Welcome back\"`]":                "Welcome back",
		"classchain=**/XCUIElementTypeButton[`label == \"Add\"`][2]":                          "Add",
		"classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`]":    "Gift card code",
		"classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`][2]": "Gift card code",
		"classchain=**/*[`name == \"Add\"`][3]":                                               "Add",
		"classchain=**/XCUIElementTypeTextField[2]":                                           "",
		"classchain=**/XCUIElementTypeButton[`value == \"On\"`]":                              "", // not a form this agent writes
		"classchain=**/XCUIElementTypeButton[`label == \"Add`]":                               "", // cut short
		"accessibility-id=Add":                "",
		"resource-id=com.example.shop:id/add": "",
		"predicate=label == \"Add\"":          "",
		"":                                    "",
		"classchain=**/XCUIElementTypeStaticText[`label == \"Tray \\\"big\\\" ``12`` \\\\ ok\"`]": "Tray \"big\" `12` \\ ok",
	} {
		if got := NameInChain(selector); got != want {
			t.Errorf("%s: %q, want %q", selector, got, want)
		}
	}
	// The way back from what the agent writes, for any name.
	for _, name := range []string{"Gift card code", `a "quoted" one`, "back`tick", `back\slash`, "ayşe’s ☕", `ends with \`, "`"} {
		for _, selector := range []string{
			"classchain=**/*[`name == \"" + chainLiteral(name) + "\"`][2]",
			"classchain=**/XCUIElementTypeCell[`label == \"" + chainLiteral(name) + "\"`]",
			"classchain=**/XCUIElementTypeTextField[`placeholderValue == \"" + chainLiteral(name) + "\"`][4]",
		} {
			if got := NameInChain(selector); got != name {
				t.Errorf("%s: %q, want %q", selector, got, name)
			}
		}
	}
}
