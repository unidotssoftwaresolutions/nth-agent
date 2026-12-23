package drive

import (
	"context"
	"errors"
	"image"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── KNOWING A SCREEN WITHOUT READING IT AGAIN ────────────────────────────────────────────────────────────────────────
//
// Reading a screen's elements takes a phone about two and a half seconds: uiautomator starts anew each time, and then waits for a
// whole second of stillness that nothing can shorten. Every action needs to know the screen before and after it, so two readings were nearly all
// of its six seconds.
//
// A PICTURE IS THE PROOF INSTEAD. The phone photographs its own screen and sums it up in one number (md5), in under half a second,
// and nothing leaves the phone. A reading whose picture was the same before and after it is kept with that number (look.pic). While the
// screen still has that number, the elements read then are the elements there now, and an id is checked against them exactly
// as it would be against a new reading (internal/screen/same.go). One pixel different, and the screen is read again.
//
// WHAT A PICTURE CANNOT PROVE is not asked of it, and the screen is read as before: when a window keeps itself out of pictures
// (a bank's, which photographs black), when there is more than one display, when the phone does not say, when the picture never holds still.
// The status bar is left out of the sum, since its clock is not the app.
//
// WHAT A REAL PHONE COSTS decided the rest (a mid-range phone of 2022 on a cable; fakephone/pace.go holds its times). A picture and its sum take 0.4 s, and
// two at once take no longer than one. Starting any program takes 0.06 s. The whole picture takes a second to cross the cable, and its
// sum nothing. So the phone is asked short questions side by side, and what their answers mean is decided here and not in its shell.

// windowLines is what is read of every window: whether it is seen, and its flags, to know one that is kept out of pictures.
const windowLines = `mCurrentFocus|mFocusedApp| cur=[0-9]|type=(ITYPE_STATUS_BAR|statusBars) | fl=|^ *Window #|isVisible=`

// The lines that ask what a look says besides the elements. They are asked side by side, each in a shell of its own: two that wrote to one
// pipe could cut each other's lines, and a flag cut in half is a flag not read.
const (
	askWindows = "dumpsys window | grep -E '" + windowLines + "'"
	askAwake   = "dumpsys power | grep mWakefulness="
	askLock    = "dumpsys SurfaceFlinger --display-id | grep '^Display '; echo nth-trust; dumpsys trust | grep 'current):'"
	askSize    = "wm size"
)

// statusBar is the bar's size, as Android 12 and 13, and later ones, write it.
const statusBar = `(?m)^\s*InsetsSource .*?\btype=(ITYPE_STATUS_BAR|statusBars) frame=\[0,0\]\[([0-9]+),([0-9]+)\].* visible=true`

// askPicture takes the screen's picture and prints its width, height, pixel format and colours, then the md5 of every pixel after the first
// skip bytes of them, which are the status bar's. It says whether uiautomator had begun to write the elements by then, and the time.
func askPicture(skip int) string {
	return "screencap 2>/dev/null | { dd bs=4 count=4 2>/dev/null | od -An -tu4; tail -c +" + strconv.Itoa(skip+1) + " | md5sum; }; " +
		"[ -e " + screenFile + " ] && echo nth-late; " + askClock
}

// askClock prints the phone's own clock, which its shell keeps itself.
const askClock = `echo "nth-clock $EPOCHREALTIME"`

// askElements reads the elements. The file is there from the moment uiautomator begins to write it until after the clock is printed.
//
// ITS OWNER ALONE MAY READ IT meanwhile: what is on the screen is not another program's on the phone to read.
const askElements = "umask 077; rm -f " + screenFile + "; uiautomator dump " + screenFile + " 2>&1; " + askClock + "; cat " + screenFile + " 2>/dev/null; echo; rm -f " + screenFile

var (
	didLine     = regexp.MustCompile(`(?m)^nth-did (\d+)\r?$`)
	clockLine   = regexp.MustCompile(`(?m)^nth-clock (\d+)[.,](\d+)\r?$`)
	pictureHead = regexp.MustCompile(`(?m)^\s*(\d+)\s+(\d+)\s+([12])\s+(\d+)\s*$`) // 1 and 2: four bytes a pixel
	pictureSum  = regexp.MustCompile(`(?m)^([0-9a-f]{32})\b`)
	statusLine  = regexp.MustCompile(statusBar)
	displayLine = regexp.MustCompile(`(?m)^Display \S+ \(`)
	focusWhole  = regexp.MustCompile(`(?m)^\s*mCurrentFocus=[^\r\n]*`)
)

// sumOfNothing is the md5 of no bytes at all: a phone whose picture did not come through, which would be the same every time.
const sumOfNothing = "d41d8cd98f00b204e9800998ecf8427e"

// clockIn is the phone's time an answer holds, in microseconds; 0 when it holds none.
func clockIn(out string) int64 {
	m := clockLine.FindStringSubmatch(out)
	if m == nil || len(m[2]) > 6 {
		return 0
	}
	at, _ := strconv.ParseInt(m[1]+m[2]+strings.Repeat("0", 6-len(m[2])), 10, 64)
	return at
}

// barBytes is the bytes of the picture the status bar takes: 0 when there is none, -1 for a bar larger than one can be.
func barBytes(windows string, s screen.Scale) (skip int) {
	if m := statusLine.FindStringSubmatch(windows); m != nil {
		w, _ := strconv.Atoi(m[2])
		h, _ := strconv.Atoi(m[3])
		skip = w * h * 4
	}
	if skip > s.Width*s.Height*4/8 {
		return -1
	}
	return skip
}

func skipOf(pic string) int {
	k, _, _ := strings.Cut(pic, " ")
	n, err := strconv.Atoi(k)
	if err != nil {
		return -1
	}
	return n
}

// flagSecure is Android's FLAG_SECURE: this window is in no picture.
const flagSecure = 0x2000

// keptOut says whether a window's flags, as dumpsys writes them, keep it out of pictures. Some phones write each flag by its name, and
// others the whole as one hexadecimal number, with or without a # before it. ok is false for anything else, which proves nothing.
func keptOut(flags string) (kept, ok bool) {
	words := strings.Fields(flags)
	if len(words) == 0 {
		return false, false
	}
	if n, err := strconv.ParseUint(strings.TrimPrefix(words[0], "#"), 16, 32); err == nil {
		return n&flagSecure != 0, true
	}
	for _, flag := range words {
		if !flagName.MatchString(flag) {
			return false, false
		}
		kept = kept || flag == "SECURE"
	}
	return kept, true
}

var flagName = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)

