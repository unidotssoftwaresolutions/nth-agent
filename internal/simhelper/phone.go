package simhelper

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── THE HELPER ON A REAL IPHONE ──────────────────────────────────────────────────────────────────────────────────────
//
// It is the same source, built once more: signed by the person's own Apple team for their own iPhone (phone_build.go). What differs from a
// simulator:
//   - A PERSON SAYS YES FIRST. Signing makes Apple add the iPhone to their team, so only `setup-ios` builds. A start with nothing built says so.
//   - IT STAYS ON THE IPHONE, stopped while nobody uses it. iOS forgets that a person trusts a developer when the last app of that developer
//     goes, so taking it off each time could cost a person with a free account that step each time. `setup-ios --remove` takes it off.
//   - Apple's devicectl starts and ends it (internal/wda), and the agent reaches it over the cable, through a port of 127.0.0.1.
//   - ONLY THE CABLE IS USED. devicectl also finds an iPhone over Wi-Fi, so it is asked nothing while the cable is out: not whether the helper
//     still runs, and not to end it. One that was let go meanwhile is ended by the next start, or by `setup-ios --remove`.
//
// ONLY WHO HOLDS THE IPHONE (state.HoldPhone) may start it or take it off: one that runs is ended first, since then it is nobody's.

// Phone is one real iPhone on this Mac's cable.
type Phone struct {
	UDID          string // which is never printed
	Name          string // as its owner calls it; "" when it keeps that to itself
	IOS           string // "27.2"; "" when it did not say
	Trusts        bool   // it trusts this Mac
	Unnoticed     bool   // it does, and Apple's own tools do not know it yet
	DeveloperMode bool   // not known to be off
}

// Called is the iPhone in the middle of a sentence.
func (p Phone) Called() string {
	if p.Name == "" {
		return "this iPhone"
	}
	return p.Name
}

func (p Phone) first() string { // and at its beginning
	if p.Name == "" {
		return "This iPhone"
	}
	return p.Name
}

// lowestIOS is the oldest iOS the helper runs on: Apple's own test runner in it needs that, and so does devicectl.
const lowestIOS = 17

// PhoneID is the helper's bundle id for one Apple team, made from the team alone: a bundle id belongs to one team at Apple, so two teams cannot
// share one, and the same team gets the same on every Mac, which uses up one App ID and not one for each Mac.
func PhoneID(team string) string {
	sum := sha256.Sum256([]byte(team))
	return "com.nthcase.agent.helper." + hex.EncodeToString(sum[:])[:10]
}

// onAPhone is that id as the app has it on an iPhone: Xcode adds the ending to a test runner's.
func onAPhone(id string) string { return id + ".xctrunner" }

var (
	phoneShape   = regexp.MustCompile(`^(?:[0-9A-Fa-f]{8}-[0-9A-Fa-f]{16}|[0-9a-f]{40})$`)
	phoneIDShape = regexp.MustCompile(`^com\.nthcase\.agent\.helper\.[0-9a-f]{10}$`)
)

// IsHelper says whether app is this agent's own helper, on a simulator or on an iPhone, whichever team signed it. A person is never shown it as
// an app of theirs.
func IsHelper(app string) bool {
	id, ending := strings.CutSuffix(app, ".xctrunner")
	return app == BundleID || ending && phoneIDShape.MatchString(id)
}

// Devicectl is Apple's tool for the iPhones, of the Xcode that was found.
func (h *Helper) Devicectl(ctx context.Context) (wda.Runner, error) {
	if h.on.goos != "darwin" {
		return nil, needsAMac
	}
	x, err := h.on.xcode(ctx)
	if err != nil {
		return nil, needsXcode
	}
	return h.on.tool(x.environment()), nil
}

