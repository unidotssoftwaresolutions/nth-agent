package wda_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// THE HELPER ON A REAL IPHONE, THROUGH DEVICECTL. Its answers here are invented, in the shape Apple's have.

const (
	thePhone = "00008140-0000C0FFEE0000A1"
	itsApp   = "com.nthcase.agent.helper.0123456789.xctrunner"
	inPlace  = "/private/var/containers/Bundle/Application/8/WebDriverAgentRunner-Runner.app"
)

// ctl is devicectl with an answer for each command, and what it was asked.
type ctl struct {
	answers map[string]string // by group and command
	fails   map[string]bool
	asked   [][]string
	ended   bool
}

func (c *ctl) run(_ context.Context, name string, args ...string) (string, int, error) {
	c.asked = append(c.asked, append([]string{name}, args...))
	what := strings.Join(args[2:4], " ")
	if args[1] == "list" {
		what = "list devices"
	}
	if at := slices.Index(args, "--json-output"); at >= 0 {
		answer := c.answers[what]
		if c.ended && what == "info processes" {
			answer = `{"result":{"runningProcesses":[]}}`
		}
		if err := os.WriteFile(args[at+1], []byte(answer), 0o600); err != nil {
			return "", 1, err
		}
	}
	if what == "process terminate" {
		c.ended = true
	}
	if c.fails[what] {
		return "ERROR: words", 1, errors.New("exit status 1")
	}
	return "", 0, nil
}

// said is what was asked, without the file an answer goes to.
func (c *ctl) said() []string {
	var all []string
	for _, one := range c.asked {
		if at := slices.Index(one, "--json-output"); at >= 0 {
			one = slices.Delete(slices.Clone(one), at, at+2)
		}
		all = append(all, strings.Join(one, " "))
	}
	return all
}

func aPhoneWithIt() *ctl {
	return &ctl{fails: map[string]bool{}, answers: map[string]string{
		"info apps":      `{"result":{"apps":[{"bundleIdentifier":"com.example.shop","url":"file:///private/var/containers/Bundle/Application/1/Shop.app/"},{"bundleIdentifier":"` + itsApp + `","url":"file://` + inPlace + `/"}]}}`,
		"info processes": `{"result":{"runningProcesses":[{"processIdentifier":44,"executable":"file:///var/containers/Bundle/Application/1/Shop.app/Shop"},{"processIdentifier":4242,"executable":"file://` + inPlace + `/WebDriverAgentRunner-Runner"}]}}`,
		"info lockState": `{"result":{"passcodeRequired":true}}`,
		"install app":    `{"result":{}}`,
		"uninstall app":  `{"result":{}}`,
		"process launch": `{"result":{"process":{"processIdentifier":4242}}}`,
		"list devices": `{"result":{"devices":[
			{"hardwareProperties":{"udid":"` + thePhone + `","platform":"iOS","reality":"physical"},"connectionProperties":{"pairingState":"paired"},"deviceProperties":{"name":"Ada's iPhone","osVersionNumber":"27.2","developerModeStatus":"enabled"}},
			{"hardwareProperties":{"udid":"00008130-0000C0FFEE0000C3","platform":"watchOS","reality":"physical"}},
			{"hardwareProperties":{"udid":"00008110-0000C0FFEE0000B2","platform":"iOS","reality":"simulated"}}]}}`,
	}}
}

