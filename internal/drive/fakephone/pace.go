package fakephone

import (
	"strings"
	"time"
)

// ── HOW LONG A REAL PHONE TAKES ──────────────────────────────────────────────────────────────────────────────────────
//
// Each time is the median of nine on a mid-range phone of 2022 (Android 16, 1080x2340, on a USB cable), from the beginning of adb on the
// computer to its end, while nothing else was asked. Two or three asked side by side take about as long as one. A change to how the agent
// looks at a phone is tried against these before it is tried on one: an answer that comes at once hides every mistake of timing.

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

// kind is which of them a command line is.
func kind(args []string) string {
	if len(args) == 2 {
		return "devices"
	}
	line := strings.Join(args[min(3, len(args)):], " ")
	for _, k := range []struct{ begins, kind string }{
		{"screencap -p", "png"}, {"screencap 2>/dev/null | gzip", "photo"}, {"screencap ", "picture"}, {"rm -f ", "read"}, {"dumpsys window ", "windows"},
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
func (p *Phone) due(args []string) due {
	k, d := kind(args), due{}
	if k == "read" {
		d.frame = p.Frame + p.Sliding + 2
	}
	if !p.Paced {
		return d
	}
	took := Pace[k]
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

// waitsMost is how long a reading waits for pictures nobody takes.
const waitsMost = 2 * time.Second

// Serve answers one command line in its time. turn runs a function while it has the phone to itself.
func Serve(turn func(func(*Phone)), args []string, input string) (out []byte, err error) {
	var d due
	turn(func(p *Phone) { d = p.due(args) })
	time.Sleep(d.before)
	for began, answered := time.Now(), false; !answered; {
		turn(func(p *Phone) {
			if answered = p.Frame >= d.frame || time.Since(began) > waitsMost; answered {
				out, err = p.do(args, input)
			}
		})
		if !answered {
			time.Sleep(time.Millisecond)
		}
	}
	time.Sleep(d.after)
	return out, err
}
