package simulator

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// ── TOUCHING A SIMULATOR, ON A MAC IN A TEST ─────────────────────────────────────────────────────────────────────────

const shopListBar = `<XCUIElementTypeNavigationBar type="XCUIElementTypeNavigationBar" name="Shop" enabled="true" x="0" y="62" width="402" height="54">` +
	`<XCUIElementTypeButton type="XCUIElementTypeButton" name="BackButton" label="Back" traits="Button" enabled="true" x="8" y="66" width="44" height="44"/>` +
	`</XCUIElementTypeNavigationBar>`

var (
	// shopList is a list under a navigation bar with a back button. Tray 0 is all under the bar, Tray 1 half; Tray 9 is half below the list.
	shopList = page(shop, shopListBar+
		`<XCUIElementTypeCollectionView type="XCUIElementTypeCollectionView" name="shop_list" enabled="true" x="0" y="62" width="402" height="700">`+
		one("Button", `name="Tray 0" label="Tray 0" x="16" y="70" width="370" height="40"`)+
		one("Button", `name="Tray 1" label="Tray 1" x="16" y="96" width="370" height="40"`)+
		one("Button", `name="Tray 2" label="Tray 2" x="16" y="200" width="370" height="40"`)+
		one("Button", `name="Tray 9" label="Tray 9" x="16" y="742" width="370" height="40"`)+
		`</XCUIElementTypeCollectionView>`+
		one("Button", `name="Add" label="Add" x="16" y="790" width="370" height="44"`))
	shopListSays = "iPhone 17, com.example.shop-demo, 471x1024\n" +
		"b1 button \"Back\" 9,77,61,129\n" +
		"b2 list \"#shop_list\" 0,73,471,893\n" +
		"b3 button \"Tray 0\" 19,82,452,129\n" +
		"b4 button \"Tray 1\" 19,112,452,159\n" +
		"b5 button \"Tray 2\" 19,234,452,281\n" +
		"b6 button \"Tray 9\" 19,869,452,893\n" +
		"b7 button \"Add\" 19,926,452,977"
	// focusedSignIn is signIn with the caret in the email field, which holds an address already.
	focusedSignIn = page(shop, one("TextField", `label="" name="email" value="ada@example.com" placeholderValue="Email" focused="true" x="32" y="183" width="338" height="22"`)+
		one("SecureTextField", `label="" name="password" value="" placeholderValue="Password" x="32" y="236" width="338" height="21"`)+
		one("Button", `label="Sign in" name="Sign in" traits="Button" x="16" y="324" width="370" height="52"`))
)

// looked is an AI tool that has read the screen twice, so that the Home Screen's notice is said and ids begin with b.
func looked(t *testing.T, mac *aMac) *talk {
	t.Helper()
	ai := at(t, mac)
	ai.call("elements", nil)
	ai.call("elements", nil)
	mac.mu.Lock()
	mac.did = nil
	mac.mu.Unlock()
	return ai
}

// does calls a tool, and holds what it says and what the Mac was told; told is cleared for the next one.
func (t *talk) does(mac *aMac, name string, args map[string]any, want, told string) {
	t.Helper()
	t.is(name, args, want)
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if did := strings.Join(mac.did, ", "); did != told {
		t.Errorf("%s %v told the Mac %q; want %q", name, args, did, told)
	}
	mac.did = nil
}

const unchanged = " on iPhone 17. Nothing on the screen changed."

func TestEveryActOnASimulator(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = shopList
		ai := looked(t, mac)
		ai.desk.AppChanges = true
		ai.is("elements", nil, strings.ReplaceAll(shopListSays, "\nb", "\nc"))
		mac.did = nil
		for _, c := range []struct {
			tool       string
			args       map[string]any
			want, told string
		}{
			// In points: the picture is 471 wide, the screen 402.
			{"tap", map[string]any{"id": "c5"}, `Tapped "Tray 2" button` + unchanged, "tap 201,220"},
			{"tap", map[string]any{"x": 100.0, "y": 500.0}, `Tapped 100,500 ("#shop_list" list)` + unchanged, "tap 85.3,426.7"},
			{"long_press", map[string]any{"id": "c5"}, `Long-pressed "Tray 2" button` + unchanged, "long press 201,220"},
			{"scroll", map[string]any{"direction": "down", "id": "c2"}, `Scrolled down in "#shop_list" list` + unchanged, "swipe 201,622 to 201,202"},
			{"scroll", map[string]any{"direction": "up"}, "Scrolled up" + unchanged, "swipe 201,202 to 201,622"},
			{"press", map[string]any{"key": "back"}, "Pressed back" + unchanged, "tap 30,88"},
			{"press", map[string]any{"key": "home"}, "Pressed home on iPhone 17. The screen changed. New: \"Shop Demo\".\nIn front now: com.apple.springboard.", "home"},
			{"open_app", map[string]any{"app": shop}, "Opened com.example.shop-demo" + unchanged, "launch com.example.shop-demo"},
			{"stop_app", map[string]any{"app": shop}, "Stopped com.example.shop-demo" + unchanged, "terminate com.example.shop-demo"},
			{"stop_app", map[string]any{"app": shop}, "Stopped com.example.shop-demo" + unchanged, ""}, // it is not running: there is nothing to stop
			{"uninstall", map[string]any{"app": shop}, "Uninstalled com.example.shop-demo on iPhone 17.", "uninstall com.example.shop-demo"},
		} {
			ai.does(mac, c.tool, c.args, c.want, c.told)
		}
	})
}