// photographable says whether a picture shows all that is on the screen: one display, every window's flags readable, and none that is
// seen asking to be kept out of pictures.
func photographable(f facts) bool {
	read, hidden, secure, seen := false, false, false, true
	end := func() { hidden = hidden || (secure && seen); secure, seen = false, true }
	for _, line := range strings.Split(f.windows, "\n") {
		line = strings.TrimSpace(line)
		switch flags, isFlags := strings.CutPrefix(line, "fl="); {
		case strings.HasPrefix(line, "Window #"):
			end()
		case isFlags:
			kept, ok := keptOut(strings.Trim(flags, "{}"))
			if !ok {
				return false
			}
			read, secure = true, secure || kept
		case strings.HasPrefix(line, "isVisible="):
			seen = line != "isVisible=false"
		}
	}
	end()
	return read && !hidden && len(displayLine.FindAllString(f.displays, -1)) == 1
}

// ── THE QUESTIONS ────────────────────────────────────────────────────────────────────────────────────────────────────

// eye asks a phone what it shows. It uses nothing of a droid that changes, so it can look while the AI tool thinks.
type eye struct {
	ask    android.Asker
	serial string
	now    func() time.Time
}

// beat is the time between the beginnings of two pictures in a row. It is long enough that two equal pictures in a row are a screen that holds still, and short enough that three fall in each half of a
// caret's blink. A picture begun every half second once fell on the other half each time, and a still screen was never seen to be one.
const beat = 200 * time.Millisecond

func (p *droid) eye() eye {
	return eye{ask: p.on.Ask, serial: p.serial, now: p.on.Now}
}

// says runs one line on the phone and gives what it printed. The line's last word is ours, since a shell's exit code is its last
// command's, and grep's says only that it found nothing.
func (e eye) says(ctx context.Context, what, line, input string) (string, error) {
	return e.saysWithin(ctx, AnswerWithin, what, line, input)
}

func (e eye) saysWithin(ctx context.Context, within time.Duration, what, line, input string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, within)
	defer stop()
	out, err := timed(ctx, what, func() (string, error) {
		raw, err := e.ask(ctx, android.Question{Args: []string{"-s", e.serial, "shell", line + "; echo nth-end"}, Input: input})
		return string(raw), err
	})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if said, whole := strings.CutSuffix(strings.TrimRight(out, "\r\n"), "nth-end"); whole {
		return said, nil
	}
	if err == nil {
		err = errors.New("its answer stopped before the end")
	}
	return "", err
}

