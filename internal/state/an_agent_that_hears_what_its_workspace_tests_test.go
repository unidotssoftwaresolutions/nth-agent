package state

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS: the farm's word is kept with when it was heard, forgotten when the farm no
// longer gives it, and unknown once it is seven days old.
func TestTheFarmsWordIsKeptForgottenAndGrowsOld(t *testing.T) {
	dir, at := t.TempDir(), time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if err := KeepWorkspace(dir, nil, at); err != nil {
		t.Fatalf("nothing to forget is no fault: %v", err)
	}
	said := []inventory.Platform{inventory.Android, inventory.IOS}
	if err := KeepWorkspace(dir, said, at); err != nil {
		t.Fatal(err)
	}
	if got := LoadWorkspace(dir, at.Add(6*24*time.Hour)); !slices.Equal(got.Platforms, said) || !got.At.Equal(at) {
		t.Fatalf("kept %v, read %+v", said, got)
	}
	if got := LoadWorkspace(dir, at.Add(8*24*time.Hour)); len(got.Platforms) != 0 {
		t.Fatalf("a word eight days old is unknown, read %+v", got)
	}
	if entries, _ := os.ReadDir(Folder(dir)); len(entries) != 1 {
		t.Fatalf("keeping it left something behind: %v", entries)
	}
	if err := KeepWorkspace(dir, nil, at); err != nil {
		t.Fatal(err)
	}
	if got := LoadWorkspace(dir, at); len(got.Platforms) != 0 {
		t.Fatalf("an answer without the word forgets it, read %+v", got)
	}
}

func TestAKeptWordThatCannotBeReadIsNoWord(t *testing.T) {
	dir, at := t.TempDir(), time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if err := KeepWorkspace(dir, []inventory.Platform{inventory.Android}, at); err != nil {
		t.Fatal(err)
	}
	for _, held := range []string{"", "android", `{"platforms":"android"}`, `{"platforms":["windows"],"heardAt":"2026-12-01T08:00:00Z"}`, `{"platforms":["android"]}`} {
		if err := os.WriteFile(WorkspaceFile(dir), []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadWorkspace(dir, at); len(got.Platforms) != 0 {
			t.Errorf("%q read as %+v", held, got)
		}
	}
}
