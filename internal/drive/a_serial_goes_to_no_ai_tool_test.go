package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// THE SERIAL NUMBER OF AN ANDROID PHONE GOES TO NO AI TOOL. It is given an id of ours, and the serial goes on to work wherever a person or an AI tool
// already uses it.

const secondSerial = "R5CT20FGHIJ"

// The ids of the stand-in phones, written out: another one after an update would be another phone to an AI tool's memory.
const (
	phoneID  = "android-747ec4f2"
	secondID = "android-d7b0e1e5"
)

func TestAPhoneHasAnIDOfOurs(t *testing.T) {
	a := &Android{}
	for serial, want := range map[string]string{
		fakephone.Serial: phoneID, secondSerial: secondID, // the same every time
		phoneID:         phoneID, // one that is ours already
		"emulator-5554": "emulator-5554", "emulator-5682": "emulator-5682",
	} {
		if got := a.IDOf(serial); got != want {
			t.Errorf("%s is %s, want %s", serial, got, want)
		}
	}
	shape := regexp.MustCompile(`^android-[0-9a-f]{8}$`)
	for _, serial := range []string{"192.168.1.20:5555", "adb-R5CT10ABCDE-Ab12Cd._adb-tls-connect._tcp", "emulator-x", "0123456789ABCDEF", "r5ct10abcde"} {
		if got := a.IDOf(serial); !shape.MatchString(got) || got == phoneID {
			t.Errorf("%s is %s", serial, got)
		}
	}
}

// ── WHAT WORKED GOES ON ──────────────────────────────────────────────────────────────────────────────────────────────

func TestTheSerialAndTheIDBothNameAPhone(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		for _, name := range []string{fakephone.Serial, phoneID} {
			p := fakephone.New()
			p.Second = true
			d, log := desk(t, p)
			var held []string
			d.Hold = theAndroid(d).Hold(func(id string) (func(), error) { held = append(held, id); return func() {}, nil })
			works(t, d, "press", map[string]any{"device": name, "key": "home"}, "Pixel 8")
			d.LetGo()
			d.Only = []string{name}
			works(t, d, "press", map[string]any{"key": "home"}, "Pixel 8")
			works(t, d, "press", map[string]any{"device": fakephone.Serial, "key": "home"})
			works(t, d, "press", map[string]any{"device": phoneID, "key": "home"})
			refuses(t, d, "press", map[string]any{"device": secondSerial, "key": "home"}, `"`+secondID+`" is not a phone offered here`)
			works(t, d, "devices", nil, phoneID+": Pixel 8")
			if !slices.Equal(held, []string{fakephone.Serial, fakephone.Serial}) {
				t.Errorf("%s: held %v: connect and an older agent claim a phone by its serial", name, held)
			}
			for _, line := range ran(p) {
				if strings.Contains(line, "android-") || strings.Contains(line, "-s "+secondSerial+" shell input") {
					t.Errorf("%s: adb was asked %s", name, line)
				}
			}
			for _, e := range log.entries { // the record names the phone as the AI tool was told
				if e.Device.ID != phoneID || (e.Arguments["device"] != nil && e.Arguments["device"] != phoneID) {
					t.Errorf("%s: the record has %+v, %v", name, e.Device, e.Arguments)
				}
			}
		}
	})
}

// ── IN NO ANSWER ─────────────────────────────────────────────────────────────────────────────────────────────────────

