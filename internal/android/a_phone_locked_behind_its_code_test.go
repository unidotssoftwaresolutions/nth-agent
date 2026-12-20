package android_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A_PHONE_LOCKED_BEHIND_ITS_CODE — a phone locked behind its code is not offered, and the agent says whether a phone's lock
// needs a code. The dumps below are the shapes the farm's rack node recorded on 2026-12-17 (API 34 and API 36 emulators, an Android 16
// phone), cut to the lines that matter; the user's own name the trust dump quotes is replaced with "Owner".

// trust36 is the trust line as API 36 and Android 16 print it.
func trust36(locked string) string {
	return "Trust manager state:\n" +
		" User \"Owner\" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=" + locked +
		", isActiveUnlockRunning=0, strongAuthRequired=0x0\n" +
		"   Enabled agents:\n"
}

// trust34 is the trust line as API 34 prints it: trusted=0 where API 36 says trustState=UNTRUSTED; deviceLocked is the same.
func trust34(locked string) string {
	return "Trust manager state:\n" +
		" User \"Owner\" (id=0, flags=0x4c13) (current): trusted=0, trustManaged=0, deviceLocked=" + locked +
		", isActiveUnlockRunning=0, strongAuthRequired=0x0\n"
}

func lockSettings(credentialType string) string {
	return "Current lock settings service state:\n\nDO Enabled: false\n\nUser State:\n  User 0\n" +
		"    LSKF-based SP protector ID: d2bbd1d43e62391c\n    Quality: 0\n" +
		"    CredentialType: " + credentialType + "\n    SeparateChallenge: true\n    Metrics: known\n"
}

func yes() *bool { v := true; return &v }
func no() *bool  { v := false; return &v }

func says(t *testing.T, what string, got, want *bool) {
	t.Helper()
	switch {
	case want == nil && got != nil:
		t.Fatalf("%s: want unknown (nil), got %v", what, *got)
	case want != nil && got == nil:
		t.Fatalf("%s: want %v, got unknown (nil)", what, *want)
	case want != nil && *got != *want:
		t.Fatalf("%s: want %v, got %v", what, *want, *got)
	}
}

// ── the two reads ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheTrustDumpSaysWhetherThePhoneIsLockedOnBothMeasuredShapes(t *testing.T) {
	for _, shape := range []struct {
		name string
		dump func(string) string
	}{{"API 36 / Android 16", trust36}, {"API 34", trust34}} {
		says(t, shape.name+" locked", android.ParseLockedNow(shape.dump("1")), yes())
		says(t, shape.name+" open", android.ParseLockedNow(shape.dump("0")), no())
		says(t, shape.name+" with CRLF line ends", android.ParseLockedNow(strings.ReplaceAll(shape.dump("1"), "\n", "\r\n")), yes())
	}
}

func TestATrustDumpThatDoesNotSayItIsNotAnAnswer(t *testing.T) {
	for _, dump := range []string{
		"",
		"Can't find service: trust\n",
		"cmd: Failure calling service trust: Broken pipe (32)\n",
		" User \"Owner\" (id=0) (current): trustState=UNTRUSTED\n",                                             // the current user's line, without the field
		" User \"Owner\" (id=0): trustState=UNTRUSTED, deviceLocked=1\n",                                       // the field, but not the current user's
		" User \"Owner\" (id=0) (current): trustState=UNTRUSTED, deviceLocked=2\n",                             // a value that is not 0 or 1
		" User \"Owner\" (id=0) (current): xdeviceLocked=1\n",                                                  // another field whose name ends the same
		" User \"Owner\" (id=0) (current): deviceLocked=1\n User \"Work\" (id=10) (current): deviceLocked=0\n", // two that disagree
	} {
		says(t, "dump "+strings.TrimSpace(dump), android.ParseLockedNow(dump), nil)
	}
}

// The user's own name is quoted before the marker. A name that holds the marker or the field is never read as either.
func TestANameThatLooksLikeTheFieldIsNeverRead(t *testing.T) {
	for _, name := range []string{"deviceLocked=1", "deviceLocked=1 (current):", "(current): deviceLocked=1,"} {
		dump := " User \"" + name + "\" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=0\n"
		says(t, "a name of "+name, android.ParseLockedNow(dump), no())
	}
}

