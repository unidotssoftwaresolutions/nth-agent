package simulator

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

const (
	adasHome  = "Ada's iPhone, com.apple.springboard, 471x1024"
	sentThere = "Starting the helper sent the iPhone to its Home Screen. "
	outAgain  = "Ada's iPhone is not on the cable any more. Ask the person to connect it again, then call elements and go on."
	isLocked  = "Ada's iPhone is locked behind its code. Ask the person to unlock it on the phone, then try again."
	setIt     = "Ask the person to run this in Terminal, then ask again: nth-agent setup-ios"
)

var adasID = IDOf(adasUDID)

// ── THE FIRST MINUTE ─────────────────────────────────────────────────────────────────────────────────────────────────

func TestWhatIsOnMyIPhonesScreen(t *testing.T) {
	timed(t, "it is the only device", func(t *testing.T) {
		phone := adas(t)
		ai := withPhones(t, phone)
		ai.is("devices", map[string]any{"platform": "ios"}, adasID+": Ada's iPhone (real iPhone), iOS 27.2, ready")
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, adasHome) || !strings.Contains(said, strings.TrimSpace(sentThere)) {
			t.Errorf("elements says %s", said)
		}
		if told := phone.told(); told != "start on Ada's iPhone" { // nothing was built, and nothing else touched
			t.Errorf("the iPhone was told %s", told)
		}
		// The notice is not said again, not even when the helper has to be started again.
		phone.helper.die()
		if said, failed := ai.call("elements", nil); failed || strings.Contains(said, "Starting the helper") {
			t.Errorf("the second time it says %s", said)
		}
	})
	timed(t, "it was never set up", func(t *testing.T) {
		phone := adas(t)
		phone.notReady = &simhelper.NotSetUp{Says: "Ada's iPhone needs a small helper app first."}
		ai := withPhones(t, phone)
		line := adasID + ": Ada's iPhone needs a small helper app first. " + setIt + "\nNo simulator is open."
		ai.is("devices", map[string]any{"platform": "ios"}, line)
		if said, failed := ai.call("elements", map[string]any{"device": adasID}); !failed || !strings.Contains(said, setIt) {
			t.Errorf("elements says %s", said)
		}
		if told := phone.told(); told != "" {
			t.Errorf("the iPhone was told %s", told)
		}
	})
}

func TestAnIPhoneThatWaitsSaysItsOneStep(t *testing.T) {
	for _, c := range []struct {
		name  string
		about func(*aPhone)
		says  string
	}{
		{"it is too old", func(p *aPhone) { p.about.IOS = "16.7" }, ": Ada's iPhone has iOS 16.7, and this needs iOS 17 or later. Update it in Settings > General > Software Update, or use another iPhone. Then ask again."},
		{"it does not trust this Mac", func(p *aPhone) { p.about.Trusts = false }, ", Ada's iPhone: This iPhone does not trust this Mac yet. Unlock it, tap Trust and enter its code. If it does not ask, pull the cable out and connect it again. Then ask again."},
		{"it does, and Xcode has not noticed", func(p *aPhone) { p.about.Unnoticed = true }, ", Ada's iPhone: This iPhone trusts this Mac, but Xcode has not noticed it yet. Keep the iPhone unlocked, pull the cable out and connect it again. Then ask again."},
		{"Developer Mode is off", func(p *aPhone) { p.about.DeveloperMode = false }, ", Ada's iPhone: Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts. After that, unlock it and confirm. Then ask again."},
		{"the helper ran out", func(p *aPhone) {
			p.notReady = &simhelper.NotSetUp{Says: "The helper app on Ada's iPhone has expired. With a free Apple account that happens after 7 days."}
		}, ": The helper app on Ada's iPhone has expired. With a free Apple account that happens after 7 days. " + setIt},
		{"it did not answer", func(p *aPhone) { p.notReady = errors.New("devicectl ended with 1") }, ", Ada's iPhone: It could not be read. Ask the person to unlock it and to connect its cable again, then ask again."},
	} {
		timed(t, c.name, func(t *testing.T) {
			phone := adas(t)
			c.about(phone)
			withPhones(t, phone).is("devices", map[string]any{"platform": "ios"}, adasID+c.says+"\nNo simulator is open.")
		})
	}
}