// saysTheSerial is adb with the serial in every complaint it has, and a phone that names itself wherever it can.
var saysTheSerial = []struct {
	name   string
	change func(answers) answers
	be     func(d *Desk, p *fakephone.Phone)
	unseen bool // the phone was never found here, so its serial is known for one only where a phone is named
}{
	{name: "all is well"},
	{name: "its screen shows it", change: instead("Forgot password?", "Serial "+fakephone.Serial, `text="Sign in"`, `text="`+fakephone.Serial+`"`)},
	{name: "it gives no name", change: to("getprop ro.product.model", "", nil)},
	{name: "gone in the middle", change: to(" shell ", "", errors.New("device '"+fakephone.Serial+"' not found"))},
	{name: "adb complains of it", change: to(" shell ", "", errors.New("error: "+fakephone.Serial+": protocol fault, "+strings.ToLower(fakephone.Serial)))},
	{name: "a complaint that is cut within it", change: to(" shell ", "", errors.New(strings.Repeat("x", 192)+" "+fakephone.Serial+" is closed"))},
	{name: "it refuses", change: to("nth-did", "Error: "+fakephone.Serial+" says no\nnth-did 1\nnth-end\n", nil)},
	{name: "nothing is installed", change: to(" install ", "", errors.New("adb: failed to install on "+fakephone.Serial+": Failure [NO]"))},
	{name: "the package manager says no", change: to(" pm ", "Failure ["+fakephone.Serial+"]", nil)},
	{name: "no picture", change: to(" exec-out ", "", errors.New("adb: "+fakephone.Serial+" is offline?"))},
	{name: "adb lists nothing", change: to("devices", "", errors.New("adb: cannot connect to daemon")), unseen: true},
	{name: "an app dies of it", change: instead("java.lang.IllegalStateException", "java.lang.IllegalStateException "+fakephone.Serial), be: func(_ *Desk, p *fakephone.Phone) { p.Screen = "lobby" }},
	{name: "a state nobody knows", be: func(_ *Desk, p *fakephone.Phone) { p.State = "odd " + fakephone.Serial }},
	{name: "not allowed", be: func(_ *Desk, p *fakephone.Phone) { p.State = "unauthorized" }},
	{name: "gone", be: func(_ *Desk, p *fakephone.Phone) { p.Gone = true }, unseen: true},
	{name: "gone, and the only one", be: func(d *Desk, p *fakephone.Phone) { p.Gone, d.Only = true, []string{fakephone.Serial} }},
	{name: "not the one it is set up for", be: func(d *Desk, _ *fakephone.Phone) { d.Only = []string{secondSerial} }},
	{name: "locked", be: func(_ *Desk, p *fakephone.Phone) { p.Locked = true }},
	{name: "two", be: func(_ *Desk, p *fakephone.Phone) { p.Second = true }},
	{name: "over Wi-Fi", change: instead(fakephone.Serial+" device usb:2-1", "adb-"+fakephone.Serial+"-Ab12Cd._adb-tls-connect._tcp device")},
	{name: "held by another", be: func(d *Desk, _ *fakephone.Phone) {
		d.Hold = func(string) (func(), error) { return nil, errors.New("no room for " + fakephone.Serial) }
	}},
}

type savesNothing struct{}

func (savesNothing) SaveTest(context.Context, teststeps.Save, string) (string, bool, bool) {
	return "NthCase did not take the test of " + fakephone.Serial + ".", true, false
}

// EVERY TOOL OF THE LIST IS CALLED, WITH ARGUMENTS MADE FROM ITS OWN SCHEMA, so one that is added later is called too.
func TestTheSerialIsInNoAnswer(t *testing.T) {
	for _, c := range saysTheSerial {
		t.Run(c.name, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				apk := filepath.Join(t.TempDir(), "app.apk")
				if err := os.WriteFile(apk, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
				p := fakephone.New()
				asks := answers(p.Answer)
				if c.change != nil {
					asks = c.change(asks)
				}
				d, log := deskOver(t, asks, whereabouts("linux"), false)
				d.AppChanges, d.Account = true, savesNothing{}
				var says strings.Builder
				d.Says = &says
				if c.be != nil {
					p.Be(func() { c.be(d, p) })
				}
				own := regexp.MustCompile(`(?i)R5CT[12]`) // of either phone, a beginning of it too
				tools, called := d.Tools(), 0
				for _, tool := range tools {
					for _, args := range argumentsFor(t, tool.Input, apk) {
						if c.unseen && args[fakephone.Serial] != nil {
							continue
						}
						a := tool.Call(context.Background(), args)
						called++
						said := words(a)
						if tool.Name == "logs" && !a.Failed { // whose lines are the app's own, passed on as they are
							said, _, _ = strings.Cut(said, "\n")
						}
						if own.MatchString(said) {
							t.Errorf("%s %v:\n%s", tool.Name, args, said)
						}
					}
				}
				if called < 3*len(tools) {
					t.Errorf("%d calls of %d tools", called, len(tools))
				}
				if own.MatchString(says.String()) { // which the AI tool keeps
					t.Errorf("stderr:\n%s", says.String())
				}
				for _, e := range log.entries {
					if own.MatchString(e.Told + e.Device.ID + e.Device.Name + fmt.Sprint(e.Arguments["device"])) {
						t.Errorf("the record: %s, %v, %v", e.Told, e.Device, e.Arguments)
					}
				}
			})
		})
	}
}