// act does it. did is false when the phone did not.
func (e eye) act(ctx context.Context, o doing) (did bool, err error) {
	out, err := e.saysWithin(ctx, AnswerWithin+time.Duration(o.keys)*keyWithin, "act", "( "+o.line+` ) 2>&1; echo "nth-did $?"`, o.input)
	if err != nil {
		return false, err
	}
	m := didLine.FindStringSubmatchIndex(out)
	if m == nil {
		return false, errors.New("its answer stopped before the end")
	}
	if refusal := refusedIn(strings.TrimSpace(out[:m[0]]), out[m[2]:m[3]] != "0"); refusal != "" {
		return false, Refused{Said: refusal}
	}
	return true, nil
}

// refusedIn is what the phone said when it did not do it, "" when it did.
func refusedIn(said string, bad bool) string {
	if !bad && !strings.Contains(said, "Exception") && !strings.HasPrefix(said, "Error") {
		return ""
	}
	if said == "" {
		return "it gave no reason"
	}
	return said
}

// facts is what a look says besides the elements.
func (e eye) facts(ctx context.Context) (facts, error) {
	lines := []string{askWindows, askAwake, askLock}
	said, failed := make([]string, len(lines)), make([]error, len(lines))
	var all sync.WaitGroup
	for i, line := range lines {
		all.Add(1)
		go func() {
			defer all.Done()
			said[i], failed[i] = e.says(ctx, "facts", line, "")
		}()
	}
	all.Wait()
	if err := errors.Join(failed...); err != nil {
		return facts{}, firstNonNil(failed...)
	}
	f := facts{windows: said[0], awake: said[1]}
	f.displays, f.trust = lockApart(said[2])
	if len(f.turnedSizes()) != 1 { // a phone that does not say how large its screen is among its windows, or says it of several displays
		var err error
		if f.size, err = e.says(ctx, "facts", askSize, ""); err != nil {
			return facts{}, err
		}
	}
	return f, nil
}

// shot is one picture's sum.
type shot struct {
	sum  string // as pixels writes it; "" when no picture came
	late bool   // the elements had begun to be written
	at   int64  // when it was done, by the phone's clock; 0 when the phone did not say
}

func (e eye) shoot(ctx context.Context, skip int) shot {
	out, err := e.says(ctx, "picture", askPicture(skip), "")
	if err != nil {
		return shot{}
	}
	s := shot{late: strings.Contains(out, "nth-late"), at: clockIn(out)}
	head, sum := pictureHead.FindStringSubmatch(out), pictureSum.FindStringSubmatch(out)
	if head != nil && sum != nil && sum[1] != sumOfNothing {
		s.sum = strings.Join([]string{strconv.Itoa(skip), head[1], head[2], head[3], head[4], sum[1]}, " ")
	}
	return s
}

// atOnce is the most pictures under way together. The phone the beat was measured on never has more than three. A slower phone, or a busy
// computer, would be given more and more of them, and every other answer would wait behind them all.
const atOnce = 4

