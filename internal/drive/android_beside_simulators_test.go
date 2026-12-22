package drive_test

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

const simulatorID = "11111111-2222-3333-4444-555555555555"

// openMac is a Mac with one simulator open, of which nothing more is asked here than what it is and which apps it has.
type openMac struct{ simulator.Mac }

func (openMac) Open(context.Context) ([]simhelper.Simulator, error) {
	return []simhelper.Simulator{{UDID: simulatorID, Name: "iPhone 17", IOS: "26.2"}}, nil
}
func (openMac) Sweep(context.Context, simhelper.Simulator) (bool, error) { return false, nil }
func (openMac) Simctl(_ context.Context, args ...string) ([]byte, error) {
	if args[0] == "listapps" {
		return []byte(`{ "com.example.shop-demo" = { ApplicationType = User; }; }`), nil
	}
	return nil, errors.New("not asked here")
}

// beside is a computer whose Android side answers so, with a simulator open on it or without.
func beside(t *testing.T, o inventory.Outcome, simulators bool, only ...string) *talk {
	d := &drive.Desk{Driver: &drive.Android{
		Ask: func(context.Context, android.Question) ([]byte, error) {
			return []byte("package:com.example.mail\n"), nil
		},
		Probe:        func(context.Context) inventory.Outcome { return o },
		StillOffered: func(context.Context, string) (bool, error) { return true, nil }, Now: time.Now,
		Computer: func() android.Where {
			return android.Where{System: "linux", Getenv: func(string) string { return "" }, IsFile: func(string) bool { return false },
				LookPath: func(string) (string, error) { return "", errors.New("not found") }}
		}},
		Hold: func(string) (func(), error) { return func() {}, nil }, Now: time.Now, Only: only}
	if simulators {
		d.Also = []drive.Driver{&simulator.Driver{Mac: openMac{}}}
	}
	t.Cleanup(d.LetGo)
	return &talk{T: t, desk: d}
}

// WITHOUT platform, devices SAYS WHAT IT SAID, whatever simulators run. (What that was, the records of 0.8.1 hold.)
func TestWithoutPlatformDevicesIsAndroidsAlone(t *testing.T) {
	phone := inventory.Offerable{ID: "R5CT10ABCDE", Model: "Pixel 8", OsVersion: "16"}
	for name, o := range map[string]inventory.Outcome{
		"a phone":          inventory.Answered(inventory.Android, []inventory.Offerable{phone}, nil),
		"none":             inventory.Answered(inventory.Android, nil, nil),
		"one that asks":    inventory.Answered(inventory.Android, nil, []inventory.Unusable{inventory.NewUnusable("R5CT10ABCDE", "unauthorized", "tap Allow")}),
		"adb did not work": inventory.CouldNotAsk(inventory.Android, "adb answered nothing", "Restart the computer."),
	} {
		was, _ := said(beside(t, o, false), "devices", nil)
		for _, args := range []map[string]any{nil, {}, {"platform": nil}, {"platform": "android"}} {
			if is, _ := said(beside(t, o, true), "devices", args); is != was || strings.Contains(is, "iPhone") {
				t.Errorf("%s, %v:\n%s\nwant\n%s", name, args, is, was)
			}
		}
		if is, failed := said(beside(t, o, true), "devices", map[string]any{"platform": "ios"}); failed || is != simulatorID+": iPhone 17 (simulator), iOS 26.2, ready" {
			t.Errorf("%s, asked for iOS: %s", name, is)
		}
	}
}

func said(ai *talk, name string, args map[string]any) (string, bool) {
	for _, tool := range ai.desk.Tools() {
		if tool.Name == name {
			a := tool.Call(ai.Context(), args)
			return a.Content[0].Text, a.Failed
		}
	}
	ai.Fatalf("there is no tool %s", name)
	return "", false
}

// A call that names no device is about the platform the AI tool asked devices for last, and one that names a device is about that one.
func TestACallIsAboutThePlatformLastAskedFor(t *testing.T) {
	ai := beside(t, inventory.Answered(inventory.Android, []inventory.Offerable{{ID: "R5CT10ABCDE", Model: "Pixel 8"}}, nil), true)
	ios := map[string]any{"platform": "ios"}
	ai.call("apps", nil, false, "Pixel 8")
	ai.call("devices", ios, false, "iPhone 17")
	ai.call("apps", nil, false, "On iPhone 17:\ncom.example.shop-demo")
	ai.call("apps", map[string]any{"device": "R5CT10ABCDE"}, false, "Pixel 8")
	ai.call("apps", nil, false, "On iPhone 17")
	ai.call("devices", nil, false, "Pixel 8")
	ai.call("apps", nil, false, "Pixel 8")
	ai.call("apps", map[string]any{"device": simulatorID}, false, "On iPhone 17")
	ai.call("devices", map[string]any{"platform": "windows"}, true, "devices: platform must be one of android, ios.")
}

// --device may name a simulator, and then the AI tool is at that one alone.
func TestAnAIToolSetUpForOneSimulator(t *testing.T) {
	none := inventory.Answered(inventory.Android, nil, nil)
	ai := beside(t, none, true, simulatorID)
	ai.call("apps", nil, false, "On iPhone 17")
	ai.call("devices", nil, false, "iPhone 17 (simulator)")
	ai.call("devices", map[string]any{"platform": "android"}, false,
		"This AI tool was set up for "+simulatorID+" alone, so it uses no phone. To change that, ask the person to set it up again without --device.")

	ai = beside(t, none, true, "R5CT10ABCDE")
	ai.call("devices", map[string]any{"platform": "ios"}, false,
		"This AI tool was set up for android-747ec4f2 alone, so it uses no iPhone or simulator. To change that, ask the person to set it up again without --device.")
	ai.call("apps", map[string]any{"device": simulatorID}, true, "is not a simulator offered here")

	gone := "22222222-2222-3333-4444-555555555555"
	ai = beside(t, none, true, gone)
	ai.call("devices", nil, false, gone+": was not found, and this AI tool was set up for that simulator alone. Ask the person to open it in Device Hub, or in the Simulator app on an older Xcode, then ask again.")
}