func TestWhichDeviceIsMeantIsNeverGuessed(t *testing.T) {
	both := func(t *testing.T, phones ...*aPhone) *talk {
		return at(t, newMac(t), &somebodysPhones{t: t, phones: phones})
	}
	timed(t, "an iPhone and a simulator", func(t *testing.T) {
		phone := adas(t)
		ai := both(t, phone)
		ai.is("devices", map[string]any{"platform": "ios"}, adasID+": Ada's iPhone (real iPhone), iOS 27.2, ready\n"+udid+": iPhone 17 (simulator), iOS 26.2, 1206x2622, ready\n"+
			"Ask the person which one they mean, unless they said so, and give its id as device.")
		ai.is("elements", nil, "More than one iPhone or simulator is ready. Ask the person which one they mean, unless they said so, and say it with device: "+
			adasID+" (Ada's iPhone, an iPhone), "+udid+" (iPhone 17, a simulator).")
		if phone.told() != "" {
			t.Errorf("the iPhone was told %s", phone.told())
		}
		if said, failed := ai.call("elements", map[string]any{"device": udid}); failed || !strings.Contains(said, home) {
			t.Errorf("the simulator says %s", said)
		}
		if said, failed := ai.call("elements", map[string]any{"device": adasID}); failed || !strings.Contains(said, adasHome) {
			t.Errorf("the iPhone says %s", said)
		}
	})
	timed(t, "two iPhones", func(t *testing.T) {
		ai := withPhones(t, phoneOf(t, "Office iPhone", officeUDID), adas(t))
		ai.is("elements", nil, "More than one iPhone is connected. Say which with device: "+adasID+" (Ada's iPhone), "+IDOf(officeUDID)+" (Office iPhone).")
	})
	timed(t, "a simulator, and an iPhone that is not ready", func(t *testing.T) {
		phone := adas(t)
		phone.about.Trusts = false
		ai := both(t, phone)
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, home) {
			t.Errorf("elements says %s", said)
		}
	})
	timed(t, "neither", func(t *testing.T) { withPhones(t).is("elements", nil, noneHere) })
}

// THE IPHONE'S OWN ID GOES TO NOBODY: not to the AI tool, and not to the session's log.
func TestTheIPhonesOwnIDIsTold(t *testing.T) {
	timed(t, "nowhere", func(t *testing.T) {
		ai := inTheShop(t, adas(t))
		var all []string
		for _, name := range []string{"devices", "elements", "apps", "screen"} {
			said, _ := ai.call(name, map[string]any{"platform": "ios"})
			all = append(all, said)
		}
		all = append(all, fmt.Sprintf("%+v", []sessionlog.Entry(ai.log)))
		if strings.Contains(strings.Join(all, "\n"), adasUDID) {
			t.Error("the iPhone's own id was told")
		}
	})
	if IDOf(strings.ToLower(adasUDID)) != adasID || IDOf(udid) != udid || IDOf("emulator-5554") != "emulator-5554" {
		t.Error("an id is made of an iPhone's own alone, however it is written")
	}
	d := &Driver{known: map[string]simhelper.Phone{adasID: {UDID: adasUDID}}}
	var held []string
	hold := d.Hold(func(id string) (func(), error) { held = append(held, id); return func() {}, nil })
	_, _ = hold(adasID)
	_, _ = hold(udid)
	if fmt.Sprint(held) != fmt.Sprint([]string{adasUDID, udid}) { // the claim every other command of this agent makes
		t.Errorf("held %v", held)
	}
}

// ── LOCKED, AND THE CABLE ────────────────────────────────────────────────────────────────────────────────────────────

