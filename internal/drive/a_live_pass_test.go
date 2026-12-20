package drive

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── THE LIVE PASS'S SESSION ──────────────────────────────────────────────────────────────────────────────────────────
//
// ../teststeps/testdata/live-pass-ios.jsonl is the log the agent wrote of a person's AI tool on an iOS simulator, word for word, the secret
// masked as the agent masks it. The AI tool said, for action 5 and for action 12, exactly the agent's own sentence, and test_steps then made
// "Tap the field" and "the element" of them: it took a sentence that was the AI tool's to be its own words, and made it again from too little.

// keptSession reads a session log as the agent wrote it, as a session in memory has it.
func keptSession(t *testing.T, name, platform string) []sessionlog.Entry {
	t.Helper()
	log, err := os.ReadFile(filepath.Join("..", "teststeps", "testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "20261220T221137Z-00000000.jsonl"), log, 0o600); err != nil {
		t.Fatal(err)
	}
	read, err := sessionlog.Last(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range read.Entries {
		if e.Device != nil {
			e.Device.Platform = platform
		}
	}
	return read.Entries
}

func TestTheLivePassesSessionSaysTheAgentsWords(t *testing.T) {
	session := keptSession(t, "live-pass-ios", "iOS")
	for _, n := range []int{5, 12} {
		if s := session[n-1].Step; s.Said != s.Instruction || s.SaidTaken {
			t.Fatalf("action %d: the AI tool said %q, the agent %q", n, s.Said, s.Instruction)
		}
	}
	// AS IT WAS WRITTEN. Actions 5 and 12 are the agent's own sentences. The scrolls, 7 and 10, are in a list with no name, so the agent took
	// the AI tool's words for them; a line written before the log said so reads as the agent's own, and keeps them.
	d := &Desk{done: session}
	if got, want := testWords(d.test(0, 0)), `A test of com.example.shop-demo, 9 steps:
  2  Tap the Tell me when it ships button
  4  Type ayşe@example.com into the Email field
  5  Tap the Gift card code field
  6  Type a secret into the Password field, then press Enter
  7  Scroll the list down 1 of 2
 10  Scroll the list down 2 of 2
 11  Tap the Add button
 12  Go back
Left out: 3, a tap on a question of iOS's own, which a test is not asked; 8, a scroll that did not work; 13, Home.
Step 6 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`; got != want {
		t.Errorf("as written:\n%s\nwant\n%s", got, want)
	}

	// AS THIS AGENT WRITES IT: the scrolls say that their words were taken, and their sentences are made again.
	for _, n := range []int{7, 10} {
		session[n-1].Step.SaidTaken = true
	}
	if got, want := testWords(d.test(0, 0)), `A test of com.example.shop-demo, 9 steps:
  2  Tap the Tell me when it ships button
  4  Type ayşe@example.com into the Email field
  5  Tap the Gift card code field
  6  Type a secret into the Password field, then press Enter
  7  Scroll down the list
 10  Scroll down the list
 11  Tap the Add button
 12  Go back
Left out: 3, a tap on a question of iOS's own, which a test is not asked; 8, a scroll that did not work; 13, Home.
Step 6 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`; got != want {
		t.Errorf("as this agent writes it:\n%s\nwant\n%s", got, want)
	}
}