func TestWhatASimulatorCannotDo(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = homeScreen
		ai := looked(t, mac)
		ai.desk.AppChanges = true
		for _, c := range []struct {
			tool string
			args map[string]any
			want string
		}{
			{"press", map[string]any{"key": "back"}, noBack},
			{"press", map[string]any{"key": "enter"}, "No field on iPhone 17 has the focus, so enter was not pressed. Tap the field first."},
			{"press", map[string]any{"key": "recents"}, recents},
			{"press", map[string]any{"key": "wake"}, wake},
			{"clear_data", map[string]any{"app": shop}, clearData},
			{"type", map[string]any{"text": "ada"}, "No field on iPhone 17 has the focus, so nothing was typed. Give the id of a field from elements."},
			{"type", map[string]any{"text": "two\nlines", "id": "b1"}, "text holds a line break or a tab, so nothing was typed. Type one line at a time, with enter set."},
		} {
			if said, failed := ai.call(c.tool, c.args); said != c.want || !failed {
				t.Errorf("%s %v says (failed %v)\n%s\nwant\n%s", c.tool, c.args, failed, said, c.want)
			}
		}
		if told := mac.told(); told != "" {
			t.Errorf("the Mac was told %s", told)
		}
	})
}

// ── WHAT IS TYPED ────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTypingIsAnyLetterAndAFieldIsEmptiedWhereverItsCaretIs(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page, mac.typed = focusedSignIn, "ada@example.com"
		ai := looked(t, mac)
		ai.does(mac, "type", map[string]any{"id": "b1", "text": "ayşe.öğ@example.com", "clear": true},
			`Typed "ayşe.öğ@example.com" into "Email" field`+unchanged, "keys")
		if mac.typed != "ayşe.öğ@example.com" {
			t.Errorf("the field holds %q", mac.typed)
		}
		// A field without the focus is tapped first, and typed into once it has it.
		mac.page = signIn
		ai.call("elements", nil)
		mac.next, mac.typed, mac.did = focusedSignIn, "", nil
		ai.does(mac, "type", map[string]any{"id": "c1", "text": "Ğ", "enter": true}, `Typed "Ğ" into "Email" field and pressed enter`+unchanged, "tap 201,194, enter, keys")
		ai.does(mac, "press", map[string]any{"key": "enter"}, "Pressed enter"+unchanged, "enter, keys")
	})
}

func TestASecretIsKeptInMemoryOnly(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		const secret = "Nine-tailed-ş-7"
		mac := newMac(t)
		mac.page = focusedSignIn
		var says bytes.Buffer
		ai := at(t, mac)
		ai.desk.Says = &says
		ai.call("elements", nil)
		mac.next = strings.Replace(strings.Replace(focusedSignIn, ` focused="true"`, "", 1), `value="" placeholderValue="Password"`, `value="" placeholderValue="Password" focused="true"`, 1)
		var told []string
		for _, call := range []struct {
			tool string
			args map[string]any
		}{
			{"type", map[string]any{"text": secret, "secret": true, "clear": true}},
			{"type", map[string]any{"id": "a2", "text": secret}}, // a password field is a secret's, whether or not the AI tool said so
			{"elements", nil}, {"screen", nil}, {"logs", map[string]any{"app": shop}}, {"test_steps", nil},
		} {
			said, _ := ai.call(call.tool, call.args)
			told = append(told, said)
		}
		if !strings.Contains(mac.typed, secret+secret) {
			t.Fatalf("the secret was not typed: the check below would find nothing")
		}
		for _, words := range []string{"Typed a secret into \"Email\" field on iPhone 17. The screen changed.", "Typed a secret into \"Password\" password field" + unchanged} {
			if !slices.Contains(told, words) {
				t.Errorf("no answer says %q:\n%s", words, strings.Join(told, "\n"))
			}
		}
		log, err := json.Marshal(ai.log)
		if err != nil {
			t.Fatal(err)
		}
		for where, text := range map[string]string{"an answer": strings.Join(told, "\n"), "our log": string(log), "stderr": says.String()} {
			for _, part := range []string{secret, "Nine-tailed"} {
				if strings.Contains(text, part) {
					t.Errorf("%s holds the secret", where)
				}
			}
		}
		if !strings.Contains(string(log), `"secret":true`) {
			t.Errorf("the log does not say a secret was typed: %s", log)
		}
	})
}