func TestALockedIPhone(t *testing.T) {
	timed(t, "before the start", func(t *testing.T) {
		phone := adas(t)
		phone.behind, phone.locked = true, true
		withPhones(t, phone).is("elements", nil, isLocked)
		if phone.told() != "" {
			t.Errorf("the iPhone was told %s", phone.told())
		}
	})
	timed(t, "in the middle", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.change(func() { phone.behind, phone.locked = true, true })
		for _, call := range []struct {
			name string
			args map[string]any
		}{{"tap", map[string]any{"id": "a3"}}, {"elements", nil}, {"screen", nil}, {"open_app", map[string]any{"app": shop}}} {
			said, failed := ai.call(call.name, call.args)
			if !strings.Contains(said, "is locked behind its code. Ask the person to unlock it") || len(ai.images) != 0 || strings.Contains(said, "Sign in") {
				t.Errorf("%s says %s (failed %v, %d pictures)", call.name, said, failed, len(ai.images))
			}
		}
		if said, _ := ai.call("press", map[string]any{"key": "wake"}); said != "Only the person can wake Ada's iPhone. Ask them to unlock it, then try again." {
			t.Errorf("wake says %s", said)
		}
		if told := phone.told(); told != "" { // the helper is left running, and nothing was touched
			t.Errorf("the iPhone was told %s", told)
		}
		phone.change(func() { phone.behind, phone.locked = false, false })
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, "Sign in") {
			t.Errorf("unlocked, elements says %s", said)
		}
	})
}

func TestACableThatIsOutIsAPause(t *testing.T) {
	timed(t, "between two calls", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.cable(true)
		ai.is("elements", nil, outAgain)
		ai.is("tap", map[string]any{"id": "a3"}, outAgain)
		ai.is("logs", map[string]any{"app": shop}, outAgain)
		time.Sleep(time.Minute)
		phone.cable(false)
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, "Sign in") || strings.Contains(said, "Starting the helper") {
			t.Errorf("back again, elements says %s", said)
		}
		if told := phone.told(); told != "" { // the same helper, and nothing was started again
			t.Errorf("the iPhone was told %s", told)
		}
	})
	timed(t, "in the middle of an act", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.change(func() { phone.slow = true })
		go func() { time.Sleep(time.Second); phone.cable(true); phone.change(func() { phone.slow = false }) }()
		if said, failed := ai.call("tap", map[string]any{"id": "a3"}); !failed || strings.Contains(said, "127.0.0.1") {
			t.Errorf("tap says %s", said)
		}
		ai.is("elements", nil, outAgain)
		phone.cable(false)
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, "Sign in") {
			t.Errorf("back again, elements says %s", said)
		}
	})
	timed(t, "a helper that does not answer names no address", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.change(func() { phone.cut = true })
		ai.is("elements", nil, "The helper app on Ada's iPhone gave no answer. Call elements to see where the screen is, then go on.")
	})
}

func TestAKilledHelperIsStartedAgain(t *testing.T) {
	timed(t, "killed", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.helper.die()
		if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, adasHome) {
			t.Errorf("elements says %s", said)
		}
		if told := phone.told(); told != "start on Ada's iPhone" {
			t.Errorf("the iPhone was told %s", told)
		}
	})
}

func TestTheHelperIsStoppedAndStaysWhenTheIPhoneIsLetGo(t *testing.T) {
	timed(t, "after five idle minutes", func(t *testing.T) {
		phone := adas(t)
		inTheShop(t, phone)
		time.Sleep(4 * time.Minute)
		synctest.Wait()
		if told := phone.told(); told != "" {
			t.Errorf("after four minutes it was told %s", told)
		}
		time.Sleep(61 * time.Second)
		synctest.Wait()
		if told := phone.told(); told != "stop the helper" {
			t.Errorf("after five minutes it was told %s", told)
		}
	})
	timed(t, "when the AI tool closes", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		ai.desk.LetGo()
		if told := phone.told(); told != "stop the helper" {
			t.Errorf("it was told %s", told)
		}
	})
}

