package drive

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// THE_FIRST_MINUTE_ON_A_BARE_COMPUTER: what the AI tool is told before its first phone, by the tool it calls first as by `devices`.

func TestWithoutAdbTheFirstAnswerIsHowToInstallItAndTheNextLooksAgain(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, _ := desk(t, fakephone.New())
		looked, installed := theAndroid(d).Probe, false
		theAndroid(d).Probe = func(ctx context.Context) inventory.Outcome {
			if installed {
				return looked(ctx)
			}
			return android.Probe{Enabled: true, Run: func(context.Context, ...string) (string, error) {
				return "", &exec.Error{Name: "adb", Err: exec.ErrNotFound}
			}}.Outcome(ctx)
		}
		linux := android.Where{System: "linux", Home: "/home/ada", Getenv: func(string) string { return "" }, IsFile: func(string) bool { return false },
			LookPath: func(string) (string, error) { return "", errors.New("not on PATH") }}
		theAndroid(d).Computer = func() android.Where { return linux }
		for _, tool := range []string{"screen", "devices", "elements"} {
			if said := refuses(t, d, tool, nil); said != android.NoAdbHere(linux) || strings.Contains(said, "doctor") {
				t.Fatalf("%s: %s", tool, said)
			}
		}
		installed = true
		works(t, d, "elements", nil, "Sign in")
	})
}

func TestEachStateOfAPhoneIsSaidByTheToolThatMetIt(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, _ := desk(t, p)
		for _, state := range []string{"unauthorized", "offline", "authorizing", "no permissions", "recovery"} {
			p.Be(func() { p.State = state })
			want := fakephone.Serial + ": cannot be used yet. " + android.StateStep(state)
			if said := refuses(t, d, "screen", nil); said != want {
				t.Errorf("%s: screen says %q, want %q", state, said, want)
			}
			if said := works(t, d, "devices", nil); said != want {
				t.Errorf("%s: devices says %q, want %q", state, said, want)
			}
		}
		p.Be(func() { p.State, p.Gone = "", true })
		if said := refuses(t, d, "screen", nil); said != android.NoPhone {
			t.Errorf("no phone: %q", said)
		}
		d.Only = []string{fakephone.Serial}
		refuses(t, d, "screen", nil, fakephone.Serial+": was not found", "set up for that phone alone", "ask again")
	})
}