// Phones is the iPhones on this Mac's cable, and never none without a Step that says what to do.
func (h *Helper) Phones(ctx context.Context) ([]Phone, error) {
	if h.on.goos != "darwin" {
		return nil, needsAMac
	}
	x, err := h.on.xcode(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, needsXcode
	}
	attached := h.on.iPhones(ctx)
	if len(attached) == 0 {
		return nil, needsAPhone
	}
	states, err := wda.PhoneStates(ctx, h.on.tool(x.environment()))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, xcodeWaits
	}
	known := map[string]wda.PhoneState{}
	for _, s := range states {
		known[strings.ToUpper(s.UDID)] = s
	}
	var phones []Phone
	for _, a := range attached {
		s := known[strings.ToUpper(a.UDID)]
		// A phone that told usbmuxd its name trusts this Mac: it tells it to no other. devicectl may not have found that out yet.
		p := Phone{UDID: a.UDID, Name: oneLine(first(a.Model, s.Name)), IOS: first(a.OsVersion, s.IOS),
			Trusts: s.Pairing == "paired" || a.Model != "", Unnoticed: s.Pairing != "paired" && s.Pairing != "" && a.Model != "",
			DeveloperMode: s.DeveloperMode != "disabled"}
		// devicectl says nothing of Developer Mode until it has a connection of its own. The iPhone itself does, so that it is not found out
		// one step too late. One that does not answer has not said that it is off.
		if s.DeveloperMode == "" && p.Trusts && !p.Unnoticed && !p.tooOld() {
			if on, err := h.on.developerMode(ctx, a.UDID); err == nil {
				p.DeveloperMode = on
			}
		}
		phones = append(phones, p)
	}
	return phones, nil
}

// iPhonesHere is what usbmuxd has on the cable.
func iPhonesHere(ctx context.Context) []ios.Device {
	var here []ios.Device
	for _, p := range (ios.Probe{List: ios.UsbmuxdLister, Enabled: true}).Outcome(ctx).Offerable() {
		here = append(here, ios.Device{UDID: p.ID, Model: p.Model, OsVersion: p.OsVersion})
	}
	return here
}

// Usable is nil for an iPhone the helper can be put on, and otherwise the first Step it wants, in the order they can be done.
func (p Phone) Usable() error {
	if p.tooOld() {
		return tooOld(p)
	}
	if !p.Trusts {
		return notTrusted
	}
	if p.Unnoticed {
		return notNoticed
	}
	if !p.DeveloperMode {
		return developerModeOff
	}
	return nil
}

func (p Phone) tooOld() bool {
	major, _, _ := strings.Cut(p.IOS, ".")
	n, err := strconv.Atoi(major)
	return err == nil && n < lowestIOS
}

// OlderXcode is the iOS version this Mac's Xcode is made for, when the iPhone's is a whole number newer, and otherwise "". Apple says that an Xcode
// works with later ones too, so it is no Step: it is told before the person says yes, since the helper may not start there.
func (h *Helper) OlderXcode(ctx context.Context, p Phone) string {
	x, err := h.on.xcode(ctx)
	if err != nil {
		return ""
	}
	if _, byFar := olderThan(x.madeForIOS(), p.IOS); byFar {
		return x.madeForIOS()
	}
	return ""
}

// olderThan compares two iOS versions by their first two numbers: older, and byFar when the first number is. A third number never matters to
// Xcode, and a version that cannot be read is not older.
func olderThan(one, other string) (older, byFar bool) {
	numbers := func(version string) (whole, part int, ok bool) {
		parts := strings.Split(version, ".")
		whole, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, 0, false
		}
		if len(parts) > 1 {
			if part, err = strconv.Atoi(parts[1]); err != nil {
				return 0, 0, false
			}
		}
		return whole, part, true
	}
	a, b, read := numbers(one)
	c, d, also := numbers(other)
	if !read || !also {
		return false, false
	}
	return a < c || a == c && b < d, a < c
}

// Teams is the Apple teams this Mac can sign as, and never none without a Step.
func (h *Helper) Teams(ctx context.Context) ([]ios.Team, error) {
	teams, err := h.on.teams(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(teams) == 0 {
		return nil, noAccount
	}
	for i := range teams {
		if teams[i].Name = oneLine(teams[i].Name); teams[i].Name == "" {
			teams[i].Name = "an Apple team without a name"
		}
	}
	return teams, nil
}

// oneLine is a name a person gave, fit for a sentence on a terminal.
func oneLine(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 {
			return ' '
		}
		return r
	}, name)), " ")
	if cut := []rune(name); len(cut) > 60 {
		name = string(cut[:59]) + "…"
	}
	return name
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ── WHAT IS REMEMBERED OF AN IPHONE ──────────────────────────────────────────────────────────────────────────────────