// ── APPS ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheAppsOfAnIPhone(t *testing.T) {
	timed(t, "without the helper", func(t *testing.T) {
		phone := adas(t)
		ai := withPhones(t, phone)
		said, failed := ai.call("apps", nil)
		if failed || !strings.Contains(said, shop) || !strings.Contains(said, notes) || strings.Contains(said, "nthcase") || strings.Contains(said, "WebDriver") {
			t.Errorf("apps says %s", said)
		}
		for name, args := range map[string]map[string]any{"open_app": {"app": itsOwn}, "stop_app": {"app": itsOwn}} {
			if said, failed := ai.call(name, args); !failed || strings.Contains(phone.told(), itsOwn) {
				t.Errorf("%s says %s", name, said)
			}
		}
		ai.desk.AppChanges = true
		if said, failed := ai.call("uninstall", map[string]any{"app": itsOwn}); !failed || strings.Contains(phone.told(), "uninstall") {
			t.Errorf("uninstall says %s", said)
		}
	})
	timed(t, "one is opened, stopped and removed by its whole id", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		ai.desk.AppChanges = true
		ai.call("stop_app", map[string]any{"app": shop})
		ai.call("uninstall", map[string]any{"app": shop})
		if told := phone.told(); told != "end "+shop+", uninstall "+shop {
			t.Errorf("the iPhone was told %s", told)
		}
		if said, failed := ai.call("uninstall", map[string]any{"app": settings}); !failed || !strings.Contains(said, "not an app the person installed") {
			t.Errorf("uninstall says %s", said)
		}
		ai.is("clear_data", map[string]any{"app": shop}, clearData)
	})
	timed(t, "one whose maker is not trusted", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.change(func() { phone.refuses, phone.code = "process launch", 3 })
		if said, _ := ai.call("open_app", map[string]any{"app": notes}); said != fmt.Sprintf(untrusted, notes) {
			t.Errorf("open_app says %s", said)
		}
		phone.change(func() { phone.code = 99 })
		if said, _ := ai.call("open_app", map[string]any{"app": notes}); said != fmt.Sprintf(notDone, "Ada's iPhone") {
			t.Errorf("open_app says %s", said)
		}
	})
}

func TestWhatAnIPhoneIsNotAskedWithoutTheFlags(t *testing.T) {
	timed(t, "flags", func(t *testing.T) {
		ai := withPhones(t, adas(t))
		has := func(name string) bool {
			for _, tool := range ai.desk.Tools() {
				if tool.Name == name {
					return true
				}
			}
			return false
		}
		if has("install") || has("uninstall") || !has("tap") {
			t.Error("without a flag the tools are others")
		}
		ai.desk.ReadOnly = true
		if has("tap") || has("open_app") || !has("elements") || !has("logs") {
			t.Error("read-only tools are others")
		}
	})
}

// ── THE LOG AND THE CRASHES ──────────────────────────────────────────────────────────────────────────────────────────

func TestTheLogOfAnIPhoneIsHeardLive(t *testing.T) {
	when := time.Date(2026, 12, 22, 10, 11, 12, 0, time.Local)
	timed(t, "from open_app on", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		synctest.Wait()
		ai.is("logs", map[string]any{"app": shop}, "No such line of "+shop+" was heard on Ada's iPhone yet: an iPhone's log is read only as it is written. Do the step again, then call logs.")
		phone.says(shop, ios.Line{At: when, Words: "added  tray 3"})
		phone.says(shop, ios.Line{At: when, Words: "a library's own", Subsystem: "com.apple.UIKit"})
		phone.says(shop, ios.Line{At: when, Wrong: "error", Category: "cart", Words: "no such tray"})
		synctest.Wait()
		ai.is("logs", map[string]any{"app": shop}, shop+" on Ada's iPhone, newest last:\napp| 10:11:12 added tray 3\napp| 10:11:12 error [cart] no such tray")
		ai.is("logs", map[string]any{"app": shop, "errors": true}, shop+" on Ada's iPhone, newest last:\napp| 10:11:12 error [cart] no such tray")
		// The cable: what was heard stays, and it is listened to again.
		phone.cable(true)
		time.Sleep(10 * time.Second)
		phone.cable(false)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if !phone.says(shop, ios.Line{At: when, Words: "back"}) {
			t.Error("it is not listened to again")
		}
		synctest.Wait()
		if said, _ := ai.call("logs", map[string]any{"app": shop, "lines": 1.0}); !strings.HasSuffix(said, "10:11:12 back") {
			t.Errorf("logs says %s", said)
		}
	})
	timed(t, "a secret is masked", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		ai.call("type", map[string]any{"id": "a2", "text": "hunter2!", "secret": true})
		synctest.Wait()
		phone.says(shop, ios.Line{At: when, Words: "signing in with hunter2!"})
		synctest.Wait()
		said, _ := ai.call("logs", map[string]any{"app": shop})
		if strings.Contains(said, "hunter2!") || !strings.Contains(said, "signing in with") {
			t.Errorf("logs says %s", said)
		}
		if strings.Contains(fmt.Sprintf("%+v", []sessionlog.Entry(ai.log)), "hunter2!") {
			t.Error("the session's log has the secret")
		}
	})
	timed(t, "an app nobody opened is not listened to", func(t *testing.T) {
		phone := adas(t)
		phone.pids[notes] = 55
		ai := withPhones(t, phone)
		ai.is("logs", map[string]any{"app": notes}, "On Ada's iPhone an app's log is read only from when you open it. Open "+notes+" with open_app, do the step again, then call logs.")
		ai.is("logs", map[string]any{"app": shop}, shop+" is not running on Ada's iPhone, and only a crash of an app you opened is read there. Open it with open_app first.")
		if len(phone.lines) != 0 || phone.count("info files")+phone.count("copy") != 0 {
			t.Error("something was read of an app the AI tool did not open")
		}
	})
	t.Run("it is bounded", func(t *testing.T) {
		e := &ear{}
		for i := range 3 * heardMost {
			e.hear(ios.Line{Words: fmt.Sprint("line ", i)})
		}
		if len(e.lines) != heardMost || !strings.HasSuffix(e.lines[heardMost-1].words, fmt.Sprint("line ", 3*heardMost-1)) {
			t.Errorf("%d lines are kept", len(e.lines))
		}
		for range 200 {
			e.hear(ios.Line{Words: strings.Repeat("x", 1<<20)})
		}
		sum := 0
		for _, l := range e.lines {
			sum += len(l.words)
		}
		if sum > heardBytes || sum != e.size {
			t.Errorf("%d bytes are kept, and %d are counted", sum, e.size)
		}
	})
}