// argumentsFor is what a tool is called with: nothing, what it needs, all it takes, and that with each name of the phone.
func argumentsFor(t *testing.T, schema json.RawMessage, apk string) []map[string]any {
	t.Helper()
	var s struct {
		Properties map[string]struct {
			Type string
			Enum []string
		}
		Required []string
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		t.Fatal(err)
	}
	known := map[string]any{"app": fakephone.Shop, "path": apk, "x": 200.0, "y": 300.0, "text": "ada", "find": "", "lines": 200.0, "from": nil, "to": nil, "id": "a1", "checks": nil, "secrets": nil}
	value := func(name string) any {
		if v, ok := known[name]; ok {
			return v
		}
		p := s.Properties[name]
		switch {
		case len(p.Enum) > 0:
			return p.Enum[0]
		case p.Type == "boolean":
			return true
		case p.Type == "string":
			return "words"
		case p.Type == "array":
			return []any{}
		}
		return 1.0
	}
	needed, all, byPlace := map[string]any{}, map[string]any{}, map[string]any{}
	for name := range s.Properties {
		if name != "device" {
			all[name] = value(name)
			byPlace[name] = value(name)
		}
	}
	for _, name := range s.Required {
		needed[name] = value(name)
	}
	delete(all, "x")
	delete(all, "y")
	delete(byPlace, "id")
	calls := []map[string]any{nil, needed, all, byPlace, {fakephone.Serial: true}}
	if _, takes := s.Properties["device"]; takes {
		for _, name := range []string{fakephone.Serial, phoneID, "R5CT19ZZZZZ"} {
			for _, args := range []map[string]any{needed, byPlace} {
				one := map[string]any{"device": name}
				for k, v := range args {
					one[k] = v
				}
				calls = append(calls, one)
			}
		}
	}
	return calls
}

// AN APP'S OWN LOG IS PASSED ON AS IT IS, and a picture has a grey box where the screen shows the serial.
func TestAnAppsOwnLogIsPassedOnAsItIs(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		said := "nth-running\n12-22 23:05:12.345 I/Shop( 1234): this is " + fakephone.Serial + "\n"
		d, _ := deskOver(t, to("pidof", said, nil)(p.Answer), whereabouts("linux"), false)
		works(t, d, "logs", map[string]any{"app": fakephone.Shop}, "Pixel 8, newest last:\napp| 23:05:12 I/Shop: this is "+fakephone.Serial)
	})
}

func TestAPictureDoesNotShowTheSerial(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, _ := deskOver(t, instead(`text="Sign in"`, `text="`+fakephone.Serial+`"`)(p.Answer), whereabouts("linux"), false)
		works(t, d, "devices", nil)
		works(t, d, "elements", nil, phoneID)
		tree := d.phones[phoneID].dev.(*droid).seen.tree
		if boxes := d.private(tree); len(boxes) < 2 { // the password's field, and this one
			t.Errorf("%d places are painted over", len(boxes))
		}
	})
}

func TestHidingAnID(t *testing.T) {
	for _, c := range []struct{ text, own, want string }{
		{"device 'R5CT10ABCDE' not found", "R5CT10ABCDE", "device 'ours' not found"},
		{"r5ct10abcde and xR5CT10ABCDEx", "R5CT10ABCDE", "ours and xoursx"},
		{"it said R5CT10…", "R5CT10ABCDE", "it said ours…"},
		{"it said R5C…", "R5CT10ABCDE", "it said R5C…"},
		{"a 1234 in 12345, 1234.", "1234", "a ours in 12345, ours."}, // a short one is in half the numbers of a screen
		{"192.168.1.20:5555 is not", "192.168.1.20:5555", "ours is not"},
		{"192a168b1c20:5555", "192.168.1.20:5555", "192a168b1c20:5555"},
		{"nothing", "", "nothing"},
	} {
		if got := Hide(c.text, c.own, "ours"); got != c.want {
			t.Errorf("%q without %q is %q, want %q", c.text, c.own, got, c.want)
		}
	}
}
