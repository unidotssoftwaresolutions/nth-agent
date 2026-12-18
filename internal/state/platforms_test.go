package state

import (
	"os"
	"strings"
	"testing"
)

func TestTheChoiceOfPhonesIsKeptWholeAndReadBack(t *testing.T) {
	dir := t.TempDir()
	if got := LoadPlatforms(dir); got != "" {
		t.Fatalf("a computer never asked reads %q", got)
	}
	for _, word := range []string{"android", "both"} {
		if err := SavePlatforms(dir, word); err != nil {
			t.Fatal(err)
		}
		if got := LoadPlatforms(dir); got != word {
			t.Errorf("kept %q, read %q", word, got)
		}
	}
	entries, _ := os.ReadDir(Folder(dir))
	if len(entries) != 1 {
		t.Errorf("saving left something behind: %v", entries)
	}
	if err := os.WriteFile(PlatformsFile(dir), []byte(strings.Repeat("x", 4096)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadPlatforms(dir); got != "" {
		t.Errorf("a file that holds no choice read as %d bytes of one", len(got))
	}
}
