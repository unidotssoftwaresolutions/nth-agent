package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// connect ends an idle WebDriverAgent by the bundle id this machine declared, after it asked the phone again, and by Apple's
// devicectl in one file of this tree: nothing else here may end a program on a person's iPhone.
func TestOnlyTheDeclaredWebDriverAgentIsEndedFromOutside(t *testing.T) {
	root, files := nonTestGoFiles(t)
	var says []string
	for _, path := range files {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(source), `"devicectl"`) {
			rel, _ := filepath.Rel(root, path)
			says = append(says, filepath.ToSlash(rel))
		}
	}
	if len(says) != 1 || says[0] != "internal/wda/outside.go" {
		t.Errorf("devicectl is run from %v; want internal/wda/outside.go alone", says)
	}
	source, err := os.ReadFile(filepath.Join(root, "cmd", "nth-agent", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(strings.Fields(string(source)), " "); !strings.Contains(text, "return wda.EndIdle(ctx, udid, iosWdaBundleID, wda.Exec, "+
		"func() wda.RunnerState { return probeWda(ctx, udid, port).State },") {
		t.Error("connect's stop does not name the declared bundle id, or does not look at the phone again")
	}
}
