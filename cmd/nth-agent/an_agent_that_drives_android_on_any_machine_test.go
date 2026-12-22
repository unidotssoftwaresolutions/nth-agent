package main

import (
	"context"
	"strings"
	"testing"
)

// The setup-ios seals are about the Mac's flow, so they run as on a Mac on every system — the Windows runner included —
// and the one below names Windows itself (AN_AGENT_THAT_DRIVES_ANDROID_ON_ANY_MACHINE).
func init() { setupSystem = "darwin" }

// OFF A MAC, setup-ios SAYS PLAINLY THAT IPHONES NEED A MAC, in the three parts, before it looks for anything or builds.
// AMENDED (AN_AGENT_ANYONE_CAN_SET_UP): on Linux as on Windows. WAS: Windows alone, and Linux was told about Xcode projects.
// AMENDED (0.10.1): the step names the two ids, for without them setup-ios does another job since 0.10.0. WAS: "run setup-ios on a Mac".
func TestOffAMacSetupIosSaysIPhonesNeedAMac(t *testing.T) {
	defer func() { setupSystem = "darwin" }()
	for _, system := range []string{"windows", "linux"} {
		setupSystem = system
		built := false
		build := func(context.Context, string, ...string) (string, int, error) { built = true; return "", 0, nil }
		var out, errOut strings.Builder
		code := runSetupIos(setupInvocation("--yes"), strings.NewReader(""), &out, &errOut, build)
		text := strings.Join(strings.Fields(errOut.String()), " ") // folded at the report's width; compared unfolded
		want := "✗ setup-ios builds WebDriverAgent with Xcode, and this computer is not a Mac " +
			"iPhones need a Mac: only Xcode builds and signs WebDriverAgent, and it runs only on macOS. " +
			"→ run it on a Mac, with the same team id and bundle id — this machine serves Android phones and emulators: npx nthcase-agent@latest doctor"
		if !strings.Contains(text, want) {
			t.Errorf("setup-ios on %s says %q:\n%s", system, want, text)
		}
		if code != 1 || built || out.String() != "" {
			t.Errorf("%s: it stops there: exit %d, built %v, stdout %q", system, code, built, out.String())
		}
	}
}
