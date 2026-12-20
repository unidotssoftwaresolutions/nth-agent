package render_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/render"
)

// A_PHONE_LOCKED_BEHIND_ITS_CODE — `devices` lists a phone locked behind its code as attached and not offered, with what to
// do, and never as "no devices attached"; a phone the agent cannot judge is listed as usable, with a note.
func TestDevicesListsALockedPhoneAsAttachedAndNotOffered(t *testing.T) {
	locked := inventory.DeviceNote{Device: inventory.Offerable{ID: "R5SHUT0001", Model: "Test Phone"}, State: android.LockedState, What: android.LockedReason("Test Phone"), Why: android.LockedWhy, Do: android.LockedRemedy}
	untold := inventory.DeviceNote{Device: inventory.Offerable{ID: "R5UNTOLD01"}, What: "the agent cannot tell whether Other Phone is locked behind a code (whether it is locked could not be read), so it stays offered as before."}

	only := inventory.WithNotes(inventory.Answered(inventory.Android, nil, nil), []inventory.DeviceNote{locked})
	var human bytes.Buffer
	if err := render.Human(&human, []inventory.Outcome{only}, nil); err != nil {
		t.Fatal(err)
	}
	text := human.String()
	if strings.Contains(text, "no devices attached") {
		t.Fatalf("a locked phone IS attached:\n%s", text)
	}
	for _, want := range []string{"Android: 0 usable", "Test Phone", "left out: locked behind its code", android.LockedReason("Test Phone"), android.LockedWhy, android.LockedRemedy} {
		if !strings.Contains(strings.Join(strings.Fields(text), " "), want) {
			t.Fatalf("`devices` must say %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, android.InstallMayAsk) {
		t.Fatalf("a phone taken out is not a blind spot:\n%s", text)
	}

	both := inventory.WithNotes(inventory.Answered(inventory.Android, []inventory.Offerable{{ID: "R5UNTOLD01", Model: "Other Phone"}}, nil),
		[]inventory.DeviceNote{locked, untold})
	var machine bytes.Buffer
	if err := render.JSON(&machine, []inventory.Outcome{both}, nil); err != nil {
		t.Fatal(err)
	}
	var payload []struct {
		Devices []struct{ ID string }
		Notes   []struct {
			ID      string `json:"id"`
			Says    string `json:"says"`
			Offered bool   `json:"offered"`
			Remedy  string `json:"remedy"`
		} `json:"notes"`
	}
	if err := json.Unmarshal(machine.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	notes := payload[0].Notes
	if len(payload[0].Devices) != 1 || len(notes) != 2 || notes[0].Offered || notes[0].Remedy != android.LockedRemedy || !notes[1].Offered || notes[1].Remedy != "" {
		t.Fatalf("--json: the locked phone not offered with what to do, the untold one offered: %s", machine.String())
	}
}
