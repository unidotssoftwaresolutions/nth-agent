package inventory_test

import (
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A_PHONE_LOCKED_BEHIND_ITS_CODE — one name for a phone, wherever it is said; and notes only an answer can carry.

func TestAPhoneHasOneNameWhereverItIsSaid(t *testing.T) {
	for _, c := range []struct {
		device inventory.Offerable
		want   string
	}{
		{inventory.Offerable{ID: "R5CT64M346B", Model: "Test Phone"}, "Test Phone"},
		{inventory.Offerable{ID: "R5CT64M346B"}, "R5CT64M346B"},
		{inventory.Offerable{ID: "00008030-001A2B3C4D5E6F70"}, "00008030…6F70"},
		{inventory.Offerable{ID: "emulator-5554", Model: "sdk_gphone64", Emulator: true, AVD: "Lock_Test_AVD"}, "Lock_Test_AVD"},
		{inventory.Offerable{ID: "emulator-5554", Model: "sdk_gphone64", Emulator: true}, "sdk_gphone64"},
	} {
		if got := c.device.Name(); got != c.want {
			t.Errorf("%+v: named %q, want %q", c.device, got, c.want)
		}
	}
}

func TestOnlyAnAnswerCarriesNotes(t *testing.T) {
	notes := []inventory.DeviceNote{{Device: inventory.Offerable{ID: "R5SHUT0001"}, What: "locked", Do: "unlock it"}, {Device: inventory.Offerable{ID: "R5UNTOLD01"}, What: "cannot tell"}}
	answered := inventory.WithNotes(inventory.Answered(inventory.Android, nil, nil), notes)
	if len(answered.Notes()) != 2 || !answered.Notes()[0].Withheld() || answered.Notes()[1].Withheld() {
		t.Fatalf("an answer carries its notes, and one with something to do withholds its phone: %+v", answered.Notes())
	}
	notes[0].What = "changed after"
	if answered.Notes()[0].What != "locked" {
		t.Fatal("the outcome keeps its own copy")
	}
	for _, o := range []inventory.Outcome{inventory.CouldNotAsk(inventory.Android, "adb failed", "fix adb"), inventory.NotAsked(inventory.Android)} {
		if len(inventory.WithNotes(o, notes).Notes()) != 0 {
			t.Fatalf("%s holds no devices, so no notes about them", o.KindString())
		}
	}
}
