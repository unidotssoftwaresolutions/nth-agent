package teststeps

import (
	"testing"
)

// testdata/shop-ios.jsonl is the session the M3 design recorded on an iOS simulator (§8), and shop-ios.steps.json the nine steps the design
// compiled by NthCase with no model. It was written before this agent marked a question of the system's own, so its tap on "Allow"
// says only that it was done on the springboard.

func TestTheDesignsSimulatorSessionIsItsNineSteps(t *testing.T) {
	entries := session(t, "shop-ios")
	for i := range entries {
		entries[i].Device.Platform = "iOS" // as a session in memory has it
	}
	// As it was recorded, the question is another app's screen, and a hole.
	if before := Of(entries, 0, 0); len(before.Holes()) != 1 || before.Holes()[0].Why != OtherApp || before.Holes()[0].App != "com.apple.springboard" {
		t.Fatalf("as recorded: %+v", before.LeftOut)
	}

	// As this agent records it: the springboard owned a question of iOS's own when the tap was done. That is no other app and no hole.
	entries[2].Question = true
	got := Of(entries, 0, 0)
	if got.Platform != "iOS" || got.App != "com.example.shop-demo" || !got.Opened || len(got.Holes()) != 0 {
		t.Fatalf("%+v", got)
	}
	if len(got.LeftOut) != 2 || got.LeftOut[0].Why != Question || got.LeftOut[0].Action != 3 || got.LeftOut[1].Why != Home {
		t.Errorf("left out: %+v", got.LeftOut)
	}
	// The design's nine, but for a secret no saved login was named for yet.
	want := held(t, "shop-ios")
	for i := range want {
		if want[i].NeedsLogin {
			want[i].Value = ""
		}
	}
	for i := range got.Steps {
		got.Steps[i].Actions = nil
	}
	if asJSON(got.Steps) != asJSON(want) {
		t.Errorf("%s\nwant\n%s", asJSON(got.Steps), asJSON(want))
	}
}