// cabledPhones is one real iPhone on the Mac's cable, ready.
type cabledPhones struct{ simulator.IPhones }

const iPhonesOwn = "00008110-0000C0FFEE0000B2"

func (cabledPhones) Phones(context.Context) ([]simhelper.Phone, error) {
	return []simhelper.Phone{{UDID: iPhonesOwn, Name: "Ada's iPhone", IOS: "27.2", Trusts: true, DeveloperMode: true}}, nil
}
func (cabledPhones) PhoneReady(context.Context, simhelper.Phone) error { return nil }
func (cabledPhones) Devicectl(context.Context) (wda.Runner, error) {
	return nil, errors.New("not here")
}
func (cabledPhones) OnTheCable(string) (bool, error) { return true, nil }

// FOUR SIDE BY SIDE: a phone and an iPhone have an id of ours, an emulator and a simulator keep theirs, and each is claimed by its own.
func TestFourKindsSideBySideKeepTheirIDs(t *testing.T) {
	const serial = "R5CT10ABCDE"
	ai := beside(t, inventory.Answered(inventory.Android, []inventory.Offerable{{ID: serial, Model: "Pixel 8"}, {ID: "emulator-5554", Model: "sdk", Emulator: true}}, nil), false)
	ios := &simulator.Driver{Mac: openMac{}, IPhones: cabledPhones{}}
	droids := ai.desk.Driver.(*drive.Android)
	var held, adb []string
	ai.desk.Also = []drive.Driver{ios}
	ai.desk.Hold = droids.Hold(ios.Hold(func(id string) (func(), error) { held = append(held, id); return func() {}, nil }))
	ask := droids.Ask
	droids.Ask = func(ctx context.Context, q android.Question) ([]byte, error) {
		adb = append(adb, q.Args[1])
		return ask(ctx, q)
	}
	phone, iPhone := droids.IDOf(serial), ios.IDOf(iPhonesOwn)
	if !strings.HasPrefix(phone, "android-") || !strings.HasPrefix(iPhone, "iphone-") {
		t.Fatalf("%s and %s", phone, iPhone)
	}
	if said, _ := said(ai, "devices", nil); !strings.HasPrefix(said, phone+": Pixel 8, ") || !strings.Contains(said, "\nemulator-5554: sdk (emulator), ") {
		t.Errorf("the Android ones are %s", said)
	}
	if said, _ := said(ai, "devices", map[string]any{"platform": "ios"}); !strings.Contains(said, iPhone+": Ada's iPhone (real iPhone)") || !strings.Contains(said, simulatorID+": iPhone 17 (simulator)") {
		t.Errorf("the others are %s", said)
	}
	for _, one := range []string{phone, serial, "emulator-5554", simulatorID} {
		ai.call("apps", map[string]any{"device": one}, false)
	}
	if want := []string{serial, "emulator-5554", simulatorID}; !slices.Equal(held, want) {
		t.Errorf("held %v, want %v", held, want)
	}
	for _, one := range adb {
		if one != serial && one != "emulator-5554" {
			t.Errorf("adb was asked of %s", one)
		}
	}
	if all := ai.heard.String(); strings.Contains(all, serial) || strings.Contains(all, iPhonesOwn) {
		t.Errorf("an own id was told:\n%s", all)
	}
}

// The one argument more is there only where there is something to choose. Nothing else of the list is another.
func TestPlatformIsAnArgumentWhereThereAreTwo(t *testing.T) {
	list := func(d *drive.Desk) (tools []string) {
		for _, tool := range d.Tools() {
			tools = append(tools, tool.Name+" "+tool.Description+" "+string(tool.Input))
		}
		return tools
	}
	one, two := list(&drive.Desk{AppChanges: true}), list(&drive.Desk{AppChanges: true, Also: []drive.Driver{&simulator.Driver{}}})
	const want = `"platform":{"type":"string","enum":["android","ios"],"description":"ios: the iPhones and iOS simulators of this Mac; use it when the person means an iPhone, an iPad or a simulator. Left out: Android."}`
	if len(one) != len(two) || strings.Contains(one[0], "platform") || !strings.Contains(two[0], want) {
		t.Fatalf("devices is\n%s\nand\n%s", one[0], two[0])
	}
	// Where both are offered, the words that are Android's alone say so, or say what holds for both: an app is no package there.
	others := []string{"type", "apps", "open_app", "stop_app", "logs", "install", "uninstall", "clear_data"}
	for i := range one[1:] {
		name, _, _ := strings.Cut(one[i+1], " ")
		if one[i+1] != two[i+1] && !slices.Contains(others, name) {
			t.Errorf("%s is another", one[i+1])
		}
		if one[i+1] == two[i+1] && slices.Contains(others, name) {
			t.Errorf("%s is the same", name)
		}
		if bad := regexp.MustCompile(`(?i:package|\.apk file from)|\. Plain English keyboard`).FindString(two[i+1]); bad != "" {
			t.Errorf("with both, %s says %q", name, bad)
		}
	}
}