// record is what the agent keeps of an iPhone it set up, in its own folder. IT HOLDS NO TEAM: the bundle id tells one team from another.
type record struct {
	ID    string `json:"id"`    // the helper's bundle id, which stands for the team that was chosen
	Built string `json:"built"` // the built helper that was put on the iPhone last
	Place string `json:"place"` // the folder iOS gave it: another one means that somebody else put another one there since
}

const records = "iphone-"

func (h *Helper) recordOf(p Phone) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(p.UDID)))
	return filepath.Join(h.folder, records+hex.EncodeToString(sum[:8])+".json")
}

func (h *Helper) remembered(p Phone) (kept record) {
	data, err := os.ReadFile(h.recordOf(p))
	if err != nil || json.Unmarshal(data, &kept) != nil || !phoneIDShape.MatchString(kept.ID) {
		return record{}
	}
	return kept
}

func (h *Helper) remember(p Phone, r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(h.recordOf(p), append(data, '\n'), 0o600) // in a folder that is this account's alone
}

// Chosen is the team that was chosen for this iPhone, when it is still among teams.
func (h *Helper) Chosen(p Phone, teams []ios.Team) (ios.Team, bool) {
	id := h.remembered(p).ID
	for _, t := range teams {
		if PhoneID(t.ID) == id {
			return t, true
		}
	}
	return ios.Team{}, false
}

// ── STARTING, WATCHING, STOPPING ─────────────────────────────────────────────────────────────────────────────────────

// PhoneReady is nil when the helper is on the iPhone and a start would build and install nothing, and otherwise why not.
func (h *Helper) PhoneReady(ctx context.Context, p Phone) error {
	if h.on.goos != "darwin" {
		return needsAMac
	}
	x, err := h.on.xcode(ctx)
	if err != nil {
		return needsXcode
	}
	kept, _, built, err := h.builtFor(ctx, x, p)
	if err != nil {
		return err
	}
	place, err := wda.PlaceOf(ctx, h.on.tool(x.environment()), p.UDID, onAPhone(kept.ID))
	if err != nil {
		return err
	}
	if place.Folder == "" || place.Folder != kept.Place || kept.Built != built {
		return notSetUp(p)
	}
	return nil
}

// builtFor is the helper that is built for this iPhone: what is remembered, its app, and what tells this one from any other.
func (h *Helper) builtFor(ctx context.Context, x xcode, p Phone) (kept record, app, built string, err error) {
	if !phoneShape.MatchString(p.UDID) {
		return kept, "", "", errors.New("not an iPhone's id")
	}
	if kept = h.remembered(p); kept.ID == "" {
		return kept, "", "", notSetUp(p)
	}
	home, err := h.phoneHome(x, kept.ID)
	if err != nil {
		return kept, "", "", err
	}
	switch h.good(ctx, home, kept.ID, p) {
	case "":
		// Its profile tells one build from the next: the folder keeps its name when only the profile was renewed.
		data, err := os.ReadFile(profileOf(home))
		if err != nil {
			return kept, "", "", err
		}
		sum := sha256.Sum256(data)
		used(home)
		return kept, filepath.Join(home, appName), filepath.Base(home) + "-" + hex.EncodeToString(sum[:6]), nil
	case ranOut:
		return kept, "", "", expired(p)
	}
	return kept, "", "", notSetUp(p)
}

