package allowed

import (
	"strings"
	"testing"
)

// Every entry on the allow-list says why the farm may send it: a capability is added there on purpose, with its reason.
func TestEveryCapabilityOnTheListSaysWhy(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Capabilities {
		if strings.HasPrefix(c.Name, "appium:") {
			t.Errorf("%s: an entry is named without the appium: prefix, which both spellings are read against", c.Name)
		}
		if seen[c.Name] {
			t.Errorf("%s is on the list twice", c.Name)
		}
		seen[c.Name] = true
		if len(c.Why) < 20 {
			t.Errorf("%s carries no reason worth the name: %q", c.Name, c.Why)
		}
		if c.kind == 0 {
			t.Errorf("%s says nothing about the value it may carry", c.Name)
		}
	}
	if len(Capabilities) < 30 {
		t.Fatalf("instrument guard: %d entries — the runner's creates alone use more", len(Capabilities))
	}
}

// What names a program, a path or an address on this computer can never be put on the list, whoever asks, and the refusal
// says what it would have done. Named here by hand, so taking one off the never-list is a test going red too.
func TestNothingThatNamesThisComputersProgramsPathsOrAddressesCanBeListed(t *testing.T) {
	for _, name := range []string{"chromedriverExecutable", "chromedriverExecutableDir", "webDriverAgentUrl", "derivedDataPath",
		"prebuiltWDAPath", "keychainPath", "keychainPassword"} {
		if _, listed := byName[name]; listed {
			t.Errorf("%s is on the allow-list", name)
		}
		if _, never := neverPassed[strings.ToLower(name)]; !never {
			t.Errorf("%s is not on the never-list, so its refusal does not say what it would have done", name)
		}
	}
}

// A build address is the farm's when it is https, on the farm's own host and port, and names no user.
func TestABuildIsTheFarmsOnlyOnItsHostOverHttps(t *testing.T) {
	const farm = "https://farm.nthcase.com"
	for address, want := range map[string]bool{
		"https://farm.nthcase.com/app-cache/abc.apk?grant=1.x":   true,
		"https://FARM.nthcase.com:443/app-cache/abc.ipa":         true,
		"http://farm.nthcase.com/app-cache/abc.apk":              false,
		"https://farm.nthcase.com:8443/app-cache/abc.apk":        false,
		"https://farm.nthcase.com.example.com/app-cache/abc.apk": false,
		"https://user@farm.nthcase.com/app-cache/abc.apk":        false,
		"https://builds.example.com/abc.apk":                     false,
		"/Users/ada/app.apk":                                     false,
		"file:///Users/ada/app.apk":                              false,
		"farm.nthcase.com/app-cache/abc.apk":                     false,
		"":                                                       false,
	} {
		if got := OnTheFarm(address, farm); got != want {
			t.Errorf("OnTheFarm(%q) = %v, want %v", address, got, want)
		}
	}
}

// THE OLDER ROUTES TO AN EMULATOR'S CONSOLE say one line each, as the `mobile:` commands do, in whatever letters the route is spelled.
func TestTheOlderRoutesToTheConsoleSayOneLine(t *testing.T) {
	const farm = "https://farm.example.com"
	for route, body := range map[string]string{
		"send_sms":       `{"phoneNumber":"5551234","message":"hi%s"}`,
		"gsm_call":       `{"phoneNumber":"5551234%s","action":"call"}`,
		"gsm_signal":     `{"signalStrengh":"4%s","signalStrength":4}`,
		"gsm_voice":      `{"state":"on%s"}`,
		"finger_print":   `{"fingerprintId":"1%s"}`,
		"power_ac":       `{"state":"on%s"}`,
		"power_capacity": `{"percent":["50%s"]}`,
		"network_speed":  `{"netspeed":"full","more":{"in%s":1}}`,
	} {
		ask := func(route, end string) string {
			return InSession("POST", "/session/s/appium/device/"+route, []byte(strings.Replace(body, "%s", end, 1)), farm)
		}
		if said := ask(route, ""); said != "" {
			t.Errorf("%s in one line is refused: %s", route, said)
		}
		for _, end := range []string{`\n`, `\r`, `\u0000`, `\u001b`, `\u007f`, `\u0085`} {
			for _, spelled := range []string{route, strings.ToUpper(route), route + "/", route + "?a=b"} {
				if said := ask(spelled, end); !strings.Contains(said, "appium/device/"+route+" with a line break or another control character") {
					t.Errorf("%s with %s: %q", spelled, end, said)
				}
			}
		}
		for _, unread := range []string{"[1]", "{", `"on\n"`, `{"a":"1","A":"2"}`} {
			if InSession("POST", "/session/s/appium/device/"+route, []byte(unread), farm) == "" {
				t.Errorf("%s passes with the body %s, which cannot be judged", route, unread)
			}
		}
	}
	// Any other route under it is as it was: a clipboard's text may have lines.
	if said := InSession("POST", "/session/s/appium/device/set_clipboard", []byte(`{"content":"a\nb"}`), farm); said != "" {
		t.Errorf("a clipboard with two lines is refused: %s", said)
	}
}