func aReport(app, at, words string) string {
	return `{"app_name":"ShopDemo","timestamp":"` + at + `","bundleID":"` + app + `"}` + "\n" +
		`{"procPath":"/private/var/containers/Bundle/Application/X/ShopDemo.app/ShopDemo","exception":{"type":"EXC_CRASH","signal":"SIGABRT"},"asi":{"libswiftCore.dylib":["` + words + `"]},` +
		`"faultingThread":0,"threads":[{"frames":[{"symbol":"Cart.add","sourceFile":"Cart.swift","sourceLine":12,"imageIndex":0}]}],"usedImages":[{"name":"ShopDemo"}]}`
}

func TestOnlyACrashOfAnAppTheAIToolOpenedIsRead(t *testing.T) {
	timed(t, "crashes", func(t *testing.T) {
		phone := adas(t)
		phone.reports["ShopDemo-2026-12-01-101010.ips"] = aReport(shop, "2026-12-01 10:10:10.00 +0100", "long ago")
		ai := inTheShop(t, phone)
		synctest.Wait()
		phone.change(func() {
			delete(phone.pids, shop)
			phone.reports["ShopDemo-2026-12-22-101010.ips"] = aReport(shop, "2026-12-22 10:10:10.00 +0100", "the cart was empty")
			phone.reports["ShopDemo-Extension-2026-12-22-101011.ips"] = aReport("com.example.other", "2026-12-22 10:10:11.00 +0100", "another program's")
		})
		ai.is("logs", map[string]any{"app": shop}, shop+" is not running on Ada's iPhone. Its last crash:\napp| 2026-12-22 10:10:10 crashed: EXC_CRASH, SIGABRT\napp| the cart was empty\napp| at ShopDemo Cart.add (Cart.swift:12)")
		if told := phone.told(); told != "read ShopDemo-2026-12-22-101010.ips" {
			t.Errorf("the iPhone was told %s", told)
		}
	})
	timed(t, "one from before is not opened", func(t *testing.T) {
		phone := adas(t)
		phone.reports["ShopDemo-2026-12-01-101010.ips"] = aReport("com.example.other", "2026-12-01 10:10:10.00 +0100", "another app's, whose program has the same name")
		ai := inTheShop(t, phone)
		synctest.Wait()
		phone.change(func() { delete(phone.pids, shop) })
		ai.is("logs", map[string]any{"app": shop}, shop+" is not running on Ada's iPhone, and no crash of it is kept. Open it first.")
		if told := phone.told(); told != "" {
			t.Errorf("the iPhone was told %s", told)
		}
	})
	timed(t, "nor one of an app the AI tool did not open", func(t *testing.T) {
		phone := adas(t)
		ai := withPhones(t, phone)
		ai.call("elements", nil)
		phone.change(func() { // the person's own app is in front, and dies under a tap
			phone.page, phone.aMac.next = signIn, homeScreen
			phone.reports["ShopDemo-2026-12-22-101010.ips"] = aReport(shop, time.Now().Add(time.Second).Format("2006-01-02 15:04:05.00 -0700"), "the cart was empty")
		})
		said, _ := ai.call("elements", nil)
		if said, _ := ai.call("tap", map[string]any{"id": ai.idOf(said, "Sign in", 1)}); strings.Contains(said, "crashed") || phone.count("info files")+phone.count("copy") != 0 {
			t.Errorf("tap says %s", said)
		}
	})
	timed(t, "an act that ends the app says so", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		phone.change(func() { phone.aMac.next = homeScreen })
		go func() {
			time.Sleep(time.Second)
			phone.change(func() {
				delete(phone.pids, shop)
				phone.reports["ShopDemo-2026-12-22-101010.ips"] = aReport(shop, time.Now().Format("2006-01-02 15:04:05.00 -0700"), "the cart was empty")
			})
		}()
		// The app is gone at once; its report comes later.
		phone.change(func() { delete(phone.pids, shop) })
		if said, _ := ai.call("tap", map[string]any{"id": "a3"}); !strings.Contains(said, shop+" crashed: EXC_CRASH, SIGABRT. the cart was empty. Call logs for more.") {
			t.Errorf("tap says %s", said)
		}
	})
}

