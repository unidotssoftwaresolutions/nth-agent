package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// THE BARE setup-ios IS FOR AN AI TOOL ALONE (0.10.0): it is spelled in the two files whose sentences are about one, and nowhere else. A sentence for a
// run spells it with both ids (command.ForRuns). internal/doctor holds what its checks say, and internal/tunnel its refusal.
func TestOnlyTheAIToolsOwnFilesSpellABareSetupIos(t *testing.T) {
	root := repoRoot(t)
	itsOwn := map[string]bool{"internal/mcpsetup/mcpsetup.go": false, "cmd/nth-agent/setup_phone.go": false}
	bare := regexp.MustCompile(`(?:Line|OnThatMachine)\("setup-ios"`)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, path)
			name = filepath.ToSlash(name)
			if !bare.Match(source) {
				return err
			}
			if _, ok := itsOwn[name]; !ok {
				t.Errorf("%s spells setup-ios without its ids: for a run, use command.ForRuns", name)
			}
			itsOwn[name] = true
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, found := range itsOwn {
		if !found {
			t.Errorf("instrument guard: %s no longer spells the AI tool's setup-ios", name)
		}
	}
}

// The README too: the yes to registering a phone for a run is given in the setup-ios that has both ids.
func TestTheReadmesAppleRefusalGivesTheWholeSetupIos(t *testing.T) {
	_, said, found := strings.Cut(plain(readmeText(t)), "registering a phone with your Apple developer team")
	said, _, _ = strings.Cut(said, "at this machine")
	if !found || !strings.Contains(said, "setup-ios --ios-team-id TEAM --ios-wda-bundle-id ID ") {
		t.Errorf("the README gives another command for it: %q", said)
	}
}