// EACH COMMAND, WHOLE. The phone and the app stand in it as they were given; --device stands before the app, because devicectl hands all that
// follows an app's id to the app.
func TestEachCommandNamesOnePhoneAndOneWholeApp(t *testing.T) {
	ctx, c := t.Context(), aPhoneWithIt()
	if pid, err := wda.Launch(ctx, c.run, thePhone, itsApp, map[string]string{"USE_PORT": "50123"}); pid != 4242 || err != nil {
		t.Errorf("launched as %d: %v", pid, err)
	}
	if err := errors.Join(wda.Install(ctx, c.run, thePhone, "/built/Runner.app"), wda.Uninstall(ctx, c.run, thePhone, itsApp), wda.End(ctx, c.run, thePhone, itsApp)); err != nil {
		t.Error(err)
	}
	if locked, err := wda.Locked(ctx, c.run, thePhone); !locked || err != nil {
		t.Errorf("locked: %v %v", locked, err)
	}
	const device = "xcrun devicectl device "
	want := []string{
		device + `process launch --device ` + thePhone + ` --terminate-existing --environment-variables {"USE_PORT":"50123"} ` + itsApp,
		device + "install app --device " + thePhone + " /built/Runner.app",
		device + "uninstall app --device " + thePhone + " " + itsApp,
		device + "info apps --device " + thePhone, device + "info processes --device " + thePhone,
		device + "process terminate --device " + thePhone + " --pid 4242",
		device + "info apps --device " + thePhone, device + "info processes --device " + thePhone,
		device + "info lockState --device " + thePhone,
	}
	if got := c.said(); !slices.Equal(got, want) {
		t.Errorf("devicectl was told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOnlyRealIPhonesAreListed(t *testing.T) {
	c := aPhoneWithIt()
	phones, err := wda.PhoneStates(t.Context(), c.run)
	if want := []wda.PhoneState{{UDID: thePhone, Name: "Ada's iPhone", IOS: "27.2", Pairing: "paired", DeveloperMode: "enabled"}}; err != nil || !slices.Equal(phones, want) {
		t.Errorf("%+v %v", phones, err)
	}
}

func TestAnAppIsFoundByItsWholeIdOrNotAtAll(t *testing.T) {
	c := aPhoneWithIt()
	for app, want := range map[string]wda.Place{
		itsApp:                                   {Folder: strings.TrimPrefix(inPlace, "/private"), PID: 4242},
		strings.TrimSuffix(itsApp, ".xctrunner"): {},
		itsApp + "2":                             {},
		strings.ToUpper(itsApp):                  {},
	} {
		if place, err := wda.PlaceOf(t.Context(), c.run, thePhone, app); err != nil || place != want {
			t.Errorf("%s: %+v %v", app, place, err)
		}
		c.asked = nil
		if err := wda.End(t.Context(), c.run, thePhone, app); err != nil {
			t.Errorf("%s: %v", app, err)
		}
		if ended := strings.Contains(strings.Join(c.said(), "\n"), "terminate"); ended != (want.PID != 0) {
			t.Errorf("%s: something was ended: %v", app, ended)
		}
		c.ended = false
	}
	// No answer is no answer, and never "it is not there".
	c.fails["info apps"] = true
	if _, err := wda.PlaceOf(t.Context(), c.run, thePhone, itsApp); err == nil {
		t.Error("a phone that did not answer has no such app")
	}
	delete(c.fails, "info apps")
	c.answers["info processes"] = `{"result":{}}`
	if _, err := wda.ProcessIn(t.Context(), c.run, thePhone, strings.TrimPrefix(inPlace, "/private")); err == nil {
		t.Error("a phone that named no processes has none")
	}
}

// WHY iOS REFUSED is read from Apple's codes, however deep they lie and whatever the words beside them say.
func TestWhyAnIPhoneRefusedIsReadFromItsCodes(t *testing.T) {
	refusal := func(domain, code string) string {
		return `{"error":{"domain":"com.apple.dt.CoreDeviceError","code":10002,"userInfo":{"NSLocalizedDescription":{"string":"Kilitli değil, trusted, Locked"},
			"NSUnderlyingError":{"error":{"domain":"FBSOpenApplicationServiceErrorDomain","code":1,"userInfo":{"NSUnderlyingError":{"error":{"domain":"` + domain + `","code":` + code + `}}}}}}}}`
	}
	for _, c := range []struct {
		answer      string
		lock, trust bool
	}{
		{refusal("FBSOpenApplicationErrorDomain", "7"), true, false}, // as a locked iPhone answered on 2026-12-22
		{refusal("FBSOpenApplicationErrorDomain", "3"), false, true}, // as one gave whose developer was not trusted yet, the same day
		{refusal("FBSOpenApplicationErrorDomain", "1"), false, false},
		{refusal("SomeOtherDomain", "7"), false, false},
		{`{"error":{"domain":"com.apple.dt.CoreDeviceError","code":7}}`, false, false},
		{`not json`, false, false},
		{``, false, false},
	} {
		p := aPhoneWithIt()
		p.answers["process launch"], p.fails["process launch"] = c.answer, true
		_, err := wda.Launch(t.Context(), p.run, thePhone, itsApp, nil)
		var refused *wda.Refused
		if !errors.As(err, &refused) || refused.ForLock() != c.lock || refused.ForTrust() != c.trust || refused.Error() == "" {
			t.Errorf("%s: %+v", c.answer, err)
		}
	}
	p := aPhoneWithIt()
	p.answers["process launch"] = `{"result":{"process":{}}}`
	if _, err := wda.Launch(t.Context(), p.run, thePhone, itsApp, nil); err == nil {
		t.Error("a launch without a process is a start")
	}
}

// Xcode is asked to end when its time is over, so that it can tidy up; what does not listen is ended, and so is all that either started.
func TestALongPieceOfWorkIsAskedToEndAndThenEnded(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("this needs /bin/sh, and the programs the agent runs this way are a Mac's")
	}
	t.Setenv("OF_THE_PERSON", "secret")
	run := wda.ExecWith([]string{"PATH=/usr/bin:/bin", "GIVEN=yes"})
	if said, code, err := run(t.Context(), "/bin/sh", "-c", `echo "$GIVEN$OF_THE_PERSON"; exit 3`); said != "yes\n" || code != 3 || err == nil {
		t.Errorf("%q %d %v", said, code, err)
	}
	for name, script := range map[string]string{
		"it listens":  `trap 'echo asked > "$0.asked"; exit 1' INT; sleep 60 & echo $! > "$0.new"; mv "$0.new" "$0"; wait`,
		"it does not": `trap '' INT; (trap '' INT; sleep 60) & echo $! > "$0.new"; mv "$0.new" "$0"; wait; sleep 60`,
	} {
		file := filepath.Join(t.TempDir(), "child")
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		began := time.Now()
		_, _, err := run(ctx, "/bin/sh", "-c", script, file)
		cancel()
		if took := time.Since(began); err == nil || took > 8*time.Second {
			t.Errorf("%s: it ended after %s with %v", name, took, err)
		}
		if _, err := os.Stat(file + ".asked"); (err == nil) != (name == "it listens") {
			t.Errorf("%s: asked: %v", name, err == nil)
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
		for end := time.Now().Add(5 * time.Second); running(pid); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Errorf("%s: its child still runs", name)
				break
			}
		}
	}
}