// ── WHAT IS TOUCHED ──────────────────────────────────────────────────────────────────────────────────────────────────

func TestAStaleIDIsNeverTouched(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = shopList
		ai := looked(t, mac)
		mac.page = focusedSignIn // the screen changed, and the AI tool did not look
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"tap", map[string]any{"id": "b4"}}, {"long_press", map[string]any{"id": "b4"}}, {"type", map[string]any{"id": "b4", "text": "x"}},
			{"scroll", map[string]any{"id": "b2", "direction": "down"}},
		} {
			if said, _ := ai.call(c.tool, c.args); !strings.HasPrefix(said, "The screen of iPhone 17 has changed since \"b") {
				t.Errorf("%s says %s", c.tool, said)
			}
		}
		if told := mac.told(); told != "" {
			t.Errorf("the Mac was told %s", told)
		}
	})
}

// A bar of iOS's lies over a list that goes on beneath it, and a list shows only what is within it: an element is tapped where it can be
// seen, and not at all when it cannot.
func TestACoveredElementIsTappedOnlyWhereItShows(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = shopList
		ai := looked(t, mac)
		ai.is("elements", nil, strings.ReplaceAll(shopListSays, "\nb", "\nc"))
		mac.did = nil
		ai.does(mac, "tap", map[string]any{"id": "c4"}, `Tapped "Tray 1" button`+unchanged, "tap 108.3,126") // below the bar, which ends at 116
		ai.does(mac, "tap", map[string]any{"id": "c6"}, `Tapped "Tray 9" button`+unchanged, "tap 201,752")   // above the list's end at 762
		ai.does(mac, "tap", map[string]any{"id": "c3"},
			`"Tray 0" button is covered by something else on the screen, so nothing was touched. Scroll it into view, or use x and y.`, "")
	})
}

// ── WHAT IS NOT ONE'S TO DO ──────────────────────────────────────────────────────────────────────────────────────────

func TestALockedSimulatorIsNotTouched(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = shopList
		ai := looked(t, mac)
		mac.locked = true
		const locked = "iPhone 17 is locked behind its code. Ask the person to unlock it on the phone, then try again."
		for _, c := range []struct {
			tool string
			args map[string]any
		}{{"elements", nil}, {"tap", map[string]any{"x": 1.0, "y": 1.0}}, {"press", map[string]any{"key": "home"}}, {"open_app", map[string]any{"app": shop}}} {
			if said, failed := ai.call(c.tool, c.args); said != locked || !failed {
				t.Errorf("%s says %s", c.tool, said)
			}
		}
		if told := mac.told(); told != "" {
			t.Errorf("the Mac was told %s", told)
		}
	})
}

func TestAnActThatNeverEnds(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = shopList
		ai := looked(t, mac)
		mac.slow = true
		ai.is("tap", map[string]any{"id": "b5"}, strings.Replace(late, "%s", "iPhone 17", 1))
		if ai.took > drive.AnswerWithin+time.Second {
			t.Errorf("it took %s", ai.took)
		}
	})
}

func TestToolsAreGivenAsTheFlagsSay(t *testing.T) {
	touching := []string{"tap", "long_press", "type", "scroll", "press", "open_app", "stop_app"}
	changing := []string{"install", "uninstall", "clear_data"}
	for _, c := range []struct {
		name              string
		readOnly, changes bool
		has, hasNot       []string
	}{
		{"neither", false, false, touching, changing},
		{"--allow-app-changes", false, true, append(slices.Clone(touching), changing...), nil},
		{"--read-only", true, false, nil, append(slices.Clone(touching), changing...)},
	} {
		t.Run(c.name, func(t *testing.T) {
			ai := at(t, newMac(t))
			ai.desk.ReadOnly, ai.desk.AppChanges = c.readOnly, c.changes
			var names []string
			for _, tool := range ai.desk.Tools() {
				names = append(names, tool.Name)
			}
			for _, name := range c.has {
				if !slices.Contains(names, name) {
					t.Errorf("there is no %s", name)
				}
			}
			for _, name := range c.hasNot {
				if slices.Contains(names, name) {
					t.Errorf("there is %s", name)
				}
			}
		})
	}
}

// A bundle id may hold a hyphen, which no Android package does; every tool that takes one takes it.
func TestABundleIDWithAHyphen(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai := looked(t, mac)
		ai.desk.AppChanges = true
		for _, tool := range []string{"open_app", "stop_app", "logs", "uninstall", "clear_data"} {
			said, _ := ai.call(tool, map[string]any{"app": shop})
			if strings.Contains(said, "bundle id") || !strings.Contains(said, shop) && tool != "clear_data" {
				t.Errorf("%s says %s", tool, said)
			}
		}
		if told := mac.told(); !strings.Contains(told, "launch "+shop) || !strings.Contains(told, "terminate "+shop) || !strings.Contains(told, "uninstall "+shop) {
			t.Errorf("the Mac was told %s", told)
		}
	})
}

