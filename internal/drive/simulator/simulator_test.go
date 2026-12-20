package simulator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

const (
	gettingReady  = "Getting ready: a small helper app is being built with your Xcode and put on iPhone 17. This takes about a minute, once. Then ask again."
	stillBuilding = "Still building the helper app. Ask again in half a minute."
	stillStarting = "The helper app is still starting on iPhone 17. Ask again in half a minute."
	sentHome      = "Starting the helper sent the simulator to its Home Screen. "
	home          = "iPhone 17, com.apple.springboard, 471x1024"
	homeList      = "a1 icon \"Shop Demo\" 239,220,341,328"
)

// timed runs a test in a time of its own, where a minute takes none.
func timed(t *testing.T, name string, test func(t *testing.T)) {
	t.Run(name, func(t *testing.T) { synctest.Test(t, test) })
}

func TestDevicesListsTheSimulatorsThatAreOpenAndSaysWhyThereIsNone(t *testing.T) {
	asked := map[string]any{"platform": "ios"}
	adas := ios.Device{UDID: "00008110-0000C0FFEE0000B2", Model: "iPhone of Ada", Connection: "USB"}
	const adasLine = "iPhone of Ada: an AI tool cannot use a real iPhone yet. It can use the iOS Simulator on this Mac."
	const noneOpen = "No iOS Simulator is open. Run this in a terminal: `open -a Simulator`. When its Home Screen shows, ask again."
	for _, c := range []struct {
		name    string
		open    []simhelper.Simulator
		closed  error
		iphones []ios.Device
		says    string
	}{
		{"one", []simhelper.Simulator{iPhone17}, nil, nil, udid + ": iPhone 17 (simulator), iOS 26.2, 1206x2622, ready"},
		{"two", []simhelper.Simulator{iPhone17, {UDID: other, Name: "iPad Air", IOS: "18.0"}}, nil, nil,
			other + ": iPad Air (simulator), iOS 18.0, 1206x2622, ready\n" + udid + ": iPhone 17 (simulator), iOS 26.2, 1206x2622, ready"},
		{"one, and a real iPhone", []simhelper.Simulator{iPhone17}, nil, []ios.Device{adas}, udid + ": iPhone 17 (simulator), iOS 26.2, 1206x2622, ready\n" + adasLine},
		{"no Xcode", nil, simhelper.ErrNoXcode, nil,
			"This Mac needs Xcode, Apple's free program that runs the iOS Simulator. Install it from the App Store, open it once, then ask again."},
		{"no iOS version", nil, simhelper.ErrNoIOS, nil,
			"Xcode has no iOS simulator yet. In Xcode, open Settings > Components and get an iOS version. Then ask again."},
		{"Xcode was never opened", nil, simhelper.ErrXcodeWaits, nil, "Xcode could not list its simulators. Open Xcode once, accept anything it asks, then ask again."},
		{"none open", nil, simhelper.ErrNoneOpen, nil, noneOpen},
		{"none open, and a real iPhone", nil, simhelper.ErrNoneOpen, []ios.Device{adas}, adasLine + "\n" + noneOpen},
		{"no Xcode, and an iPhone that does not trust this Mac", nil, simhelper.ErrNoXcode, []ios.Device{{UDID: adas.UDID, Connection: "USB"}},
			"The attached iPhone: an AI tool cannot use a real iPhone yet. It can use the iOS Simulator on this Mac.\n" + simhelper.ErrNoXcode.Error()},
		{"not a Mac", nil, simhelper.ErrNeedsAMac, nil, "iPhones and iOS simulators need a Mac. To see the Android phones here, call devices without platform."},
	} {
		t.Run(c.name, func(t *testing.T) {
			mac := newMac(t)
			mac.open, mac.closed = c.open, c.closed
			ai := at(t, mac, c.iphones...)
			ai.is("devices", asked, c.says)
			if len(c.open) == 0 { // and every other tool says the same, not only the one that lists them
				ai.is("elements", nil, c.says)
			}
			if told := mac.told(); told != "" {
				t.Errorf("listing them did: %s", told)
			}
		})
	}
}