func TestTheLockSettingsDumpSaysWhetherTheLockNeedsACode(t *testing.T) {
	for word, want := range map[string]*bool{"PIN": yes(), "PATTERN": yes(), "PASSWORD": yes(), "PASSWORD_OR_PIN": yes(), "NONE": no()} {
		says(t, word, android.ParseNeedsCode(lockSettings(word)), want)
	}
	// The FIRST CredentialType line is the one read: user 0's, before any other user's.
	two := lockSettings("NONE") + "  User 10\n    CredentialType: PIN\n"
	says(t, "user 0 first", android.ParseNeedsCode(two), no())
}

func TestALockSettingsDumpThatDoesNotSayItIsUnknown(t *testing.T) {
	for _, dump := range []string{
		"",
		"Permission Denial: can't dump LockSettingsService\n",
		"Can't find service: lock_settings\n",
		lockSettings("SOMETHING_NEW"),
		lockSettings(""),
		lockSettings("pin"),            // not the platform's word
		lockSettings("PIN_OR_PATTERN"), // not one of the four, though it joins two of them
		lockSettings("PASSWORD_OR_"),
		lockSettings("_OR_PIN"),
		strings.Replace(lockSettings("PIN"), "CredentialType", "Credential Type", 1),
		lockSettings("UNKNOWN") + "  User 10\n    CredentialType: PIN\n", // the first says nothing known; the second is not read
	} {
		says(t, "dump "+strings.TrimSpace(dump), android.ParseNeedsCode(dump), nil)
	}
}

// ── the decision: locked × needs a code × leased × cannot tell ────────────────────────────────────────────────────────────

func TestTheDecisionTable(t *testing.T) {
	for _, c := range []struct {
		name      string
		locked    *bool
		needsCode *bool
		leased    bool
		want      android.LockVerdict
	}{
		{"locked, needs a code — the case this exists for", yes(), yes(), false, android.LockedBehindCode},
		{"open, needs a code (or asleep in its lock delay)", no(), yes(), false, android.LockOffered},
		{"open, no code (swipe or none)", no(), no(), false, android.LockOffered},
		{"open, code unknown", no(), nil, false, android.LockOffered},
		{"locked, no code: the reads disagree", yes(), no(), false, android.LockCannotTell},
		{"locked, code unknown", yes(), nil, false, android.LockCannotTell},
		{"lock state unknown, needs a code", nil, yes(), false, android.LockCannotTell},
		{"lock state unknown, no code", nil, no(), false, android.LockCannotTell},
		{"nothing read", nil, nil, false, android.LockCannotTell},
		{"leased, locked behind a code", yes(), yes(), true, android.LockNotJudged},
		{"leased, open", no(), no(), true, android.LockNotJudged},
		{"leased, nothing read", nil, nil, true, android.LockNotJudged},
	} {
		if got := android.JudgeLock(c.locked, c.needsCode, c.leased); got != c.want {
			t.Errorf("%s: want verdict %d, got %d", c.name, c.want, got)
		}
	}
}

// ── the probe, tick by tick ──────────────────────────────────────────────────────────────────────────────────────────────

// lockPhone is a phone on the cable whose lock the test sets between ticks, and every adb call the probe made of it.
type lockPhone struct {
	mu      sync.Mutex
	listing string
	trust   string // "" = adb answered nothing
	creds   string // "" = adb answered nothing
	calls   [][]string
}

func newLockPhone(serial, usb string) *lockPhone {
	return &lockPhone{listing: "List of devices attached\n" + serial + " device " + usb + " transport_id:3\n"}
}

func (p *lockPhone) set(trust, creds string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.trust, p.creds = trust, creds
}

func (p *lockPhone) run(_ context.Context, args ...string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, append([]string(nil), args...))
	switch {
	case len(args) >= 1 && args[0] == "devices":
		return p.listing, nil
	case len(args) == 5 && args[3] == "getprop" && args[4] == "ro.product.model":
		return "Test Phone\n", nil
	case len(args) == 5 && args[3] == "dumpsys" && args[4] == "trust":
		return p.trust, nil
	case len(args) == 5 && args[3] == "dumpsys" && args[4] == "lock_settings":
		return p.creds, nil
	}
	return "", nil
}

func (p *lockPhone) asked(service string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, c := range p.calls {
		if len(c) == 5 && c[3] == "dumpsys" && c[4] == service {
			n++
		}
	}
	return n
}

func (p *lockPhone) everyCall() [][]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]string(nil), p.calls...)
}