// film takes pictures, one begun every so often though the one before may still be under way, and gives them in the order they were
// begun. stop ends it.
func (e eye) film(ctx context.Context, skip int, every time.Duration, most int) (shots <-chan shot, stop func()) {
	ctx, stop = context.WithCancel(ctx)
	order, out, places := make(chan chan shot, most), make(chan shot), make(chan struct{}, atOnce)
	go func() {
		defer close(order)
		for i := range most {
			if i > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(every):
				}
			}
			select {
			case <-ctx.Done():
				return
			case places <- struct{}{}:
			}
			one := make(chan shot, 1)
			order <- one
			go func() {
				one <- e.shoot(ctx, skip)
				<-places
			}()
		}
	}()
	go func() {
		defer close(out)
		for one := range order {
			select {
			case out <- <-one:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, stop
}

// ofSize says whether a picture has the size of the screen, which its sum holds.
func ofSize(sum string, s screen.Scale) bool {
	f := strings.Fields(sum)
	return len(f) == 6 && f[1] == strconv.Itoa(s.Width) && f[2] == strconv.Itoa(s.Height)
}

// ── A READING ────────────────────────────────────────────────────────────────────────────────────────────────────────

// camera takes the picture itself, for an answer that sends it.
type camera func(ctx context.Context, skip int) (image.Image, string, error)

// read is the whole reading of a screen. THE PROOF that a picture and the elements are of one screen: the picture was the same before the
// elements began to be written, by the phone's own clock and file, and after. Pictures are taken all the while uiautomator waits for
// stillness, and only the last two before it wrote count, so a screen that was still sliding in as the reading began is proven too.
// tries is how many pictures more may be taken afterwards: a caret blinks, and shows in half of them.
func (e eye) read(ctx context.Context, tries int, take camera) (*look, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	type answer struct {
		out string
		err error
	}
	written := make(chan answer, 1)
	go func() {
		out, err := e.says(ctx, "read", askElements, "")
		written <- answer{out, err}
	}()

	var before []shot
	skip, focus := -1, ""
	if f, err := e.facts(ctx); err == nil {
		first := parseFacts(f, e.now())
		skip, focus = first.bar, first.focus
	}
	var dump answer
	if skip < 0 {
		dump = <-written
	} else {
		shots, cut := e.film(ctx, skip, 3*beat, int(AnswerWithin/(3*beat)))
		for waiting := true; waiting; {
			select {
			case s, more := <-shots:
				if !more {
					shots = nil
				} else {
					before = append(before, s)
				}
			case dump = <-written:
				waiting = false
			}
		}
		cut()
	}
	if dump.err != nil {
		return nil, dump.err
	}

	wrote := clockIn(dump.out)
	var early []string
	for _, s := range before {
		if s.sum != "" && !s.late && s.at > 0 && s.at <= wrote {
			early = append(early, s.sum)
		}
	}
	early = early[max(0, len(early)-2):]

	type fact struct {
		out facts
		err error
	}
	after := make(chan fact, 1)
	go func() {
		out, err := e.facts(ctx)
		after <- fact{out, err}
	}()
	all := before
	proven, last := false, ""
	same := func(sum string) bool {
		last = sum
		for _, was := range early {
			proven = proven || was == sum
		}
		return proven
	}
	var img image.Image
	photoSum := ""
	if take != nil {
		var sum string
		var err error
		if img, sum, err = take(ctx, max(skip, 0)); err != nil {
			return nil, err
		}
		photoSum = sum
		all = append(all, shot{sum: sum})
		same(sum)
	}
	if !proven && skip >= 0 {
		shots, cut := e.film(ctx, skip, beat, 1+tries)
		for s := range shots {
			all = append(all, s)
			if s.sum == "" || same(s.sum) || len(early) == 0 && tries == 0 {
				break
			}
		}
		cut()
	}
	said := <-after
	if said.err != nil {
		return nil, said.err
	}
	l := parseLook(dump.out, said.out, e.now())
	l.blinks = focusedField(l.tree) != nil
	l.came = focus != "" && focus != l.focus
	l.see(last, said.out)
	if l.photo, l.photoSum = img, photoSum; !proven {
		l.pic = ""
	}
	l.moving = l.shown != "" && !proven && !heldStill(all)
	return l, nil
}

// heldStill says whether two pictures in a row were the same.
func heldStill(shots []shot) bool {
	for i := 1; i < len(shots); i++ {
		if shots[i].sum != "" && shots[i].sum == shots[i-1].sum {
			return true
		}
	}
	return false
}

// blinkTries is how many pictures more show both halves of a caret's blink.
const blinkTries = 3

// look reads the screen, after doing something if there is something to do.
func (p *droid) look(ctx context.Context, o doing, take camera) (l *look, did bool, err error) {
	p.catchUp(ctx, true) // two readings at once would spoil each other
	e := p.eye()
	if o.line != "" {
		if did, err = e.act(ctx, o); err != nil {
			return nil, did, err
		}
	}
	tries := blinkTries
	if p.restless {
		tries = 0
	}
	if l, err = e.read(ctx, tries, take); err == nil && p.knows(l).apart() {
		// ANOTHER WINDOW CAME UP WHILE THE SCREEN WAS READ: it is read once more, and no more than that. What is still apart then is said and never
		// touched (Look.Over).
		under := l.app
		if l, err = e.read(ctx, tries, take); err == nil {
			p.knows(l).under = under
		}
	}
	if err != nil {
		return nil, did, err
	}
	p.remember(l)
	return l, did, nil
}

// ── A GLANCE ─────────────────────────────────────────────────────────────────────────────────────────────────────────

// glance asks the facts and the picture. The elements come with it when the picture is the one they were read under.
func (p *droid) glance(ctx context.Context, elements bool, take camera) (*look, error) {
	e, known, tries, blinks := p.eye(), "", 0, false
	if p.seen != nil {
		known, blinks = p.seen.pic, p.seen.blinks
		if elements && blinks {
			tries = blinkTries
		}
	}
	var said facts
	var err error
	skip := p.skip()
	asked := make(chan struct{})
	ask := func() { defer close(asked); said, err = e.facts(ctx) }
	if skip < 0 { // how high the status bar is, is asked first
		if ask(); err != nil {
			return nil, err
		}
		skip = parseFacts(said, p.on.Now()).bar
	} else {
		go ask()
	}
	var img image.Image
	last, photoSum := "", ""
	if take != nil {
		var failed error
		if img, last, failed = take(ctx, max(skip, 0)); failed != nil {
			<-asked
			return nil, firstNonNil(err, failed)
		}
		photoSum = last
	}
	if skip >= 0 && (last == "" || (last != known && tries > 0)) {
		last = e.await(ctx, skip, known, 1+tries)
	}
	if <-asked; err != nil {
		return nil, err
	}
	l := parseFacts(said, p.on.Now())
	if l.bar >= 0 && l.bar != skip { // the status bar came or went: the sum left out the wrong part
		last = e.await(ctx, l.bar, "", 1)
	}
	l.see(last, said)
	l.photo, l.photoSum = img, photoSum
	l.blinks = blinks && l.focus == p.seen.focus
	p.recognise(l)
	return l, nil
}

// await takes up to most pictures until one is want, and gives the last one's sum.
func (e eye) await(ctx context.Context, skip int, want string, most int) (last string) {
	shots, cut := e.film(ctx, skip, beat, most)
	defer cut()
	for s := range shots {
		if last = s.sum; last == "" || last == want {
			break
		}
	}
	return last
}

// see is the phone as it is now. With elements, they are read unless they are known; without, a glance does.
func (p *droid) see(ctx context.Context, need Need) (*look, error) {
	elements := need >= NeedsElements
	var take camera
	if need == NeedsPicture {
		take = p.camera()
	}
	if fresh := p.catchUp(ctx, elements && p.seen == nil); fresh != nil && !fresh.apart() && (take == nil || p.seen == nil) {
		return fresh, nil // read while this call waited for it
	}
	if !elements || p.seen != nil {
		l, err := p.glance(ctx, elements, take)
		if err != nil {
			return nil, err
		}
		if l.locked || l.off || l.tree != nil || (!elements && l.pic != "" && !p.restless) {
			return l, nil
		}
	}
	l, _, err := p.look(ctx, doing{}, take)
	return l, err
}

// ── AN ACTION ────────────────────────────────────────────────────────────────────────────────────────────────────────

// carry does it, and looks at what came of it: by the picture alone when the screen before had one and nobody asked for the elements.
func (p *droid) carry(ctx context.Context, before *look, o doing, elements bool) (l *look, did bool, err error) {
	if before.pic == "" || elements {
		return p.look(ctx, o, nil)
	}
	e := p.eye()
	if did, err = e.act(ctx, o); err != nil {
		return nil, did, err
	}
	shown, still := e.settle(ctx, before)
	said, err := e.facts(ctx)
	if err != nil {
		return nil, did, err
	}
	l = parseFacts(said, p.on.Now())
	l.see(shown, said)
	if l.locked || l.off {
		return l, did, nil
	}
	// A question of Android's, or a crash, is read so that it can be told; and a picture that never holds still tells nothing.
	if l.shown == "" || l.inTheWay() || !still {
		l, _, err = p.look(ctx, doing{}, nil)
		return l, did, err
	}
	p.bar = l.bar + 1
	if l.shown != before.pic {
		p.seen = nil
		p.readAhead()
	}
	return l, did, nil
}

// The pictures watched after an action: how many show that nothing changes, since an app may be slow to answer, and how many are taken
// before a screen is said never to hold still.
const (
	watchedLong = 8 // a second and a half
	watchedMost = 15
)

// settle watches the screen after an action until two pictures in a row are the same, and gives that one. The screen as it was before is
// believed only after watchedLong of them. Where a caret blinked before, its other half is no change: the picture of before must have been
// missing from as many pictures in a row as both halves take.
func (e eye) settle(ctx context.Context, before *look) (shown string, still bool) {
	shots, cut := e.film(ctx, skipOf(before.pic), beat, watchedMost)
	defer cut()
	seen, gone := 0, 0
	for s := range shots {
		if s.sum == "" {
			return "", false
		}
		twice := s.sum == shown
		shown = s.sum
		seen++
		if gone++; shown == before.pic {
			gone = 0
		}
		switch {
		case twice && gone > 0 && (!before.blinks || gone > blinkTries):
			return shown, true
		case seen >= watchedLong && (twice && gone == 0 || before.blinks && gone <= blinkTries):
			return before.pic, true
		}
	}
	return shown, false
}

// inTheWay says whether what has the focus may be something over the app, whose words are worth reading.
func (l *look) inTheWay() bool {
	return !focusLine.MatchString(l.focus) || teststeps.AsksPermission(l.app) || l.app == "android" || l.app == "com.android.systemui"
}

// ── WHAT IS KEPT OF A PHONE BETWEEN TWO CALLS ────────────────────────────────────────────────────────────────────────

// knows marks a look whose window and elements name the same two apps as the reading before it did.
func (p *droid) knows(l *look) *look {
	l.settled = l.twoApps() != "" && l.twoApps() == p.two
	return l
}

// remember keeps a reading its picture proves, and forgets the one before it.
func (p *droid) remember(l *look) {
	p.seen, p.restless, p.two = nil, l.moving, l.twoApps()
	if l.tree != nil && l.pic != "" {
		p.seen = l
	}
	p.bar = l.bar + 1
}

// see takes a picture for the screen's, and as proof of it when all that is on the screen is on the picture.
func (l *look) see(sum string, f facts) {
	if sum == "" || !ofSize(sum, l.scale) {
		return
	}
	if l.shown, l.provable = sum, photographable(f); l.provable && skipOf(sum) == l.bar {
		l.pic = sum
	}
}

// recognise gives l the elements of the last reading, when l is that same screen.
func (p *droid) recognise(l *look) {
	p.bar = l.bar + 1
	if s := p.seen; s != nil && l.pic != "" && l.pic == s.pic && l.focus == s.focus && l.scale == s.scale {
		l.tree, l.app, l.activity = s.tree, s.app, s.activity
		p.knows(l)
	}
}

// skip is the status bar's bytes as they were last, -1 when no look has said.
func (p *droid) skip() int { return p.bar - 1 }

// ahead is a reading made while the AI tool thinks.
type ahead struct {
	done chan struct{}
	stop context.CancelFunc
	look *look // nil when it failed; read after done, as took is
	took took
}

// readAhead begins a reading after an action that answered without one, since most AI tools ask for it next. It is used only
// while its picture is still the screen's, like any other. It begins once the screen holds still: begun at the first movement it took its
// time from the phone while the action was still being watched, and after a scroll it was over just as the scroll bar faded away.
func (p *droid) readAhead() {
	if !p.on.ReadAhead {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	before, next := p.ahead, &ahead{done: make(chan struct{}), stop: stop}
	p.ahead = next
	e, began := p.eye(), time.Now()
	go func() {
		defer close(next.done)
		defer stop()
		if before != nil {
			<-before.done
		}
		next.look, _ = e.read(ctx, blinkTries, nil)
		// What an action leaves fading, a scroll bar or a button that comes with it, goes away while the elements are read, and then no
		// picture proves them. The screen holds still now, and a second reading is proven.
		if l := next.look; l != nil && l.tree != nil && l.pic == "" && l.shown != "" && !l.moving && l.provable {
			if again, err := e.read(ctx, blinkTries, nil); err == nil {
				next.look = again
			}
		}
		next.took = took{what: "read ahead", began: began, ended: time.Now()}
	}()
}

// catchUp takes in the reading made ahead, waiting for it if asked to. One that was waited for is the screen as it is now, and is given.
func (p *droid) catchUp(ctx context.Context, wait bool) (fresh *look) {
	a, waited := p.ahead, false
	if a == nil {
		return nil
	}
	select {
	case <-a.done:
	default:
		if !wait {
			return nil
		}
		waited = true
		select {
		case <-a.done:
		case <-ctx.Done():
			return nil
		}
	}
	p.ahead = nil
	keep(ctx, a.took)
	if a.look != nil {
		p.remember(p.knows(a.look))
	}
	if waited {
		return a.look
	}
	return nil
}

// settle lets a reading under way end, so that its file does not stay on the phone; not for long.
func (p *droid) settle() {
	if p.ahead == nil {
		return
	}
	select {
	case <-p.ahead.done:
	case <-time.After(settleWithin):
	}
	p.ahead.stop()
}

const settleWithin = 4 * time.Second