func TestTheFirstMinute(t *testing.T) {
	timed(t, "the helper is built already", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		// EVERY PICTURE IS THE HELPER'S. One taken without it shows the last letter of a password as it is typed, so the first one waits too.
		ai.is("screen", nil, home+"\n"+sentHome+"Shop Demo is still running: open it with open_app.")
		if len(ai.images) != 1 || ai.took != 3*time.Second || mac.told() != "start on iPhone 17" {
			t.Errorf("%d pictures after %s: %s", len(ai.images), ai.took, mac.told())
		}
		ai.is("elements", nil, home+"\n"+homeList) // it is said once
		ai.is("apps", nil, "On iPhone 17:\ncom.example.notes (Notes)\ncom.example.shop-demo (Shop Demo)\n1 more came with the simulator; find one by a part of its name, such as settings.")
		ai.is("apps", map[string]any{"find": "settings"}, "On iPhone 17:\ncom.apple.Preferences (Settings)")
		ai.is("apps", map[string]any{"find": "maps"}, `No app on iPhone 17 has "maps" in its bundle id.`)
	})

	timed(t, "a build that outlives two calls", func(t *testing.T) {
		mac := newMac(t)
		mac.built, mac.buildTakes = false, 55*time.Second
		ai := at(t, mac)
		ai.is("screen", nil, gettingReady)
		if ai.took != buildWait {
			t.Errorf("it answered after %s", ai.took)
		}
		ai.is("elements", nil, stillBuilding)
		if said, failed := ai.call("elements", nil); failed || said != home+"\n"+sentHome+"Shop Demo is still running: open it with open_app.\n"+homeList {
			t.Errorf("the third call: %s", said)
		}
		if mac.told() != "build, start on iPhone 17" {
			t.Errorf("the Mac was told %s", mac.told())
		}
	})

	timed(t, "a build no call waits for goes on, and the helper is started after it", func(t *testing.T) {
		mac := newMac(t)
		mac.built, mac.buildTakes = false, 55*time.Second
		ai := at(t, mac)
		ai.is("elements", nil, gettingReady)
		time.Sleep(time.Minute)
		if mac.told() != "build, start on iPhone 17" {
			t.Errorf("the Mac was told %s", mac.told())
		}
		if _, failed := ai.call("elements", nil); failed || ai.took != 0 {
			t.Errorf("the next call took %s", ai.took)
		}
	})

	timed(t, "a build shorter than the wait is nobody's to hear of", func(t *testing.T) {
		mac := newMac(t)
		mac.built, mac.buildTakes = false, 10*time.Second
		ai := at(t, mac)
		if _, failed := ai.call("elements", nil); failed || ai.took != 13*time.Second {
			t.Errorf("it took %s", ai.took)
		}
	})

	timed(t, "a start that outlives a call", func(t *testing.T) {
		mac := newMac(t)
		mac.startTakes = time.Minute
		ai := at(t, mac)
		ai.is("elements", nil, stillStarting)
		if ai.took != readyWait || ai.took >= drive.AnswerWithin {
			t.Errorf("it answered after %s", ai.took)
		}
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, sentHome) || mac.told() != "start on iPhone 17" {
			t.Errorf("the second call: %s\n%s", said, mac.told())
		}
	})

	timed(t, "a build that fails is told once, and tried again", func(t *testing.T) {
		mac := newMac(t)
		mac.built, mac.buildTakes, mac.buildFails = false, 5*time.Second, &simhelper.BuildFailed{Reason: "no such thing"}
		ai := at(t, mac)
		const failed = "Your Xcode could not build the helper app. Open Xcode once, accept anything it asks, then ask again."
		ai.is("elements", nil, failed)
		mac.buildFails = nil
		if said, refused := ai.call("elements", nil); refused {
			t.Errorf("the next one: %s", said)
		}
		if mac.told() != "build, build, start on iPhone 17" {
			t.Errorf("the Mac was told %s", mac.told())
		}
	})

	timed(t, "a helper that stops twice as it starts", func(t *testing.T) {
		mac := newMac(t)
		mac.startFails = &simhelper.StoppedTwice{Simulator: "iPhone 17", Reason: "its process ended"}
		ai := at(t, mac)
		ai.is("elements", nil, "The helper app stopped twice as it was starting on iPhone 17. Restart the simulator (Device > Restart), then ask again.")
		mac.startFails = nil
		if said, refused := ai.call("elements", nil); refused {
			t.Errorf("the next one: %s", said)
		}
	})
}

