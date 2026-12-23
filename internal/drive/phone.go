// Package drive is what `nth-agent mcp` does to a phone for the AI tool of the person it belongs to: the tools (tools.go), what is done
// with a phone before and after each action (act.go, look.go), and the record of it (record.go).
//
// HOW A PHONE IS REACHED is its platform's driver's to say (driver.go). Android over adb is android.go, and the files that begin with android_;
// the iOS simulators of a Mac and the iPhones on its cable are the package simulator. Every other file here is the same for every platform, and names none.
//
// WHICH PHONES. Those `connect` would offer: on this computer's cable, or an emulator this account runs on it; and, when the AI tool asks for
// them, the iPhones on the cable and the iOS simulators that are open. Asked again before every action. A phone is claimed on the whole machine while it is driven
// (state.HoldPhone), so a test `connect` runs and an AI tool never drive one phone together.
package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// Desk is this computer's phones, as one AI tool may use them.
type Desk struct {
	Driver     Driver                                      // how these phones are found, read and touched
	Also       []Driver                                    // the platforms an AI tool gets only when it asks for them
	Hold       func(id string) (release func(), err error) // state.HoldPhone, each driver's Hold around it
	Only       []string                                    // --device, by its own id or by the one an AI tool is given; none = every one offered
	ReadOnly   bool                                        // --read-only
	AppChanges bool                                        // --allow-app-changes
	Log        interface{ Add(sessionlog.Entry) error }    // the session log
	Says       io.Writer                                   // stderr, which the AI tool keeps in its own log
	Now        func() time.Time
	LetGoAfter time.Duration // a phone nobody used for this long is given back
	Account    Account       // where save_test sends a test

	mu       sync.Mutex
	meant    Driver // the platform a call that names no phone is about: the one last listed (platform)
	phones   map[string]*phone
	listed   int      // lists made so far: each one's ids begin with a letter of its own
	secrets  []string // values typed as secret, kept in memory only, so none is ever sent back
	logSaid  bool
	installs []*installing      // installs under way, and those that ended and nobody was told of (install.go)
	done     []sessionlog.Entry // what was done in this session, as the log has it: an action's number is its place here, from 1
	// saw is the screen each action that touched a phone left there, by the action's number, and last is each phone's last such action (checks.go)
	saw  map[int]*reading
	last map[string]int
	// toldSaved is the apps for which a Words.Saved was said already, with those words
	toldSaved map[string]bool
}

// letGoAfter is LetGoAfter's default: long enough for an AI tool to think, short enough that `connect` gets the phone back.
const letGoAfter = 5 * time.Minute

// phone is one device in use.
type phone struct {
	inventory.Offerable
	release func()
	only    bool // it was chosen without being named, as the only one there was
	idle    *time.Timer
	list    *screen.List // the latest list of its elements, whose ids are good
	on      Driver       // its platform
	dev     Device       // its hands and eyes
}

// trouble is a call that could not do what was asked, in the words the AI tool is given: what is wrong, and what to do next.
type trouble struct{ words string }

func (t trouble) Error() string { return t.words }

func sayf(format string, a ...any) error { return trouble{fmt.Sprintf(format, a...)} }

var serialShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\-]{0,127}$`)

// platform is the one a call means that names none: the one whose devices the AI tool listed last. Before it listed any it is the Desk's
// own, unless this AI tool was set up for phones of another one alone.
func (d *Desk) platform() Driver {
	if d.meant != nil {
		return d.meant
	}
	if only := d.only(); len(only) > 0 {
		first := d.ownerOf(only[0])
		if !slices.ContainsFunc(only, func(id string) bool { return d.ownerOf(id) != first }) {
			return first
		}
	}
	return d.Driver
}

// ownerOf is the platform a phone with that id would be of.
func (d *Desk) ownerOf(id string) Driver {
	on, _ := d.known(id)
	return on
}

// known is the platform of the phone a person or an AI tool calls name, and the id the AI tool is given for it.
func (d *Desk) known(name string) (on Driver, id string) {
	for _, other := range d.Also {
		if id := other.IDOf(name); other.Owns(id) {
			return other, id
		}
	}
	return d.Driver, d.Driver.IDOf(name)
}

// only is Only, by the ids the AI tool is given.
func (d *Desk) only() []string {
	ids := make([]string, len(d.Only))
	for i, name := range d.Only {
		_, ids[i] = d.known(name)
	}
	return ids
}

// hide is a text on its way to the AI tool, with no device's own id in it.
func (d *Desk) hide(text string) string {
	for i, id := range d.only() { // one a person named may never have been found here
		text = Hide(text, d.Only[i], id)
	}
	for _, on := range append([]Driver{d.Driver}, d.Also...) {
		text = on.Hide(text)
	}
	return text
}

// offered is the phones of a platform that the AI tool may use now, and the ones it may not with the reason, from a whole probe.
func (d *Desk) offered(ctx context.Context, on Driver) ([]inventory.Offerable, inventory.Outcome, error) {
	o, err := on.Devices(ctx)
	if err != nil {
		return nil, o, err
	}
	if !o.IsAnswered() {
		return nil, o, sayf("This computer's phones could not be read: %s. %s", strings.TrimSuffix(o.Reason(), "."), fullStop(o.Remedy()))
	}
	var phones []inventory.Offerable
	for _, p := range o.Offerable() {
		if d.allowed(p.ID) {
			phones = append(phones, p)
		}
	}
	return phones, o, nil
}

func (d *Desk) allowed(id string) bool {
	return len(d.Only) == 0 || slices.Contains(d.only(), id)
}

// pick is the phone a call is about: the one it names, the one its element id belongs to, or the only one there is. It is
// claimed for this AI tool. first, when there is one, is run beside the question whether a phone already claimed is still offered: it
// only reads, and what it read of a phone that is not is thrown away. Callers hold d.mu, and keep the phone when they are done with it:
// no idle time runs while it is in use.
func (d *Desk) pick(ctx context.Context, serial, id string, first func(p *phone)) (*phone, error) {
	if serial == "" && id != "" {
		for _, p := range d.phones {
			if p.list != nil && p.list.Find(id) != nil {
				serial = p.ID
			}
		}
	}
	on := d.platform()
	if serialShape.MatchString(serial) {
		on, serial = d.known(serial)
	} else if serial != "" {
		return nil, notOffered(on, serial)
	} else if used := d.used(on); len(used) == 1 && used[0].only { // the only phone there was when this AI tool began is still the one it means
		serial = used[0].ID
	}
	if serial != "" && !d.allowed(serial) {
		return nil, notOffered(on, serial)
	}
	if p := d.phones[serial]; p != nil {
		p.idle.Stop()
		var still bool
		var err error
		asked := make(chan struct{})
		go func() {
			defer close(asked)
			_, err = timed(ctx, "offered", func() (string, error) {
				var err error
				still, err = on.StillHere(ctx, serial)
				return "", err
			})
		}()
		if first != nil {
			first(p)
		}
		<-asked
		if err != nil {
			d.keep(p)
			return nil, d.inWords(ctx, p, err)
		}
		if still {
			return p, nil
		}
		d.letGo(p)
	}
	phones, o, err := d.offered(ctx, on)
	if err != nil {
		return nil, err
	}
	for _, p := range phones {
		if p.ID == serial || (serial == "" && len(phones) == 1) {
			return d.claim(on, p, serial == "")
		}
	}
	for _, n := range o.Notes() {
		if n.Withheld() && d.allowed(n.Device.ID) && (n.Device.ID == serial || (serial == "" && len(phones) == 0)) {
			return nil, locked(n.Device.Name())
		}
	}
	for _, u := range o.Unusable() {
		if line, waits := on.Unusable(u); waits && u.ID == serial && on.Words(serial).Real != "" { // it is here, and waits for a step of the person's
			return nil, trouble{line}
		}
	}
	switch {
	case serial != "":
		return nil, notOffered(on, serial)
	case len(phones) == 0:
		return nil, trouble{strings.Join(d.notUsable(on, o), "\n")}
	}
	mixed := ofSeveralKinds(on, phones)
	ids := make([]string, len(phones))
	for i, p := range phones {
		ids[i] = p.ID + " (" + p.Name()
		if mixed {
			ids[i] += ", " + withArticle(on.Words(p.ID).Noun)
		}
		ids[i] += ")"
	}
	if mixed { // which of them is meant is the person's to say, and never this program's or the AI tool's to guess
		words := on.Words("")
		return nil, sayf("More than one %s is %s. Ask the person which one they mean, unless they said so, and say it with device: %s.", words.Noun, words.Here, strings.Join(ids, ", "))
	}
	words := on.Words(phones[0].ID)
	return nil, sayf("More than one %s is %s. Say which with device: %s.", words.Noun, words.Here, strings.Join(ids, ", "))
}

// ofSeveralKinds says whether these devices of one platform are not all of a kind.
func ofSeveralKinds(on Driver, phones []inventory.Offerable) bool {
	return slices.ContainsFunc(phones, func(p inventory.Offerable) bool { return on.Words(p.ID).Noun != on.Words(phones[0].ID).Noun })
}

// withArticle is a device's noun with its article.
func withArticle(noun string) string {
	if noun != "" && strings.ContainsRune("aeiouAEIOU", rune(noun[0])) {
		return "an " + noun
	}
	return "a " + noun
}

// used is the phones of a platform that are in use here.
func (d *Desk) used(on Driver) []*phone {
	var used []*phone
	for _, p := range d.phones {
		if p.on == on {
			used = append(used, p)
		}
	}
	return used
}

func notOffered(on Driver, serial string) error {
	words := on.Words(serial)
	return sayf("%q is not %s offered here, so nothing was done. Call %s to see the ones that are.", clipped(serial, 60), withArticle(words.Noun), words.List)
}

func locked(name string) error {
	return sayf("%s is locked behind its code. Ask the person to unlock it on the phone, then try again.", name)
}

func (d *Desk) claim(on Driver, o inventory.Offerable, only bool) (*phone, error) {
	if p := d.phones[o.ID]; p != nil {
		p.Offerable, p.only = o, p.only && only
		d.keep(p)
		return p, nil
	}
	release, err := d.Hold(o.ID)
	if err != nil && !errors.Is(err, state.ErrPhoneHeld) {
		return nil, sayf("%s cannot be used: %s", o.Name(), fullStop(err.Error()))
	}
	if held := on.Words(o.ID).Held; err != nil && held != "" {
		return nil, sayf(held, o.Name(), command.Line("connect"))
	}
	if err != nil {
		return nil, sayf("%s is in use: %s, or another AI tool, holds it. Use another %s, or ask the person to stop that one.", o.Name(), command.Line("connect"), on.Words(o.ID).Noun)
	}
	p := &phone{Offerable: o, release: release, only: only, on: on, dev: on.Open(o)}
	if d.phones == nil {
		d.phones = map[string]*phone{}
	}
	d.phones[o.ID] = p
	d.keep(p)
	d.note("an AI tool is using %s (%s)", p.Name(), p.ID)
	return p, nil
}

// keep begins p's idle time again. It is asked as a call ends: counted from its beginning, a long one on a slow phone would end with the
// phone given back, and the AI tool's list of its elements with it.
func (d *Desk) keep(p *phone) {
	after := d.LetGoAfter
	if after <= 0 {
		after = letGoAfter
	}
	if p.idle != nil {
		p.idle.Stop()
	}
	var timer *time.Timer
	var ended func()
	ended = func() {
		// THE TIMER NEVER WAITS FOR A CALL. One that holds the Desk may wait a long while, for an install say, and a timer that waited on it
		// would be a goroutine that nothing can count as asleep (a test's clock then stands still). So it looks again a little later: a call
		// that used p began its idle time again meanwhile, and this finds a new one; after any other, p is given back as it would have been.
		if !d.mu.TryLock() {
			time.AfterFunc(busyAgain, ended)
			return
		}
		defer d.mu.Unlock()
		if d.phones[p.ID] == p && p.idle == timer {
			d.letGo(p)
		}
	}
	timer = time.AfterFunc(after, ended)
	p.idle = timer
}

// busyAgain is how soon an idle time that ended during a call looks again.
const busyAgain = time.Second

func (d *Desk) letGo(p *phone) {
	if p.idle != nil {
		p.idle.Stop()
	}
	p.dev.Close()
	for _, in := range slices.Clone(d.installs) {
		if in.serial == p.ID && in.running() {
			d.drop(in)
		}
	}
	delete(d.phones, p.ID)
	p.release()
	d.note("%s (%s) was given back", p.Name(), p.ID)
}

// LetGo gives every phone back.
func (d *Desk) LetGo() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.phones {
		d.letGo(p)
	}
}

func (d *Desk) note(format string, a ...any) {
	if d.Says != nil {
		fmt.Fprint(d.Says, d.hide(fmt.Sprintf("nth-agent: "+format+"\n", a...)))
	}
}

// late is an answer of p's that did not come in its time, in words. THE COMPUTER IS ASKED WHETHER THE PHONE IS STILL THERE, since only a phone that is
// gone needs its cable checked. One that is there may have done what was asked before its time was up, so nothing says "try again".
func (d *Desk) late(ctx context.Context, p *phone) error {
	if err := d.there(ctx, p); err != nil {
		return err
	}
	words := p.on.Words(p.ID)
	if words.Late != "" {
		return sayf(words.Late, p.Name())
	}
	return sayf("%s is still %s, but took too long to answer. It may be very busy, and may have done what was asked. Call screen to see before doing it again. "+
		"If this goes on, ask the person to %s.", p.Name(), words.Here, words.Restart)
}

// there asks the computer, which answers at once, whether p is still attached, and says what to do when it is not.
func (d *Desk) there(ctx context.Context, p *phone) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), stillThereWithin)
	defer stop()
	words := p.on.Words(p.ID)
	switch still, err := p.on.StillHere(ctx, p.ID); {
	case errors.Is(err, ErrAway):
		return p.away()
	case err != nil:
		return sayf("%s did not answer in time, and neither did %s. %s, then call %s.", p.Name(), words.Program, words.Unheard, words.List)
	case !still:
		return p.gone()
	}
	return nil
}

// stillThereWithin bounds that question, which the computer answers at once.
const stillThereWithin = 5 * time.Second

// away is a phone that is not here for now. It is kept, with its helper and the list of its elements, and nothing says that it was let go.
func (p *phone) away() error { return sayf(p.on.Words(p.ID).Away, p.Name()) }

func (p *phone) gone() error {
	words := p.on.Words(p.ID)
	return sayf("%s is no longer %s. Ask the person to %s, then call %s.", p.Name(), words.Here, words.Back, words.List)
}

// inWords is something p did not do, in the words the AI tool is given. What the platform knows of it goes before what the device said.
func (d *Desk) inWords(ctx context.Context, p *phone, err error) error {
	name := p.Name()
	var t trouble
	if errors.As(err, &t) {
		return t
	}
	switch {
	case errors.Is(err, ErrAway):
		return p.away()
	case errors.Is(err, ErrLocked):
		return locked(name)
	}
	var no Refused
	refused := errors.As(err, &no)
	if !refused && errors.Is(err, context.DeadlineExceeded) {
		return d.late(ctx, p)
	}
	if known := p.on.Explain(name, err); errors.Is(known, ErrGone) {
		return p.gone()
	} else if known != nil {
		return known
	}
	said := strings.Join(strings.Fields(err.Error()), " ")
	if refused {
		said, _, _ = strings.Cut(no.Said, "\n")
	}
	return sayf("%s did not do it: %s", name, fullStop(d.mask(clipped(d.hide(said), 200))))
}

// ── A SECRET NEVER COMES BACK ────────────────────────────────────────────────────────────────────────────────────────

const hidden = sessionlog.Hidden

func (d *Desk) remember(secret string) {
	if secret != "" && !slices.Contains(d.secrets, secret) {
		d.secrets = append(d.secrets, secret)
		slices.SortFunc(d.secrets, func(a, b string) int { return len(b) - len(a) }) // the longest first
	}
}

// mask takes every secret typed in this session out of a text. A short one (a card's three digits) is taken out only where it
// stands alone, since it would be in half the words of a screen.
func (d *Desk) mask(text string) string {
	for _, secret := range d.secrets {
		if text == secret {
			return hidden
		}
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, hidden)
			continue
		}
		words := strings.Split(text, " ")
		for i, w := range words {
			if strings.Trim(w, `.,:;"'()[]`) == secret {
				words[i] = strings.Replace(w, secret, hidden, 1)
			}
		}
		text = strings.Join(words, " ")
	}
	return text
}

func fullStop(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ".") || strings.HasSuffix(s, "…") {
		return s
	}
	return s + "."
}

func clipped(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}

// nextLetter is the beginning of the ids of one more list: a, b, … z, aa, ab, …, never the same twice.
func (d *Desk) nextLetter() string {
	n := d.listed
	d.listed++
	var s []byte
	for {
		s = append([]byte{byte('a' + n%26)}, s...)
		if n = n/26 - 1; n < 0 {
			return string(s)
		}
	}
}

func answer(words string) mcp.Answer { return mcp.Text(words) }

func failed(err error) mcp.Answer {
	a := mcp.Text(err.Error())
	a.Failed = true
	return a
}

// IsSerial says whether s has the shape of a phone's id.
func IsSerial(s string) bool { return serialShape.MatchString(s) }