// StartOnPhone starts the helper that setup-ios built, and answers when it has answered. It puts it on the iPhone first when another one is
// there, or none.
func (h *Helper) StartOnPhone(ctx context.Context, p Phone) (*Running, error) {
	if h.on.goos != "darwin" {
		return nil, needsAMac
	}
	x, err := h.on.xcode(ctx)
	if err != nil {
		return nil, needsXcode
	}
	kept, app, built, err := h.builtFor(ctx, x, p)
	if err != nil {
		return nil, err
	}
	on := &onPhone{helper: h, tool: h.on.tool(x.environment()), phone: p, id: onAPhone(kept.ID)}
	if !on.cabled() {
		return nil, ios.ErrNoCable
	}
	// Asked before anything is ended: iOS opens nothing on a locked iPhone, and would have ended the one that runs.
	if locked, err := wda.Locked(ctx, on.tool, p.UDID); err == nil && locked {
		return nil, isLocked(p)
	}
	place, err := wda.PlaceOf(ctx, on.tool, p.UDID, on.id)
	if err != nil {
		return nil, on.could("looked for on", err)
	}
	if place.PID != 0 { // an agent that was killed left it running
		if err := wda.End(ctx, on.tool, p.UDID, on.id); err != nil {
			return nil, on.could("ended on", err)
		}
	}
	if place.Folder == "" || place.Folder != kept.Place || kept.Built != built {
		if err := wda.Install(ctx, on.tool, p.UDID, app); err != nil {
			return nil, on.could("put on", err)
		}
		if place, err = wda.PlaceOf(ctx, on.tool, p.UDID, on.id); err != nil || place.Folder == "" {
			return nil, on.could("found on", err)
		}
		kept.Built, kept.Place = built, place.Folder
		if err := h.remember(p, kept); err != nil {
			return nil, err
		}
	}
	on.folder = place.Folder
	for range 2 {
		var running *Running
		if running, err = h.launchOnPhone(ctx, *on); err == nil {
			return running, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var refused *wda.Refused
		if errors.As(err, &refused) && refused.ForLock() {
			return nil, isLocked(p)
		}
		if errors.As(err, &refused) && refused.ForTrust() { // its signature is good: that was looked at above
			return nil, developerNotTrusted
		}
	}
	return nil, didNotStart(p, x.madeForIOS(), err)
}

// TryOnPhone starts the helper and stops it again, to find out that it works.
func (h *Helper) TryOnPhone(ctx context.Context, p Phone) error {
	running, err := h.StartOnPhone(ctx, p)
	if err != nil {
		return err
	}
	return running.Stop(ctx)
}

func (h *Helper) launchOnPhone(ctx context.Context, on onPhone) (*Running, error) {
	port, err := freePort() // of this Mac. On the iPhone it is most likely free too, and when it is not, the second start has another
	if err != nil {
		return nil, err
	}
	base, stop, err := h.on.forward(on.phone.UDID, uint16(port))
	if err != nil {
		return nil, err
	}
	key := rand.Text()
	running := answering(base, key)
	on.port, on.over = port, make(chan struct{})
	on.close = sync.OnceFunc(func() { close(on.over); stop() })
	running.helper, running.on = h, &on
	if err := running.beginOnPhone(ctx, &on, port, key); err != nil {
		tidy, done := tidying(ctx)
		defer done()
		_ = running.end(tidy)
		return nil, err
	}
	go running.watch()
	return running, nil
}

func (r *Running) beginOnPhone(ctx context.Context, on *onPhone, port int, key string) (err error) {
	ctx, done := within(ctx, r.helper.on.patience)
	defer done()
	if r.pid, err = wda.Launch(ctx, on.tool, on.phone.UDID, on.id, whatItIsGiven(port, key)); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	}
	return r.settles(ctx)
}

// whatItIsGiven is all the helper is started with on an iPhone. iOS writes it to the phone's log, so it is given the key's sum and never the key.
func whatItIsGiven(port int, key string) map[string]string {
	sum := sha256.Sum256([]byte(key))
	return map[string]string{"USE_PORT": strconv.Itoa(port), "NTH_AGENT_KEY_SHA256": hex.EncodeToString(sum[:])}
}

// onPhone is a real iPhone: its apps are processes of its own, which devicectl is asked about.
type onPhone struct {
	helper *Helper
	tool   wda.Runner
	phone  Phone
	id     string // the helper's whole bundle id there
	port   int    // the one it listens on, on the iPhone
	folder string
	over   chan struct{} // closed with the forward
	close  func()        // ends the forward
}

func (o *onPhone) could(done string, err error) error {
	return errors.Join(errors.New("the helper app could not be "+done+" "+o.phone.Called()), err)
}

// cabled: usbmuxd that does not answer has not said that the cable is out.
func (o *onPhone) cabled() bool {
	there, err := o.helper.on.cabled(o.phone.UDID)
	return there || err != nil
}