// The answer after a start says what the start did, and which app to go back to when that is plain.
func TestTheHomeScreenIsSaidOnce(t *testing.T) {
	for _, c := range []struct {
		name     string
		running  []string
		readOnly bool
		next     string
	}{
		{"none of the person's apps runs", nil, false, "Open the app you want with open_app."},
		{"one does", []string{shop}, false, "Shop Demo is still running: open it with open_app."},
		{"two do", []string{shop, notes}, false, "Open the app you want with open_app."},
		{"one does, and nothing may be touched", []string{shop}, true, "Shop Demo is still running: ask the person to open it."},
		{"none does, and nothing may be touched", nil, true, "Ask the person to open the app they mean."},
	} {
		timed(t, c.name, func(t *testing.T) {
			mac := newMac(t)
			mac.running = c.running
			ai := at(t, mac)
			ai.desk.ReadOnly = c.readOnly
			ai.is("elements", nil, home+"\n"+sentHome+c.next+"\n"+homeList)
			ai.is("elements", nil, home+"\n"+strings.Replace(homeList, "a1", "b1", 1))
			for _, e := range ai.log {
				if e.Told != home {
					t.Errorf("the log has %q", e.Told)
				}
			}
		})
	}
	timed(t, "an answer that failed does not use it up", func(t *testing.T) {
		mac := newMac(t)
		mac.page = ""
		ai := at(t, mac)
		ai.is("elements", nil, "The elements of iPhone 17 could not be read: it gave no description of its screen. Call screen to see it, and tap by x and y.")
		mac.page = homeScreen
		if said, _ := ai.call("elements", nil); !strings.Contains(said, sentHome) {
			t.Errorf("the next answer: %s", said)
		}
	})
}

func TestAPasswordIsNeverReadOrShown(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = signIn
		ai := at(t, mac)
		ai.call("apps", nil)
		ai.call("elements", nil)
		ai.is("elements", nil, "iPhone 17, com.example.shop-demo, 471x1024\n"+
			"b1 field \"Email\" empty 37,214,434,240\nb2 password field \"Password\" = \"••••\" 37,277,434,301\nb3 button \"Sign in\" 19,380,452,441")
		// The helper's picture leaves a password out, and the field is painted over all the same.
		mac.typing = "the picture moves"
		if said, failed := ai.call("screen", nil); failed || len(ai.images) != 1 {
			t.Errorf("screen: %s", said)
		}
		if b, err := json.Marshal(ai.log); err != nil || strings.Contains(string(b), "•") {
			t.Errorf("the log holds what the field showed: %v", err)
		}
	})
}

// ── WHOSE THE SIMULATOR IS ───────────────────────────────────────────────────────────────────────────────────────────

