package main

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// ── AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS ─────────────────────────────────────────────────────────────────────

func droidOnly() []inventory.Platform { return []inventory.Platform{inventory.Android} }

// doctor and devices use the word connect kept, without connecting; it is forgotten after seven days.
func TestTheKeptWordDecidesWhenNobodyChose(t *testing.T) {
	dir := onSystem(t, "darwin")
	byFarm := platforms.Decision{By: platforms.Farm, Android: true}
	for age, want := range map[time.Duration]platforms.Decision{time.Hour: byFarm, 8 * 24 * time.Hour: {}} {
		if err := state.KeepWorkspace(dir, droidOnly(), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
		for _, verb := range []string{"doctor", "devices", "connect"} {
			if d, code, _ := chosen(t, verb); code != -1 || d != want {
				t.Errorf("%s, heard %s ago: %+v (%d), want %+v", verb, age, d, code, want)
			}
		}
	}
}

// HARD LIMIT: THE FARM'S WORD NEVER OVERRIDES THE STORED CHOICE, --platforms OR --skip — kept from an earlier run, or heard.
func TestTheFarmsWordNeverOverridesAPersonsWord(t *testing.T) {
	dir := onSystem(t, "darwin")
	if err := state.KeepWorkspace(dir, droidOnly(), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want platforms.Decision
	}{
		{[]string{"connect", "--skip", "android"}, platforms.Decision{By: platforms.Skipped, IOS: true}},
		{[]string{"connect", "--skip", "ios"}, platforms.Decision{By: platforms.Skipped, Android: true}},
		{[]string{"connect", "--platforms", "iphone"}, platforms.Decision{By: platforms.Told, IOS: true}},
		{[]string{"connect"}, platforms.Decision{By: platforms.Told, IOS: true}}, // the choice the line above kept
	} {
		d, code, _ := chosen(t, c.args...)
		if code != -1 || d != c.want {
			t.Errorf("%v: %+v (%d), want %+v", c.args, d, code, c.want)
		}
		word := &farmsWord{decided: d, skip: d.Skips(), ask: func() platforms.Decision { t.Error("asked"); return platforms.Decision{} }}
		for _, registering := range []bool{true, false} {
			if after := word.hears(droidOnly(), registering); after != c.want {
				t.Errorf("%v: after the farm spoke, %+v, want %+v", c.args, after, c.want)
			}
		}
	}
	// --skip is narrowed by a person's choice and never by the farm's word: the other platform is still served.
	dir = onSystem(t, "darwin")
	if err := state.KeepWorkspace(dir, droidOnly(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if d, _, _ := chosen(t, "connect", "--skip", "android"); !d.IOS {
		t.Errorf("--skip android leaves iPhones, whatever the workspace tests: %+v", d)
	}
}

// THE QUESTION IS THE LAST RESORT: never when the farm said, once when it did not, and at a registration only.
func TestThePersonIsAskedOnlyWhenTheFarmDidNotSay(t *testing.T) {
	onSystem(t, "darwin")
	asked := 0
	answer := platforms.Decision{By: platforms.Told, Android: true}
	newWord := func() *farmsWord {
		asked = 0
		return &farmsWord{skip: map[inventory.Platform]bool{}, ask: func() platforms.Decision { asked++; return answer }}
	}

	word := newWord()
	if d := word.hears(droidOnly(), true); d.By != platforms.Farm || asked != 0 || len(word.skip) != 0 {
		t.Fatalf("the farm said: %+v, asked %d, skips %v", d, asked, word.skip)
	}
	if d := word.hears(nil, false); d.Decided() || asked != 0 {
		t.Fatalf("a heartbeat asks nobody: %+v, asked %d", d, asked)
	}

	word = newWord()
	if d := word.hears(nil, true); d != answer || asked != 1 || !word.skip[inventory.IOS] {
		t.Fatalf("the farm did not say: %+v, asked %d, skips %v", d, asked, word.skip)
	}
	if d := word.hears(droidOnly(), false); d != answer {
		t.Fatalf("the answer is a person's word and stands: %+v", d)
	}
	answer = platforms.Decision{}
	word = newWord()
	word.hears(nil, true)
	if d := word.hears(nil, true); d.Decided() || asked != 1 {
		t.Fatalf("no answer is not asked for again: %+v, asked %d", d, asked)
	}
	// A word kept from an earlier run, which the farm no longer gives: forgotten, and then the person is asked.
	answer = platforms.Decision{By: platforms.Told, IOS: true}
	word = newWord()
	word.decided = platforms.Decision{By: platforms.Farm, Android: true}
	if d := word.hears(nil, true); d != answer || asked != 1 {
		t.Fatalf("%+v, asked %d", d, asked)
	}
}

// The word is written when it changes or its time grows old, and not on every heartbeat.
func TestTheWordIsKeptWithoutWritingOnEveryHeartbeat(t *testing.T) {
	dir := onSystem(t, "darwin")
	word, at := &farmsWord{}, time.Now().Add(-3*time.Hour)
	word.keep(droidOnly(), at)
	stamp := func() time.Time { return state.LoadWorkspace(dir, time.Now()).At }
	first := stamp()
	if word.keep(droidOnly(), at.Add(10*time.Second)); !stamp().Equal(first) {
		t.Error("the same word ten seconds later was written again")
	}
	if word.keep(droidOnly(), at.Add(2*time.Hour)); stamp().Equal(first) {
		t.Error("the same word two hours later was not")
	}
	word.keep(nil, at.Add(2*time.Hour))
	if _, err := os.Stat(state.WorkspaceFile(dir)); !os.IsNotExist(err) {
		t.Errorf("an answer without the word forgets it: %v", err)
	}
	word.keep([]inventory.Platform{inventory.IOS}, time.Now())
	if got := state.LoadWorkspace(dir, time.Now()).Platforms; !slices.Equal(got, []inventory.Platform{inventory.IOS}) {
		t.Errorf("a new word replaces the old one: %v", got)
	}
}
