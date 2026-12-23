package drive

import (
	"fmt"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// ── ANDROID'S OWN PANEL THAT OFFERS TO KEEP A LOGIN ──────────────────────────────────────────────────────────────────
//
// Android's autofill framework may show it over the app after a sign-in, as iOS shows its own (simulator/a_panel_of_the_phones_own_test.go).
// WAS: it is drawn as the package android, so a tap on it was one in another app: a hole, and no test with a sign-in in it could be saved.

func TestATapOnThePanelThatKeepsALoginIsNoStep(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := saves(t)
		v.p.Keeps = true
		tap := func(what string, says ...string) {
			t.Helper()
			works(t, v.Desk, "tap", map[string]any{"id": idOf(t, v.elements(t), what)}, says...)
		}
		v.call(t, "open_app", map[string]any{"app": fakephone.Shop})                                                       // 1
		v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "Email"), "text": "ada@example.com"})                // 3
		v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "password field"), "text": "correct horse battery"}) // 5
		tap(`"Sign in"`, "\nA system dialog is in front: \"Merken für Shop?\".")                                           // 7
		tap(`"Später"`, "\nThat answered Android's question. Go on: a test is not asked it, so test_steps leaves it out.") // 9
		tap(`"Live"`)                                                                                                      // 11

		steps(t, v.Desk, nil, `
A test of com.example.shop, 4 steps:
  3  Type ada@example.com into the Email field
  5  Type a secret into the Password field
  7  Tap the Sign in button
 11  Tap the Live button
Left out: 9, a tap on a question of Android's own, which a test is not asked.
Step 5 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.
A check on a number may be found by a text near it, which is then saved with the check.`)
		v.connected(t)
		login := []any{map[string]any{"step": 5.0, "login": "Login.password"}}
		for _, args := range []map[string]any{{}, {"to": 9.0}} {
			args["name"], args["secrets"] = "Sign in", login
			if a := v.call(t, "save_test", args); a.Failed {
				t.Errorf("save_test %v: %s", args, words(a))
			}
		}
		if sent := v.s.Requests(door); len(sent) == 0 || strings.Contains(sent[len(sent)-1].Body, "autofill") {
			t.Errorf("the panel was saved, or nothing was: %+v", sent)
		}
	})
}

// It is told by the framework's own ids under the framework's own package: never by its words, and never where an app uses those ids.
func TestOnlyTheFrameworksOwnPanelKeepsALogin(t *testing.T) {
	for _, c := range []struct {
		pkg, id string
		keeps   bool
	}{
		{"android", "android:id/autofill_save", true},
		{"android", "android:id/autofill_save_no", true},
		{fakephone.Shop, "android:id/autofill_save_no", false}, // an app that uses the framework's ids
		{fakephone.Shop, fakephone.Shop + ":id/autofill_save", false},
		{"android", "android:id/button2", false},   // any dialog of the system's
		{"android", "android:id/aerr_wait", false}, // an app that does not respond
		{"android", "android:id/autofill_dataset_picker", false},
	} {
		tree, err := screen.Parse(fmt.Sprintf(`<hierarchy rotation="0"><node package="%s" class="android.widget.Button" resource-id="%s" text="Save password?" clickable="true" bounds="[0,0][90,90]"/></hierarchy>`, c.pkg, c.id))
		if err != nil {
			t.Fatal(err)
		}
		if l := (&look{tree: tree}).told(); l.Question != c.keeps || l.Panel != c.keeps {
			t.Errorf("%s in %s: %v", c.id, c.pkg, l.Question)
		}
	}
	if (&look{}).told().Question {
		t.Error("a screen that could not be read asks")
	}
}