func TestTheHelperIsTakenOffWhenTheSimulatorIsLetGo(t *testing.T) {
	timed(t, "after five minutes without use", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		held := 0
		ai.desk.Hold = func(id string) (func(), error) {
			if id != udid {
				t.Errorf("%s was held", id)
			}
			held++
			return func() { held-- }, nil
		}
		ai.call("elements", nil)
		time.Sleep(5*time.Minute - time.Second)
		synctest.Wait()
		if held != 1 || strings.Contains(mac.told(), "take off") {
			t.Fatalf("too soon: held %d, %s", held, mac.told())
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if held != 0 || mac.told() != "start on iPhone 17, take off the helper" {
			t.Fatalf("held %d, %s", held, mac.told())
		}
		if said, _ := ai.call("elements", nil); !strings.Contains(said, sentHome) || held != 1 {
			t.Errorf("used again: %s", said)
		}
	})
	timed(t, "as it was starting", func(t *testing.T) {
		mac := newMac(t)
		mac.startTakes = 10 * time.Minute
		ai := at(t, mac)
		ai.is("elements", nil, stillStarting)
		ai.desk.LetGo() // which waits until the start has ended
		if mac.helper != nil {
			t.Error("a helper was started after it")
		}
	})
	timed(t, "a build ends with the server", func(t *testing.T) {
		mac := newMac(t)
		mac.built, mac.buildTakes = false, 9*time.Minute
		ai := at(t, mac)
		ai.is("elements", nil, gettingReady)
		began := time.Now()
		ai.desk.LetGo()
		ai.driver.Close()
		if took := time.Since(began); took != 0 || mac.built {
			t.Errorf("it took %s", took)
		}
	})
}

func TestALeftoverHelperIsEndedWhenTheSimulatorIsFirstUsed(t *testing.T) {
	for _, tool := range []string{"elements", "screen", "apps", "logs"} {
		timed(t, tool, func(t *testing.T) {
			mac := newMac(t)
			mac.leftover = true
			ai := at(t, mac)
			ai.call("devices", map[string]any{"platform": "ios"})
			if mac.told() != "" {
				t.Errorf("listing took it: %s", mac.told())
			}
			args := map[string]any{}
			if tool == "logs" {
				args["app"] = shop
			}
			ai.call(tool, args)
			ai.call(tool, args)
			if told := mac.told(); !strings.HasPrefix(told, "take off a leftover helper") || strings.Count(told, "leftover") != 1 {
				t.Errorf("the Mac was told %s", told)
			}
		})
	}
}

func TestOneProgramHoldsASimulator(t *testing.T) {
	mac := newMac(t)
	mac.leftover = true
	ai := at(t, mac)
	ai.desk.Hold = func(string) (func(), error) { return nil, state.ErrPhoneHeld }
	said, failed := ai.call("elements", nil)
	if !failed || !regexp.MustCompile("^iPhone 17 is in use: .* connect, or another AI tool, holds it\\. Use another simulator, or ask the person to stop that one\\.$").MatchString(said) {
		t.Errorf("it says %s", said)
	}
	if mac.told() != "" {
		t.Errorf("the helper of whoever holds it was touched: %s", mac.told())
	}
}

// ── WHAT ELSE CAN HAPPEN ─────────────────────────────────────────────────────────────────────────────────────────────

func TestAHelperThatEndsIsStartedAgain(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		ai.call("elements", nil)
		mac.helper.die()
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, sentHome) || mac.told() != "start on iPhone 17, start on iPhone 17" {
			t.Errorf("%s\n%s", said, mac.told())
		}
	})
}

func TestASimulatorThatWasClosed(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.open = append(mac.open, simhelper.Simulator{UDID: other, Name: "iPad Air", IOS: "26.2"})
		ai := at(t, mac)
		ai.is("elements", nil, "More than one simulator is open. Say which with device: "+other+" (iPad Air), "+udid+" (iPhone 17).")
		ai.call("elements", map[string]any{"device": udid})
		mac.open = mac.open[1:]
		ai.is("elements", map[string]any{"device": udid}, `"`+udid+`" is not a simulator offered here, so nothing was done. Call devices with platform ios to see the ones that are.`)
	})
	timed(t, "as the helper started", func(t *testing.T) {
		mac := newMac(t)
		mac.startFails = errors.New("Unable to lookup in current state: Shutdown")
		ai := at(t, mac)
		go func() {
			time.Sleep(time.Second)
			mac.mu.Lock()
			defer mac.mu.Unlock()
			mac.open, mac.closed = nil, simhelper.ErrNoneOpen
		}()
		ai.is("elements", nil, "iPhone 17 is no longer open. Ask the person to open it again, then call devices with platform ios.")
	})
}