// ── INSTALLING ───────────────────────────────────────────────────────────────────────────────────────────────────────

const itsPlist = `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>%s</string><key>CFBundleExecutable</key><string>ShopDemo</string>` +
	`<key>CFBundleSupportedPlatforms</key><array><string>%s</string></array></dict></plist>`

// anIPA is one with these files in its app.
func anIPA(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(out)
	for inside, words := range files {
		w, err := z.Create("Payload/ShopDemo.app/" + inside)
		if err == nil {
			_, err = w.Write([]byte(words))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(z.Close(), out.Close()); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAnIPhoneIsSentOnlyWhatIsSignedForIt(t *testing.T) {
	good := fmt.Sprintf(itsPlist, shop, "iPhoneOS")
	signedWith := map[string]string{"Info.plist": good, simhelper.ProfileName: "a profile"}
	folder := anAppFolder(t, "Folder.app", 2)
	for name, words := range signedWith {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(words), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, path string
		profile    func(*ios.Profile)
		says       string // "" when it is installed
	}{
		{"signed for it", anIPA(t, "Shop.ipa", signedWith), nil, ""},
		{"a folder signed for it", folder, nil, ""},
		{"signed by a company for every iPhone", anIPA(t, "Shop.ipa", signedWith), func(p *ios.Profile) { p.ProvisionedDevices, p.AllDevices = nil, true }, ""},
		{"a simulator's build", anAppFolder(t, "Sim.app", platformIOSSimulator), nil, "Sim.app was built for a simulator, and an iPhone cannot run it. Build it for this iPhone in Xcode, then give that one."},
		{"a simulator's build in a file", anIPA(t, "Sim.ipa", map[string]string{"Info.plist": fmt.Sprintf(itsPlist, shop, "iPhoneSimulator")}), nil,
			"Sim.ipa was built for a simulator, and an iPhone cannot run it. Build it for this iPhone in Xcode, then give that one."},
		{"not signed", anIPA(t, "Bare.ipa", map[string]string{"Info.plist": good}), nil, "Bare.ipa is not signed, and an iPhone runs only signed apps. Build it for this iPhone in Xcode, then give that one."},
		{"from the App Store", anIPA(t, "Store.ipa", map[string]string{"Info.plist": good, "SC_Info/ShopDemo.sinf": "x"}), nil,
			"Store.ipa is a build for the App Store, and an iPhone takes such a build from there alone. Build it for this iPhone in Xcode, then give that one."},
		{"for the App Store", anIPA(t, "Store.ipa", signedWith), func(p *ios.Profile) { p.ProvisionedDevices = nil },
			"Store.ipa is a build for the App Store, and an iPhone takes such a build from there alone. Build it for this iPhone in Xcode, then give that one."},
		{"for other iPhones", anIPA(t, "Shop.ipa", signedWith), func(p *ios.Profile) { p.ProvisionedDevices = []string{officeUDID} },
			"Shop.ipa was signed for other iPhones and not for this one. Build it in Xcode with this iPhone chosen, then give that one."},
		{"run out", anIPA(t, "Shop.ipa", signedWith), func(p *ios.Profile) { p.Expires = "2025-03-04T05:06:07Z" }, "The signature of Shop.ipa ran out on 4 March 2025. Build it again in Xcode, then give that one."},
		{"our helper", anIPA(t, "Runner.ipa", map[string]string{"Info.plist": fmt.Sprintf(itsPlist, itsOwn, "iPhoneOS"), simhelper.ProfileName: "a profile"}), nil, "Runner.ipa is the agent's own helper app. " + setIt},
		{"no app in it", anIPA(t, "Empty.ipa", map[string]string{"readme": "x"}), nil, "Empty.ipa holds no app that can be read. Build it again in Xcode, then give its .ipa file or .app folder."},
		{"no whole path", "Shop.ipa", nil, "Shop.ipa is not a whole path. Give the whole path of the .ipa file or .app folder, from the root of the disk."},
	} {
		t.Run(c.name, func(t *testing.T) {
			phone := adas(t)
			phone.startTakes = 0
			if c.profile != nil {
				c.profile(&phone.profile)
			}
			ai := withPhones(t, phone)
			ai.desk.AppChanges = true
			want, told := c.says, ""
			if want == "" {
				want, told = "Installed "+filepath.Base(c.path)+" on Ada's iPhone.", "install "+filepath.Base(c.path)
			}
			ai.is("install", map[string]any{"path": c.path}, want)
			if phone.told() != told {
				t.Errorf("the iPhone was told %s", phone.told())
			}
		})
	}
	phone := adas(t)
	phone.refuses, phone.code = "install app", 99
	ai := withPhones(t, phone)
	ai.desk.AppChanges = true
	ai.is("install", map[string]any{"path": folder}, "iOS did not accept Folder.app on Ada's iPhone. Build it again in Xcode for this iPhone, then install it.")
}

// ── THE WORDS ────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestWhatAnIPhoneIsCalled(t *testing.T) {
	d := &Driver{SetUp: "nth-agent setup-ios"}
	w := d.Words(adasID)
	if w.Noun != "iPhone" || d.Words(udid).Noun != "simulator" || !d.Owns(adasID) || d.Owns(adasUDID) || d.Owns("emulator-5554") {
		t.Error("a device is called something else")
	}
	for _, words := range []string{w.Away, w.Installing, w.Quiet, w.Saved, w.Held, w.Late, w.NotFound, w.NoDevice, noneToOpen, wakePhone, notDone, unanswered, notOpened, notHeard, noLog, notTaken, untrusted, unread, storeBuild} {
		if n := strings.Count(strings.TrimSuffix(words, "."), ". "); n > 2 {
			t.Errorf("%q has %d sentences", words, n+1)
		}
		for _, bad := range []string{"devicectl", "WebDriver", "wda", "port ", "provisioning", "xcrun", "UDID", "NthCase device"} {
			if strings.Contains(words, bad) {
				t.Errorf("%q names %s", words, bad)
			}
		}
	}
	var _ drive.Driver = d
}

// A test saved from an iPhone is an iOS app's, as one from a simulator is; what the person has to upload for it is another file.
func TestASavedTestOfAnIPhone(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		phone := adas(t)
		ai := inTheShop(t, phone)
		saves := &savedHere{}
		ai.desk.Account = saves
		phone.change(func() { phone.aMac.next = homeScreen })
		ai.call("tap", map[string]any{"id": "a3"})
		said, failed := ai.call("save_test", map[string]any{"name": "Sign in"})
		if failed || !strings.HasSuffix(said, "\nThe app on this iPhone stays there, and NthCase runs the test with a build of its own. "+
			"If the app in NthCase has none yet, upload its .ipa file before you run it.") {
			t.Errorf("save_test says %s", said)
		}
		if said, _ := ai.call("save_test", map[string]any{"name": "Sign in"}); strings.Contains(said, ".ipa") {
			t.Errorf("the second time it says %s", said)
		}
		if len(saves.sent) != 2 || saves.sent[0].Platform != "iOS" || saves.sent[0].PackageID != shop || strings.Contains(fmt.Sprintf("%+v", saves.sent), "iphone-") {
			t.Errorf("sent %+v", saves.sent)
		}
	})
}
