package platforms

import (
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

const droid, apple = inventory.Android, inventory.IOS

// AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS. HARD LIMIT: the farm's word leaves no platform out of what is looked for.
func TestTheFarmsWordNeverSkipsAPlatform(t *testing.T) {
	for _, said := range [][]inventory.Platform{{droid}, {apple}, {droid, apple}} {
		d := Heard{Platforms: said}.Decision()
		if d.By != Farm || !d.Decided() || len(d.Skips()) != 0 {
			t.Errorf("farm %v: %+v skips %v", said, d, d.Skips())
		}
		if d.Beside(droid) == d.For(droid) || d.Beside(apple) == d.For(apple) {
			t.Errorf("farm %v: a platform is tested or beside, never both and never neither", said)
		}
	}
	if (Decision{By: Told, Android: true}).Beside(apple) {
		t.Error("a person who chose Android left iPhones out; nothing is beside that choice")
	}
	if (Heard{}).Decision().Decided() {
		t.Error("no word decides nothing")
	}
}

func TestAWordIsGoodForSevenDaysAndNotFromTheFuture(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	word := Heard{Platforms: []inventory.Platform{droid}, At: at}
	for after, want := range map[time.Duration]bool{0: true, 7 * 24 * time.Hour: true, 7*24*time.Hour + time.Second: false, -time.Minute: true, -48 * time.Hour: false} {
		if got := word.Known(at.Add(after)); got != want {
			t.Errorf("%s after it was heard: known %v, want %v", after, got, want)
		}
	}
	if (Heard{At: at}).Known(at) {
		t.Error("a word that names nothing is no word")
	}
}

func TestWhenAChoiceDiffersFromWhatTheWorkspaceTests(t *testing.T) {
	for _, c := range []struct {
		chose           string
		said            []inventory.Platform
		differs, misses bool
	}{
		{"android", []inventory.Platform{droid}, false, false},
		{"android", []inventory.Platform{droid, apple}, true, false},
		{"both", []inventory.Platform{droid}, true, false},
		{"iphone", []inventory.Platform{droid}, true, true},
		{"iphone", nil, false, false},
	} {
		d, _ := Parse(c.chose)
		word := Heard{Platforms: c.said}
		if word.Differs(d) != c.differs || word.Misses(d) != c.misses {
			t.Errorf("chose %s, farm %v: differs %v, misses %v", c.chose, c.said, word.Differs(d), word.Misses(d))
		}
	}
}