// alive: a phone that cannot be asked, because its cable is out, has not said that the helper is gone.
func (o *onPhone) alive(ctx context.Context, r *Running) bool {
	if !o.cabled() {
		return true
	}
	pid, err := wda.ProcessIn(ctx, o.tool, o.phone.UDID, o.folder)
	return err != nil || pid == r.pid
}

// lookEvery is how often a helper on an iPhone is looked at. It is asked itself, which takes milliseconds; devicectl, which takes a fifth of a
// second and a process of this Mac, is asked only when it does not answer.
var lookEvery = 2 * time.Second

func (o *onPhone) watch(r *Running) {
	defer o.close()
	for {
		select {
		case <-o.over:
			return
		case <-time.After(lookEvery):
		}
		if !r.answers(context.Background()) && !o.alive(context.Background(), r) {
			return
		}
	}
}

func (o *onPhone) end(ctx context.Context, _ *Running) error {
	defer o.close()
	if !o.cabled() {
		return ios.ErrNoCable
	}
	if err := wda.End(ctx, o.tool, o.phone.UDID, o.id); err != nil {
		return errors.Join(errors.New("the helper app is still running on "+o.phone.Called()), err)
	}
	return nil
}

func (o *onPhone) letGo(context.Context) error { return nil } // it stays

// ── TAKING IT OFF ────────────────────────────────────────────────────────────────────────────────────────────────────

// TakeOffPhone ends the helper and takes it off the iPhone, and says whether it was there. IT IS LOOKED FOR UNDER WHOLE IDS ALONE: the one that
// is remembered, and those made from the teams of this Mac, for an iPhone that was set up from another folder or Mac.
func (h *Helper) TakeOffPhone(ctx context.Context, p Phone) (found bool, err error) {
	if h.on.goos != "darwin" {
		return false, needsAMac
	}
	x, err := h.on.xcode(ctx)
	if err != nil {
		return false, needsXcode
	}
	if !phoneShape.MatchString(p.UDID) {
		return false, errors.New("not an iPhone's id")
	}
	if p.tooOld() { // it was never there
		return false, nil
	}
	if err := p.Usable(); err != nil {
		return false, err
	}
	ids := map[string]bool{}
	if kept := h.remembered(p); kept.ID != "" {
		ids[kept.ID] = true
	}
	teams, _ := h.on.teams(ctx)
	for _, t := range teams {
		ids[PhoneID(t.ID)] = true
	}
	for id := range ids {
		there, err := h.takeOff(ctx, h.on.tool(x.environment()), p, id)
		found = found || there
		if err != nil {
			return found, err
		}
	}
	return found, h.forget(ctx, p)
}

func (h *Helper) takeOff(ctx context.Context, tool wda.Runner, p Phone, id string) (found bool, err error) {
	on := onPhone{phone: p, id: onAPhone(id)}
	if !phoneIDShape.MatchString(id) {
		return false, errors.New("not the helper app's id")
	}
	place, err := wda.PlaceOf(ctx, tool, p.UDID, on.id)
	if err != nil {
		return false, on.could("looked for on", err)
	}
	if place.Folder == "" {
		return false, nil
	}
	if err := wda.End(ctx, tool, p.UDID, on.id); err != nil {
		return true, on.could("ended on", err)
	}
	if err := wda.Uninstall(ctx, tool, p.UDID, on.id); err != nil {
		return true, on.could("taken off", err)
	}
	return true, nil
}

// forget removes what is kept of the iPhone, and the built helper when no other iPhone uses it.
func (h *Helper) forget(ctx context.Context, p Phone) error {
	id := h.remembered(p).ID
	if err := os.Remove(h.recordOf(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if id == "" {
		return nil
	}
	release, err := h.toBuild(ctx)
	if err != nil {
		return err
	}
	defer release()
	entries, _ := os.ReadDir(h.folder)
	for _, e := range entries {
		var other record
		if data, err := os.ReadFile(filepath.Join(h.folder, e.Name())); err == nil && strings.HasPrefix(e.Name(), records) &&
			json.Unmarshal(data, &other) == nil && other.ID == id {
			return nil
		}
	}
	for _, e := range entries {
		if home := filepath.Join(h.folder, e.Name()); e.IsDir() && strings.HasPrefix(e.Name(), forPhones) && whole(home, onAPhone(id)) {
			_ = os.RemoveAll(home)
		}
	}
	return nil
}
