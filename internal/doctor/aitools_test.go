package doctor_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// One line says whether an AI tool can drive a phone here, and why not. It is in both views and in --json, and never stops a run.
func TestTheDoctorSaysWhetherAnAIToolCanDriveAPhoneHere(t *testing.T) {
	phone := []inventory.Offerable{{ID: "R5CT10ABCDE", Model: "Pixel 8"}}
	for name, c := range map[string]struct {
		outcome inventory.Outcome
		ready   bool
		says    string
	}{
		"a phone":   {inventory.Answered(inventory.Android, phone, nil), true, "can drive the Android phone here. To connect yours: "},
		"none":      {inventory.Answered(inventory.Android, nil, nil), false, "can drive an Android phone here once one is connected"},
		"no adb":    {inventory.CouldNotAsk(inventory.Android, "adb is not installed", "install it"), false, "cannot drive a phone here yet: adb is not installed."},
		"not asked": {inventory.NotAsked(inventory.Android), false, "not checked"},
	} {
		a := doctor.AIToolsHere([]inventory.Outcome{inventory.NotAsked(inventory.IOS), c.outcome})
		if a == nil || a.Ready != c.ready || !strings.Contains(a.Says, c.says) {
			t.Fatalf("%s: %+v", name, a)
		}
		report := doctor.Report{AITools: a}
		for _, why := range []bool{false, true} {
			var out bytes.Buffer
			if err := doctor.Human(&out, report, doctor.Options{Why: why}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), "AI tools: "+c.says) {
				t.Fatalf("%s, why=%v:\n%s", name, why, out.String())
			}
		}
		if doctor.ExitCode(report) != doctor.ExitCode(doctor.Report{}) {
			t.Fatalf("%s: it changes the exit code", name)
		}
		b, _ := json.Marshal(report)
		if !strings.Contains(string(b), `"aiTools":{"ready":`) {
			t.Fatalf("%s", b)
		}
	}
	if doctor.AIToolsHere(nil) != nil {
		t.Fatal("nothing was looked at, so nothing is said")
	}
}

// A person who started Appium as the doctor told them is not told to do it again, and is not told all is well either.
func TestAnAppiumLevelThatCannotBeReadIsNotAnOrderToStartItAgain(t *testing.T) {
	var runs, statuses []string
	report := doctor.Diagnose(t.Context(), readyAppium(&runs, &statuses), nil)
	var out bytes.Buffer // the short screen's words are held by the goldens (short-mac-ready-android.golden)
	if err := doctor.Human(&out, report, doctor.Options{Why: true}); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{"Appium log level: could not establish", "if you started Appium as below, there is nothing to do", "appium --address 127.0.0.1 --log-level info"} {
		if !strings.Contains(text, want) {
			t.Fatalf("it does not say %q:\n%s", want, out.String())
		}
	}
}