func TestNothingIsTouched(t *testing.T) {
	mac := newMac(t)
	ai := at(t, mac)
	ai.desk.AppChanges = true
	for tool, args := range map[string]map[string]any{
		"tap": {"x": 1.0, "y": 1.0}, "long_press": {"x": 1.0, "y": 1.0}, "type": {"text": "a"}, "scroll": {"direction": "down"}, "press": {"key": "home"},
		"open_app": {"app": shop}, "stop_app": {"app": shop}, "install": {"path": "/tmp/a.app"}, "uninstall": {"app": shop}, "clear_data": {"app": shop},
	} {
		if said, failed := ai.call(tool, args); !failed || said != "This agent can only look at an iOS simulator yet, so nothing was done. Ask the person to do this step on the simulator." {
			t.Errorf("%s says %s", tool, said)
		}
	}
	if mac.told() != "" {
		t.Errorf("the Mac was told %s", mac.told())
	}
}

func TestAQuestionOfTheSystemsIsNamed(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = page(springboard, one("Alert", `label="“Shop Demo” Would Like to Send You Notifications" x="41" y="344" width="320" height="214"`))
		ai := at(t, mac)
		ai.call("elements", nil)
		if said, _ := ai.call("elements", nil); !strings.Contains(said, "\niOS is asking the person something: \"“Shop Demo” Would Like to Send You Notifications\".\n") {
			t.Errorf("it says %s", said)
		}
	})
}

// An app that is smaller than the screen, or drawn larger by a setting of the simulator's, has its places in the picture's pixels all the same.
func TestPlacesAreThePicturesWhateverSizeTheAppIs(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		mac.page = strings.Replace(homeScreen, `width="402" height="874"`, `width="874" height="402"`, 1) // on its side, where the stand-in's picture is not
		if said, _ := ai.call("elements", nil); !strings.HasPrefix(said, "iPhone 17, com.apple.springboard, 1024x471\n") {
			t.Errorf("turned: %s", said)
		}
		mac.page = strings.Replace(page(springboard, one("Icon", `label="Shop Demo" x="100" y="188" width="50" height="40"`)), `width="402" height="874"`, `width="201" height="437"`, 1)
		if said, _ := ai.call("elements", nil); said != home+"\nb1 icon \"Shop Demo\" 234,441,351,534" {
			t.Errorf("drawn twice as large: %s", said)
		}
	})
}

// ── AN APP'S LOG ─────────────────────────────────────────────────────────────────────────────────────────────────────

func TestLogsAreTheAppsOwnProcess(t *testing.T) {
	line := func(pid int, kind, category, words string) string {
		b, _ := json.Marshal(map[string]any{"timestamp": "2026-12-20 18:48:56.123456+0100", "messageType": kind, "processID": pid, "category": category, "eventMessage": words})
		return string(b) + "\n"
	}
	mac := newMac(t)
	mac.log = line(4242, "Default", "", "added  tray 3") + line(99, "Default", "", "typed hunter2") + line(4242, "Error", "cart", "no such tray") +
		line(4242, "Default", "", "") + `{"count":4,"finished":1}` + "\n"
	ai := at(t, mac)
	ai.is("logs", map[string]any{"app": shop}, shop+" on iPhone 17, newest last:\n18:48:56 added tray 3\n18:48:56 error [cart] no such tray")
	ai.is("logs", map[string]any{"app": shop, "errors": true, "lines": 1.0}, shop+" on iPhone 17, newest last:\n18:48:56 error [cart] no such tray")
	const which = "processIdentifier == 4242 AND eventType == logEvent AND NOT subsystem BEGINSWITH 'com.apple.'"
	if mac.told() != which+", "+which+" AND messageType IN {16, 17}" {
		t.Errorf("the log was asked for %s", mac.told())
	}
	mac.log = ""
	ai.is("logs", map[string]any{"app": shop}, shop+" is running on iPhone 17 and has logged nothing lately.")
	ai.is("logs", map[string]any{"app": notes}, notes+" is not running on iPhone 17, and no crash of it is kept. Open it first.")
	for _, not := range []string{"Shop Demo", "shop", "com.example.shop'", "com.example.shop demo", "-com.example", "com..example"} {
		ai.is("logs", map[string]any{"app": not}, fmt.Sprintf("%q is not a bundle id, which looks like com.example.shop. Call apps to see them.", not))
	}
}

