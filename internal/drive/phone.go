// Package drive is what `nth-agent mcp` does to a phone for the AI tool of the person it belongs to: the tools (tools.go), the
// reading of a phone before and after each action (look.go), and the record of it (record.go).
//
// HOW A PHONE IS REACHED. adb, and nothing else: Android's own uiautomator reads the screen, `input` touches it, screencap
// photographs it. Nothing is installed on the phone, and nothing beyond adb is needed here. Every command goes through the
// agent's one guarded runner (android.Asker).
//
// WHICH PHONES. Those `connect` would offer: on this computer's cable, or an emulator this account runs on it. Asked again
// before every action. A phone is claimed on the whole machine while it is driven (state.HoldPhone), so a test `connect` runs
// and an AI tool never drive one phone together.
package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// Desk is this computer's phones, as one AI tool may use them.
type Desk struct {
	Ask          android.Asker
	Probe        func(ctx context.Context) inventory.Outcome            // who is here, and what each one is
	StillOffered func(ctx context.Context, serial string) (bool, error) // the one quick question before each action
	Hold         func(serial string) (release func(), err error)        // state.HoldPhone
	Only         []string                                               // --device; none = every one offered
	ReadOnly     bool                                                   // --read-only
	AppChanges   bool                                                   // --allow-app-changes
	Log          interface{ Add(sessionlog.Entry) error }               // the session log
	Says         io.Writer                                              // stderr, which the AI tool keeps in its own log
	Now          func() time.Time
	LetGoAfter   time.Duration        // a phone nobody used for this long is given back
	ReadAhead    bool                 // read the screen while the AI tool thinks (glance.go)
	Computer     func() android.Where // where adb's install step is read from; nil = this one. A TEST SEAM
	Account      Account              // where save_test sends a test

	mu       sync.Mutex
	phones   map[string]*phone
	listed   int      // lists made so far: each one's ids begin with a letter of its own
	secrets  []string // values typed as secret, kept in memory only, so none is ever sent back
	logSaid  bool
	installs []*installing      // installs under way, and those that ended and nobody was told of (install.go)
	done     []sessionlog.Entry // what was done in this session, as the log has it: an action's number is its place here, from 1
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

	seen     *look             // the last reading a picture proves
	restless bool              // the last reading had none: something on the screen moves all the time
	bar      int               // one more than the bytes of its status bar, 0 while they are not known
	ahead    *ahead            // a reading under way
	opens    map[string]string // what each app's icon opens, once asked
}

// trouble is a call that could not do what was asked, in the words the AI tool is given: what is wrong, and what to do next.
type trouble struct{ words string }

func (t trouble) Error() string { return t.words }

func sayf(format string, a ...any) error { return trouble{fmt.Sprintf(format, a...)} }

var serialShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:\-]{0,127}$`)

// offered is the phones the AI tool may use now, and the ones it may not with the reason, from a whole probe.
func (d *Desk) offered(ctx context.Context) ([]inventory.Offerable, inventory.Outcome, error) {
	o := d.Probe(ctx)
	if android.IsNotInstalled(o) {
		computer := android.ThisMachine
		if d.Computer != nil {
			computer = d.Computer
		}
		return nil, o, trouble{android.NoAdbHere(computer())}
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

func (d *Desk) allowed(serial string) bool {
	return len(d.Only) == 0 || slices.Contains(d.Only, serial)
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
	if serial == "" && len(d.phones) == 1 {
		for _, p := range d.phones { // the only phone there was when this AI tool began is still the one it means
			if p.only {
				serial = p.ID
			}
		}
	}
	if serial != "" && (!serialShape.MatchString(serial) || !d.allowed(serial)) {
		return nil, notOffered(serial)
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
				still, err = d.StillOffered(ctx, serial)
				return "", err
			})
		}()
		if first != nil {
			first(p)
		}
		<-asked
		if err != nil {
			d.keep(p)
			return nil, d.adbTrouble(ctx, p, err)
		}
		if still {
			return p, nil
		}
		d.letGo(p)
	}
	phones, o, err := d.offered(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range phones {
		if p.ID == serial || (serial == "" && len(phones) == 1) {
			return d.claim(p, serial == "")
		}
	}
	for _, n := range o.Notes() {
		if n.Withheld() && d.allowed(n.Device.ID) && (n.Device.ID == serial || (serial == "" && len(phones) == 0)) {
			return nil, locked(n.Device.Name())
		}
	}
	switch {
	case serial != "":
		return nil, notOffered(serial)
	case len(phones) == 0:
		return nil, trouble{strings.Join(d.notUsable(o), "\n")}
	}
	ids := make([]string, len(phones))
	for i, p := range phones {
		ids[i] = p.ID + " (" + p.Name() + ")"
	}
	return nil, sayf("More than one phone is attached. Say which with device: %s.", strings.Join(ids, ", "))
}

func notOffered(serial string) error {
	return sayf("%q is not a phone offered here, so nothing was done. Call devices to see the ones that are.", clipped(serial, 60))
}

func locked(name string) error {
	return sayf("%s is locked behind its code. Ask the person to unlock it on the phone, then try again.", name)
}

func (d *Desk) claim(o inventory.Offerable, only bool) (*phone, error) {
	if p := d.phones[o.ID]; p != nil {
		p.Offerable, p.only = o, p.only && only
		d.keep(p)
		return p, nil
	}
	release, err := d.Hold(o.ID)
	if err != nil && !errors.Is(err, state.ErrPhoneHeld) {
		return nil, sayf("%s cannot be used: %s", o.Name(), fullStop(err.Error()))
	}
	if err != nil {
		return nil, sayf("%s is in use: %s, or another AI tool, holds it. Use another phone, or ask the person to stop that one.", o.Name(), command.Line("connect"))
	}
	p := &phone{Offerable: o, release: release, only: only}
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
	timer = time.AfterFunc(after, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.phones[p.ID] == p && p.idle == timer {
			d.letGo(p)
		}
	})
	p.idle = timer
}

func (d *Desk) letGo(p *phone) {
	if p.idle != nil {
		p.idle.Stop()
	}
	p.settle()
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
		fmt.Fprintf(d.Says, "nth-agent: "+format+"\n", a...)
	}
}

// shell runs one command line on the phone and gives what it printed. Every word of the line is the agent's own, or one that
// was held to a shape first (appShape, partShape); a person's text goes by input, never in the line.
func (d *Desk) shell(ctx context.Context, p *phone, input, line string) (string, error) {
	return timed(ctx, "shell", func() (string, error) {
		out, err := d.Ask(ctx, android.Question{Args: []string{"-s", p.ID, "shell", line}, Input: input})
		return string(out), err
	})
}

// late is an answer of p's that did not come in its time, in words. ADB IS ASKED WHETHER THE PHONE IS STILL THERE, since only a phone that is
// gone needs its cable checked. One that is there may have done what was asked before its time was up, so nothing says "try again".
func (d *Desk) late(ctx context.Context, p *phone) error {
	if err := d.there(ctx, p); err != nil {
		return err
	}
	return sayf("%s is still attached, but took too long to answer. It may be very busy, and may have done what was asked. Call screen to see before doing it again. "+
		"If this goes on, ask the person to restart the phone.", p.Name())
}

// there asks adb, which answers at once, whether p is still attached, and says what to do when it is not.
func (d *Desk) there(ctx context.Context, p *phone) error {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), stillThereWithin)
	defer stop()
	switch still, err := d.StillOffered(ctx, p.ID); {
	case err != nil:
		return sayf("%s did not answer in time, and neither did adb. Check its cable, then call devices.", p.Name())
	case !still:
		return gone(p.Name())
	}
	return nil
}

// stillThereWithin bounds that question, which adb's own server answers at once.
const stillThereWithin = 5 * time.Second

func gone(name string) error {
	return sayf("%s is no longer attached. Ask the person to check the cable, then call devices.", name)
}

// adbTrouble is an adb command for p that failed, in words.
func (d *Desk) adbTrouble(ctx context.Context, p *phone, err error) error {
	name := p.Name()
	var t trouble
	if errors.As(err, &t) {
		return t
	}
	var no errNotDone
	if errors.As(err, &no) {
		return d.refusal(name, no.said)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return d.late(ctx, p)
	}
	if reason, remedy, ok := android.ServerRefusal(err, runtime.GOOS); ok {
		return sayf("%s: %s. %s", name, reason, remedy)
	}
	said := strings.ToLower(err.Error())
	if strings.Contains(said, "not found") && strings.Contains(said, "device") || strings.Contains(said, "no devices") || strings.Contains(said, "offline") {
		return gone(name)
	}
	if strings.Contains(said, "unauthorized") {
		return sayf("%s no longer allows this computer. Ask the person to unlock it and tap Allow, then call devices.", name)
	}
	return sayf("%s did not do it: %s", name, fullStop(d.mask(clipped(strings.Join(strings.Fields(err.Error()), " "), 200))))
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
