package platforms

import (
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

func TestAChoiceIsReadAsAPersonTypesItAndKeptInOneWord(t *testing.T) {
	for typed, word := range map[string]string{
		"1": "android", "android": "android", " Android\n": "android", "2": "iphone", "iPhone": "iphone", "iphones": "iphone", "ios": "iphone",
		"3": "both", "both": "both", "android, iphone": "both", "1 2": "both",
	} {
		d, err := Parse(typed)
		if err != nil || d.Word() != word || d.By != Told {
			t.Errorf("%q read as %q by %q (%v), want %q", typed, d.Word(), d.By, err, word)
		}
		again, err := Parse(d.Word())
		if err != nil || again != d {
			t.Errorf("%q does not read back as itself: %+v, %v", d.Word(), again, err)
		}
	}
	for _, typed := range []string{"", "  ", "windows", "4", "android windows", "yes"} {
		if d, err := Parse(typed); err == nil {
			t.Errorf("%q was taken for %q", typed, d.Word())
		}
	}
}

func TestOnlyADecidedComputerLeavesAPlatformOut(t *testing.T) {
	if len(Decision{}.Skips()) != 0 || len((Decision{By: Undecided}).Skips()) != 0 {
		t.Error("an undecided computer must ask about every platform")
	}
	skips := Decision{By: Told, Android: true}.Skips()
	if !skips[inventory.IOS] || skips[inventory.Android] {
		t.Errorf("a computer for Android skips %v", skips)
	}
}