// ── THE HELPER IS NOBODY'S APP ───────────────────────────────────────────────────────────────────────────────────────

func TestTheHelperIsNoAppAPersonSees(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		mac.page = page(springboard, one("Icon", `label="Shop Demo" name="Shop Demo" x="204" y="188" width="87" height="92"`)+
			one("Icon", `label="`+simhelper.IconName+`" name="`+simhelper.IconName+`" x="300" y="188" width="87" height="92"`))
		ai := looked(t, mac)
		ai.is("elements", nil, home+"\nc1 icon \"Shop Demo\" 239,220,341,328")
		for _, args := range []map[string]any{nil, {"find": "helper"}, {"find": "com.nthcase"}, {"find": "Runner"}} {
			if said, _ := ai.call("apps", args); strings.Contains(said, "A helper") || strings.Contains(said, simhelper.BundleID) || strings.Contains(said, simhelper.IconName) {
				t.Errorf("apps %v says %s", args, said)
			}
		}
		if said, _ := ai.call("logs", map[string]any{"app": simhelper.BundleID}); !strings.Contains(said, "is not running") {
			t.Errorf("its log is read: %s", said)
		}
	})
}

// ── AN APP TO INSTALL ────────────────────────────────────────────────────────────────────────────────────────────────

// anAppFolder is an .app folder whose program says it was built for platform: 7 is a simulator, 2 a real iPhone.
func anAppFolder(t *testing.T, name string, platform uint32) string {
	t.Helper()
	app := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(app, 0o700); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>ShopDemo</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(plist), 0o600); err != nil {
		t.Fatal(err)
	}
	var program bytes.Buffer
	for _, v := range []uint32{0xfeedfacf, 0x0100000c, 0, 2, 1, 24, 0, 0, loadBuildVersion, 24, platform, 0x001a0000, 0x001a0000, 0} {
		_ = binary.Write(&program, binary.LittleEndian, v)
	}
	if err := os.WriteFile(filepath.Join(app, "ShopDemo"), program.Bytes(), 0o700); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestInstallTakesAnAppFolderBuiltForASimulator(t *testing.T) {
	somewhere := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(somewhere, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	noProgram := filepath.Join(somewhere, "Empty.app")
	if err := os.Mkdir(noProgram, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, says string }{
		{"Shop.app", "Shop.app is not a whole path. Give the whole path of the .app folder, from the root of the disk."},
		{filepath.Join(somewhere, "Gone.app"), "There is nothing at " + filepath.Join(somewhere, "Gone.app") + " on this computer. Give the whole path of the app's .app folder."},
		{write("Shop.ipa", "x"), "Shop.ipa is made for real iPhones, and a simulator cannot install it. Give the .app folder Xcode builds for a simulator."},
		{write("shop.apk", "x"), "shop.apk is an Android app. Give the .app folder Xcode builds for a simulator."},
		{write("Shop.zip", "x"), "Shop.zip is not an .app folder. Give the .app folder Xcode builds for a simulator."},
		{write("Shop.app", "x"), "Shop.app is not an .app folder. Give the .app folder Xcode builds for a simulator."},
		{noProgram, "Empty.app holds no app that can be read. Build it again in Xcode, then give its .app folder."},
		{anAppFolder(t, "Phone.app", 2), "Phone.app was built for a real iPhone, and a simulator cannot run it. Build it for a simulator in Xcode, then give that .app folder."},
	} {
		if _, err := (&Driver{}).Installable(udid, c.path); err == nil || err.Error() != c.says {
			t.Errorf("%s: %v\nwant %s", c.path, err, c.says)
		}
	}
	program, err := (&Driver{}).Installable(udid, anAppFolder(t, "ShopDemo.app", platformIOSSimulator))
	if err != nil || program.Name() != "ShopDemo" {
		t.Errorf("a simulator's app: %v %v", program, err)
	}
	timed(t, "installed", func(t *testing.T) {
		mac := newMac(t)
		ai := looked(t, mac)
		ai.desk.AppChanges = true
		app := anAppFolder(t, "ShopDemo.app", platformIOSSimulator)
		if said, failed := ai.call("install", map[string]any{"path": app}); failed || !strings.HasPrefix(said, "Installed ShopDemo.app on iPhone 17") {
			t.Errorf("install says %s", said)
		}
		if told := mac.told(); told != "install ShopDemo.app" {
			t.Errorf("the Mac was told %s", told)
		}
	})
}