func TestTheLastCrashIsThisSimulators(t *testing.T) {
	mac := newMac(t)
	ai := at(t, mac)
	report := func(name, app, on, words string, age time.Duration) {
		t.Helper()
		path := filepath.Join(ai.driver.Crashes, name)
		text := `{"app_name":"ShopDemo","timestamp":"2026-12-20 18:48:56.00 +0100","bundleID":"` + app + `"}` + "\n" +
			`{"procPath":"\/Users\/USER\/Library\/Developer\/CoreSimulator\/Devices\/` + on + `\/data\/ShopDemo","exception":{"type":"EXC_CRASH","signal":"SIGABRT"},` +
			`"asi":{"libswiftCore.dylib":["` + words + `"]},"faultingThread":1,"threads":[{},{"frames":[{"symbol":"fail","imageIndex":0},` +
			`{"symbol":"Cart.add","sourceFile":"Cart.swift","sourceLine":12,"imageIndex":1}]}],"usedImages":[{"name":"libswiftCore.dylib"},{"name":"ShopDemo"}]}`
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	report("a.ips", notes, udid, "an older one", time.Hour)
	report("b.ips", notes, udid, "the cart was empty", time.Minute)
	report("c.ips", notes, other, "another simulator's", 0)
	report("d.ips", "com.example.other", udid, "another app's", 0)
	if err := os.WriteFile(filepath.Join(ai.driver.Crashes, "e.ips"), []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ai.is("logs", map[string]any{"app": notes}, notes+" is not running on iPhone 17. Its last crash:\n2026-12-20 18:48:56 crashed: EXC_CRASH, SIGABRT\n"+
		"the cart was empty\nat libswiftCore.dylib fail\nat ShopDemo Cart.add (Cart.swift:12)")
}

// ── BESIDE ANOTHER PLATFORM ──────────────────────────────────────────────────────────────────────────────────────────

func TestWhatTheAIToolIsTold(t *testing.T) {
	if n := len(Instructions); n > 512 {
		t.Errorf("it is %d characters, and Codex reads 512", n)
	}
	// The design's rule for the words: nothing only a programmer of this agent knows.
	var all []string
	d := &Driver{}
	w := d.Words()
	all = append(all, Instructions, lookOnly, needsMac, w.NoDevice, w.NotFound, w.Unheard, w.Back, w.Restart, gettingReady, stillBuilding, stillStarting, sentHome,
		simhelper.ErrNoXcode.Error(), simhelper.ErrNoIOS.Error(), simhelper.ErrNoneOpen.Error(), simhelper.ErrXcodeWaits.Error(),
		(&simhelper.BuildFailed{}).Error(), (&simhelper.StoppedTwice{}).Error())
	for _, words := range all {
		if bad := regexp.MustCompile(`(?i)simctl|webdriveragent|\bwda\b|\bport\b|\bkey\b|sudo|xctrunner`).FindString(words); bad != "" {
			t.Errorf("%q names %s", words, bad)
		}
	}
	var _ drive.Driver = d
	if !d.IsApp("com.example.shop-demo") || d.IsApp(strings.Repeat("a.", 100)+"a") {
		t.Error("what is a bundle id")
	}
	if err := d.Explain("iPhone 17", fmt.Errorf("a wrapped one: %w", context.DeadlineExceeded)); err != nil {
		t.Errorf("an error it knows nothing of is explained: %v", err)
	}
}