func TestWhatIsAskedForAnAIToolIsAskedByOneWholeId(t *testing.T) {
	ctx, c := t.Context(), aPhoneWithIt()
	c.answers["info apps"] = `{"result":{"apps":[{"bundleIdentifier":"com.example.shop","name":"Shop","url":"file:///private/var/containers/Bundle/Application/1/Shop.app/"},` +
		`{"bundleIdentifier":"com.example.clip","name":"Clip","appClip":true},{"bundleIdentifier":"com.example.came","name":"Came","defaultApp":true,"hidden":true}]}}`
	apps, err := wda.Apps(ctx, c.run, thePhone)
	if want := []wda.App{{ID: "com.example.shop", Name: "Shop", Folder: "/var/containers/Bundle/Application/1/Shop.app"}, {ID: "com.example.clip", Name: "Clip", Hidden: true},
		{ID: "com.example.came", Name: "Came", Came: true, Hidden: true}}; err != nil || !slices.Equal(apps, want) {
		t.Errorf("%+v %v", apps, err)
	}
	c.answers["process launch"] = `{"result":{"process":{"processIdentifier":44,"executable":"file:///private/var/containers/Bundle/Application/1/Shop.app/Shop"}}}`
	if pid, program, err := wda.Open(ctx, c.run, thePhone, "com.example.shop"); pid != 44 || program != "Shop" || err != nil {
		t.Errorf("opened %d %s %v", pid, program, err)
	}
	c.answers["info files"] = `{"result":{"files":[{"relativePath":"Shop-2026-12-22-101112.ips"},{"relativePath":"Shop-2026-12-21-101112.000.ips"},{"relativePath":"Shop-Widget-2026-12-22-101112.ips"},{"relativePath":"Shop-2026-12-22-101112.ips.synced"}]}}`
	names, err := wda.Reports(ctx, c.run, thePhone, "Shop")
	if want := []string{"Shop-2026-12-21-101112.000.ips", "Shop-2026-12-22-101112.ips"}; err != nil || !slices.Equal(names, want) {
		t.Errorf("%q %v", names, err)
	}
	if err := wda.EndIn(ctx, c.run, thePhone, "/var/containers/Bundle/Application/1/Shop.app"); err != nil {
		t.Error(err)
	}
	const device = "xcrun devicectl device "
	want := []string{
		device + "info apps --device " + thePhone + " --include-all-apps",
		device + "process launch --device " + thePhone + " com.example.shop", // an app that runs is not ended
		device + "info files --device " + thePhone + ` --domain-type systemCrashLogs --filter name BEGINSWITH "Shop-"`,
		device + "info processes --device " + thePhone,
		device + "process terminate --device " + thePhone + " --pid 44",
		device + "info processes --device " + thePhone,
	}
	if got := c.said(); !slices.Equal(got, want) {
		t.Errorf("devicectl was told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// No question without a program's whole name, which would be a question about every app that crashed.
	c.asked = nil
	for _, name := range []string{"", `Shop" OR name != "`, `a\b`, "../Shop"} {
		if _, err := wda.Reports(ctx, c.run, thePhone, name); err == nil || len(c.asked) != 0 {
			t.Errorf("%q was asked for", name)
		}
	}
	c.answers["info apps"] = `{"result":{}}`
	if _, err := wda.Apps(ctx, c.run, thePhone); err == nil {
		t.Error("a phone that named no apps has none")
	}
}
