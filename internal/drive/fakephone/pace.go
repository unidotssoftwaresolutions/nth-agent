package fakephone

import (
	"context"
	"strings"
	"time"
)

// ── HOW LONG A REAL PHONE TAKES ──────────────────────────────────────────────────────────────────────────────────────
//
// Each time is the median of nine on a mid-range phone of 2022 (Android 16, 1080x2340, on a USB cable), from the beginning of adb on the
// computer to its end, while nothing else was asked. Two or three asked side by side take about as long as one. A change to how the agent
// looks at a phone is tried against these before it is tried on one: an answer that comes at once hides every mistake of timing.
//
// THE TIME IS THE TEST'S. Inside testing/synctest a wait here costs the computer nothing, and the computer's own work costs no time, so a slow
// computer and a quick one see the same phone. Only the stand-in adb, a program of its own, waits in real time.

// Pace is what each kind of question takes.
var Pace = map[string]time.Duration{
	"devices":  11 * time.Millisecond,
	"windows":  159 * time.Millisecond,
	"awake":    188 * time.Millisecond,
	"lock":     133 * time.Millisecond,
	"size":     100 * time.Millisecond,
	"picture":  423 * time.Millisecond,
	"read":     2438 * time.Millisecond,
	"photo":    669 * time.Millisecond,
	"png":      1036 * time.Millisecond,
	"keyboard": 144 * time.Millisecond,
	"apps":     157 * time.Millisecond,
	"tap":      125 * time.Millisecond,
	"key":      134 * time.Millisecond,
	"type":     235 * time.Millisecond,
	"open":     217 * time.Millisecond,
	"other":    64 * time.Millisecond,
}

// aKey is what each key of a text takes beyond the short word "type" was measured with. An estimate, from a word and a single key.
const aKey = 20 * time.Millisecond

const shortWord = 6

// uiautomator waits for a second of stillness, and gives up after ten without it. No phone is quicker or slower at that.
const (
	stillness = time.Second
	givesUp   = 10 * time.Second
)

// takes is how long this phone takes for that kind of question.
func (p *Phone) takes(kind string) time.Duration {
	times := time.Duration(max(p.Slow, 1))
	if kind != "read" {
		return Pace[kind] * times
	}
	waits := stillness
	if p.Screen == "moving" {
		waits = givesUp
	}
	return (Pace[kind]-stillness)*times + waits
}

// kind is which of them a command line is.
func kind(args []string) string {
	if len(args) == 2 {
		return "devices"
	}
	line := strings.Join(args[min(3, len(args)):], " ")
	for _, k := range []struct{ begins, kind string }{
		{"screencap -p", "png"}, {"screencap 2>/dev/null | gzip", "photo"}, {"screencap ", "picture"}, {"umask 077; rm -f ", "read"}, {"dumpsys window ", "windows"},
		{"dumpsys power ", "awake"}, {"dumpsys SurfaceFlinger ", "lock"}, {"dumpsys input_method", "keyboard"}, {"wm size", "size"},
		{"cmd package ", "apps"}, {"( input tap ", "tap"}, {"( input swipe ", "tap"}, {"( input keyevent ", "key"}, {"( i=0; ", "type"}, {"( am start ", "open"},
	} {
		if strings.HasPrefix(line, k.begins) {
			return k.kind
		}
	}
	return "other"
}

// due is when a question is answered: some of its time passes before the phone looks at itself, the rest after.
type due struct {
	before, after time.Duration
	frame         int // a reading is written once this many pictures were taken
}

// due is when this question is answered. A READING waits for two pictures of a screen that stands still, paced or not: uiautomator waits for a
// second of stillness, and the agent takes pictures all the while.
func (p *Phone) due(args []string, input string) due {
	k, d := kind(args), due{}
	if k == "read" {
		d.frame = p.Frame + p.Sliding + 2
	}
	if !p.Paced {
		return d
	}
	took := p.takes(k)
	if k == "type" {
		took += time.Duration(max(len(input)-shortWord, 0)*max(p.Slow, 1)) * aKey
	}
	switch k {
	case "picture", "photo", "png": // the picture is taken first, and the rest is adding it up, squeezing it or sending it
		d.before = took / 4
	case "read":
		d.before = took * 9 / 10
	default:
		d.before = took / 2
	}
	if m := swipeLine.FindStringSubmatch(between(args)); m != nil {
		ms, _ := time.ParseDuration(m[5] + "ms")
		took += ms
		d.before += ms
	}
	d.after = took - d.before
	return d
}

// between is what stands between the brackets of a line that does something.
func between(args []string) string {
	if m := actLine.FindStringSubmatch(strings.Join(args[min(3, len(args)):], " ")); m != nil {
		return m[1]
	}
	return ""
}

// waitsMost is how long a reading waits for pictures nobody takes. Where the time is real, a slow computer may be long in taking them.
const waitsMost = 30 * time.Second

// pause waits, unless ctx ends first, as adb does when it is stopped.
func pause(ctx context.Context, long time.Duration) error {
	if long <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}

// Serve answers one command line in its time. turn runs a function while it has the phone to itself.
func Serve(ctx context.Context, turn func(func(*Phone)), args []string, input string) (out []byte, err error) {
	var d due
	silent := false
	turn(func(p *Phone) { d, silent = p.due(args, input), p.Silent && kind(args) != "devices" })
	if silent {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err := pause(ctx, d.before); err != nil {
		return nil, err
	}
	if len(args) > 2 && args[2] == "install" {
		asks := false
		turn(func(p *Phone) {
			if asks = p.Asks; asks {
				p.Asked++
			}
		})
		for asks {
			if err := pause(ctx, 100*time.Millisecond); err != nil {
				return nil, err
			}
			turn(func(p *Phone) { asks = p.Asks })
		}
	}
	for began, answered := time.Now(), false; !answered; {
		turn(func(p *Phone) {
			if answered = p.Frame >= d.frame || time.Since(began) > waitsMost; answered {
				out, err = p.do(args, input)
			}
		})
		if !answered {
			if err := pause(ctx, 10*time.Millisecond); err != nil {
				return nil, err
			}
		}
	}
	if err := pause(ctx, d.after); err != nil {
		return nil, err
	}
	return out, err
}