func offeredIDs(o inventory.Outcome) []string {
	var ids []string
	for _, d := range o.Offerable() {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestALockedPhoneIsNotOfferedAndIsOfferedAgainOnceUnlocked(t *testing.T) {
	phone := newLockPhone("R5LOCKED01", "usb:1-1")
	probe := android.Probe{Run: phone.run, Enabled: true}

	// Tick 1: open, with a PIN. Offered, and its descriptor says the lock needs a code.
	phone.set(trust36("0"), lockSettings("PIN"))
	open := probe.Outcome(context.Background())
	if got := offeredIDs(open); len(got) != 1 {
		t.Fatalf("an open phone with a PIN is offered, got %v", got)
	}
	says(t, "the descriptor's lockNeedsCode", open.Offerable()[0].LockNeedsCode, yes())
	if open.HasCaveat() && strings.Contains(open.Reason(), "is locked") {
		t.Fatalf("an open phone is not said to be locked: %q", open.Reason())
	}

	// Tick 2: the screen timed out and the lock delay is over. Not offered, and the platform outcome says why, by name.
	phone.set(trust36("1"), lockSettings("PIN"))
	locked := probe.Outcome(context.Background())
	if !locked.IsAnswered() || len(locked.Offerable()) != 0 {
		t.Fatalf("a phone locked behind its code is not offered, and the platform still answered: %s %v", locked.KindString(), offeredIDs(locked))
	}
	notes := locked.Notes()
	if len(notes) != 1 || notes[0].Device.ID != "R5LOCKED01" || !notes[0].Withheld() || notes[0].What != android.LockedReason("Test Phone") ||
		notes[0].Why != android.LockedWhy || notes[0].Do != android.LockedRemedy || notes[0].Device.Name() != "Test Phone" || notes[0].State != android.LockedState {
		t.Fatalf("the phone is named as the agent shows it, with why and what to do: %+v", notes)
	}
	if strings.Contains(locked.Reason(), "is locked") {
		t.Fatalf("a phone taken out is not a blind spot: it rides a note, which the farm hears on the outcome (farm.BuildReport): %q", locked.Reason())
	}
	if len(locked.Unusable()) != 0 {
		t.Fatal("a locked phone is not the platform's 'unusable' — that list carries adb's own word for a device")
	}

	// Tick 3: somebody entered the code. Offered again, with nothing said about it.
	phone.set(trust34("0"), lockSettings("PIN"))
	again := probe.Outcome(context.Background())
	if got := offeredIDs(again); len(got) != 1 || got[0] != "R5LOCKED01" {
		t.Fatalf("the next tick after unlocking offers it again, got %v", got)
	}
	if len(again.Notes()) != 0 || strings.Contains(again.Reason(), "is locked") {
		t.Fatalf("an unlocked phone carries no lock note: %+v %q", again.Notes(), again.Reason())
	}
}

// A swipe lock showing, and a phone asleep inside its lock delay, both read deviceLocked=0: offered.
func TestASwipeLockOrAPhoneInsideItsLockDelayIsOffered(t *testing.T) {
	phone := newLockPhone("R5SWIPE001", "usb:1-1")
	for _, c := range []struct{ name, trust, creds string }{
		{"swipe lock showing", trust36("0"), lockSettings("NONE")},
		{"PIN, asleep inside the lock delay", trust36("0"), lockSettings("PIN")},
		{"no lock at all", trust34("0"), lockSettings("NONE")},
	} {
		phone.set(c.trust, c.creds)
		o := android.Probe{Run: phone.run, Enabled: true}.Outcome(context.Background())
		if len(o.Offerable()) != 1 || len(o.Notes()) != 0 {
			t.Fatalf("%s: offered with nothing to say, got %v %+v", c.name, offeredIDs(o), o.Notes())
		}
	}
}

func TestALeasedPhoneIsNotJudgedAndItsLockStateIsNotRead(t *testing.T) {
	phone := newLockPhone("R5LEASED01", "usb:1-1")
	phone.set(trust36("1"), lockSettings("PIN")) // locked behind its code — by the run, on purpose
	leased := android.Leased(context.Background(), func(serial string) bool { return serial == "R5LEASED01" })

	o := android.Probe{Run: phone.run, Enabled: true}.Outcome(leased)
	if got := offeredIDs(o); len(got) != 1 {
		t.Fatalf("a leased phone is never taken out, locked or not: %v", got)
	}
	if phone.asked("trust") != 0 {
		t.Fatal("a leased phone's lock state is not even read")
	}
	if phone.asked("lock_settings") != 1 {
		t.Fatal("whether its lock needs a code IS read: the descriptor carries it to whoever leases the phone")
	}
	says(t, "a leased phone's lockNeedsCode", o.Offerable()[0].LockNeedsCode, yes())
	if len(o.Notes()) != 0 {
		t.Fatalf("nothing is said about a leased phone's lock: %+v", o.Notes())
	}

	// The lease is given back, still locked: the next tick judges it again.
	o = android.Probe{Run: phone.run, Enabled: true}.Outcome(android.Leased(context.Background(), func(string) bool { return false }))
	if len(o.Offerable()) != 0 || phone.asked("trust") != 1 {
		t.Fatalf("once given back, a phone locked behind its code is judged and taken out: %v, trust read %d time(s)", offeredIDs(o), phone.asked("trust"))
	}
}

func TestCannotTellKeepsThePhoneOfferedAndSaysWhy(t *testing.T) {
	for _, c := range []struct{ name, trust, creds, says string }{
		{"the lock state could not be read", "", lockSettings("PIN"), "whether it is locked could not be read"},
		{"the trust service is not there", "Can't find service: trust\n", lockSettings("PIN"), "whether it is locked could not be read"},
		{"locked, and the lock type unread", trust36("1"), "", "whether its lock needs a code could not be read"},
		{"locked, and the reads disagree", trust36("1"), lockSettings("NONE"), "reads as needing no code"},
	} {
		phone := newLockPhone("R5UNTOLD01", "usb:1-1")
		phone.set(c.trust, c.creds)
		o := android.Probe{Run: phone.run, Enabled: true}.Outcome(context.Background())
		if len(o.Offerable()) != 1 {
			t.Fatalf("%s: cannot tell never takes a phone out, got %v", c.name, offeredIDs(o))
		}
		notes := o.Notes()
		if len(notes) != 1 || notes[0].Do != "" || !strings.Contains(notes[0].What, c.says) || !strings.Contains(notes[0].What, "stays offered") {
			t.Fatalf("%s: one note, asking nothing, saying which read did not settle it: %+v", c.name, notes)
		}
		if strings.Contains(o.Reason(), "is locked") {
			t.Fatalf("%s: the farm is told nothing about a phone the agent cannot judge: %q", c.name, o.Reason())
		}
		if strings.Contains(notes[0].What, "Owner") {
			t.Fatalf("%s: nothing a dump said is repeated, the user's name least of all: %q", c.name, notes[0].What)
		}
	}
}

// AN EMULATOR is measured the same way, and named by its virtual device's name.
func TestAnEmulatorIsJudgedTheSameWayAndNamedAsTheAgentShowsIt(t *testing.T) {
	phone := newLockPhone("emulator-5554", "")
	phone.set(trust36("1"), lockSettings("PASSWORD"))
	run := func(ctx context.Context, args ...string) (string, error) {
		if len(args) == 5 && args[3] == "getprop" && args[4] == "ro.boot.qemu.avd_name" {
			return "Lock_Test_AVD\n", nil
		}
		return phone.run(ctx, args...)
	}
	o := android.Probe{Run: run, Enabled: true, EmulatorPorts: thisAccountRunsEveryEmulator}.Outcome(context.Background())
	if len(o.Offerable()) != 0 || len(o.Notes()) != 1 || o.Notes()[0].What != android.LockedReason("Lock_Test_AVD") {
		t.Fatalf("an emulator locked behind its code is not offered, and named by its AVD: %v %+v", offeredIDs(o), o.Notes())
	}
}

// TWO PHONES, one locked: the other is offered, and the install caveat — a blind spot about every attached phone — is kept.
func TestOneLockedPhoneDoesNotTakeTheOtherOrTheInstallCaveatWithIt(t *testing.T) {
	listing := "List of devices attached\nR5OPEN0001 device usb:1-1 transport_id:3\nR5SHUT0001 device usb:1-2 transport_id:4\n"
	run := func(_ context.Context, args ...string) (string, error) {
		switch {
		case args[0] == "devices":
			return listing, nil
		case len(args) == 5 && args[4] == "trust":
			if args[1] == "R5SHUT0001" {
				return trust36("1"), nil
			}
			return trust36("0"), nil
		case len(args) == 5 && args[4] == "lock_settings":
			return lockSettings("PATTERN"), nil
		}
		return "", nil
	}
	o := android.Probe{Run: run, Enabled: true}.Outcome(context.Background())
	if got := offeredIDs(o); len(got) != 1 || got[0] != "R5OPEN0001" {
		t.Fatalf("only the open phone is offered, got %v", got)
	}
	if !strings.Contains(o.Reason(), "on 2 of 2 attached device(s)") || !strings.Contains(o.Remedy(), "allow installs over USB") {
		t.Fatalf("the install caveat stays, counting the locked phone, which is still attached: %q / %q", o.Reason(), o.Remedy())
	}
	if notes := o.Notes(); len(notes) != 1 || notes[0].Device.ID != "R5SHUT0001" || notes[0].What != android.LockedReason("R5SHUT0001") {
		t.Fatalf("one note, about the locked phone, named by its id when it said no model: %+v", notes)
	}
}

// NO CODE IS EVER TRIED: every call the probe makes, in every state, is a read. No input, no key, no lock or unlock, no
// locksettings, no settings write, no window manager command.
func TestNoInputLocksettingsOrSettingsWriteIsEverSent(t *testing.T) {
	phone := newLockPhone("R5READONLY", "usb:1-1")
	leased := false
	ctx := android.Leased(context.Background(), func(string) bool { return leased })
	for _, state := range []struct{ trust, creds string }{
		{trust36("0"), lockSettings("PIN")}, {trust36("1"), lockSettings("PIN")}, {trust34("1"), lockSettings("NONE")},
		{"", ""}, {trust36("1"), lockSettings("PASSWORD")},
	} {
		phone.set(state.trust, state.creds)
		android.Probe{Run: phone.run, Enabled: true}.Outcome(ctx)
		leased = !leased
	}
	allowed := regexp.MustCompile(`^(devices -l|-s \S+ shell (getprop \S+|dumpsys (trust|lock_settings)|settings get (global|secure|system) \S+))$`)
	for _, call := range phone.everyCall() {
		line := strings.Join(call, " ")
		if !allowed.MatchString(line) {
			t.Fatalf("the probe sent something that is not a read: %q", line)
		}
		for _, word := range []string{"input", "keyevent", "locksettings", "settings put", "settings delete", " wm ", "svc "} {
			if strings.Contains(" "+line+" ", word) {
				t.Fatalf("the probe sent %q: %q", word, line)
			}
		}
	}
	if phone.asked("trust") == 0 || phone.asked("lock_settings") == 0 {
		t.Fatal("instrument guard: the run made no lock reads, so it proved nothing")
	}
}

// ── both reads are paid every tick, and the census says so ───────────────────────────────────────────────────────────────

// dumpsysReads discovers, from the package's own sources, every service this probe dumps per device. WALKED, never listed.
func dumpsysReads(t *testing.T, sources map[string]string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	for _, source := range sources {
		for _, m := range regexp.MustCompile(`dumpsys\(ctx, [A-Za-z.]+, "([^"]+)"\)`).FindAllStringSubmatch(source, -1) {
			found[m[1]] = true
		}
	}
	return found
}

func TestEveryDumpsysReadIsClassifiedAndPaidEveryTick(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sources[f] = string(data)
	}
	// INSTRUMENT GUARD: the walk reads what it is handed.
	if planted := dumpsysReads(t, map[string]string{"x.go": `p.dumpsys(ctx, d.ID, "planted")`}); !planted["planted"] || planted["trust"] {
		t.Fatal("the walk must read the source it was handed, not a list beside it")
	}
	found := dumpsysReads(t, sources)
	if !found["trust"] || !found["lock_settings"] {
		t.Fatalf("instrument guard: the walk must see both lock reads, saw %v", found)
	}
	classified := map[string]android.PerTickRead{}
	for _, r := range android.PerTickReads {
		classified[r.Value] = r
	}
	for service := range found {
		entry, ok := classified["dumpsys "+service]
		if !ok {
			t.Fatalf("dumpsys %s runs every tick — classify it in PerTickReads with what it costs", service)
		}
		if entry.Cached {
			t.Fatalf("dumpsys %s is a lock read: its answer changes between ticks, and a cached one would keep offering a locked phone", service)
		}
		if entry.Changes == "" || entry.Cost == "" {
			t.Fatalf("dumpsys %s: say what would change its answer, and what it costs", service)
		}
	}
	for _, r := range android.PerTickReads {
		if service, ok := strings.CutPrefix(r.Value, "dumpsys "); ok && !found[service] {
			t.Fatalf("%q is classified but the probe no longer reads it", r.Value)
		}
	}

	// And paid every tick, through the probe itself: three ticks, three of each.
	phone := newLockPhone("R5EVERYTCK", "usb:1-1")
	phone.set(trust36("0"), lockSettings("PIN"))
	probe := android.Probe{Run: phone.run, Enabled: true, Confirmations: android.NewInstallConfirmations()}
	for range 3 {
		probe.Outcome(context.Background())
	}
	if phone.asked("trust") != 3 || phone.asked("lock_settings") != 3 {
		t.Fatalf("both lock reads are made every tick, never remembered: trust %d, lock_settings %d", phone.asked("trust"), phone.asked("lock_settings"))
	}
}
