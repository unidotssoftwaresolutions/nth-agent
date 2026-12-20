package drive

import (
	"context"
	"fmt"
	"strings"
)

// ── THE COMMAND LINES THAT TOUCH AN ANDROID PHONE ────────────────────────────────────────────────────────────────────

// doing is what an action does on the phone: one command line, and what that reads on its standard input.
type doing struct {
	line, input string
	keys        int // how many keys it presses, beyond the few any action may
}

// keys is each key a person would press on the phone itself, by Android's number for it.
var keys = map[string]int{"back": 4, "home": 3, "recents": 187, "enter": 66}

// doingOf is act as a command line.
func (p *droid) doingOf(act Act) (doing, error) {
	switch act.Deed {
	case DeedTap:
		return tapAt(act.X, act.Y), nil
	case DeedLongPress:
		return longPressAt(act.X, act.Y), nil
	case DeedSwipe:
		return swipeTo(act.X, act.Y, act.ToX, act.ToY), nil
	case DeedType:
		o := typing(act.Text)
		if empty := clearing(act.Erase); empty != "" {
			o.line, o.keys = empty+" && "+o.line, o.keys+act.Erase
		}
		if act.Enter {
			o.line += " && input keyevent 66"
		}
		return o, nil
	case DeedKey:
		if code, ok := keys[act.Button]; ok {
			return doing{line: fmt.Sprintf("input keyevent %d", code)}, nil
		}
	case DeedWake:
		return doing{line: "input keyevent 224; wm dismiss-keyguard"}, nil
	case DeedOpenApp:
		// ONLY WHAT THE APP'S OWN ICON DOES: its launcher screen, found on the phone, and no link, no other screen and no extra, which is
		// what internal/allowed refuses a lease.
		if icon := p.opens[act.App]; icon != "" {
			return doing{line: "am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n '" + icon + "'"}, nil
		}
	case DeedStopApp:
		if appShape.MatchString(act.App) {
			return doing{line: "am force-stop " + act.App}, nil
		}
	}
	return doing{}, fmt.Errorf("the agent has no command for this (%+v)", act.Deed)
}

// ClearData stands here and not beside Install, so that all that stops or clears an app is in this one file (held by a test in internal/capture).
func (p *droid) ClearData(ctx context.Context, app string) error {
	return came(p.shell(ctx, "", "pm clear "+app))
}

func tapAt(x, y int) doing { return doing{line: fmt.Sprintf("input tap %d %d", x, y)} }

// longPressMs is how long a long press is held: Android's own is 500 ms, or up to 1,500 when a person asked for a longer one.
const longPressMs = 1600

func longPressAt(x, y int) doing {
	return doing{line: fmt.Sprintf("input swipe %d %d %d %d %d", x, y, x, y, longPressMs)}
}

// swipeMs is how long a scroll's finger takes. A list glides on after a quick finger: on a real phone one of 400 ms moved it by more than it
// shows, so that some of it was never seen, and it took longer to stand still than the slower finger takes altogether.
const swipeMs = 700

func swipeTo(x1, y1, x2, y2 int) doing {
	return doing{line: fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, swipeMs)}
}

// ── TYPING ───────────────────────────────────────────────────────────────────────────────────────────────────────────

// unTypable is the first character of text that Android's own keyboard command has no key for, 0 when there is none. `input text`
// presses the keys of a plain US keyboard, so a letter outside ASCII cannot be typed with adb alone; it would be dropped, or would end the
// command half way. It is refused before the first key.
func unTypable(text string) rune {
	for _, r := range text {
		if r < ' ' || r > '~' {
			return r
		}
	}
	return 0
}

// typing types text into the field that has the focus. The text goes to the phone on standard input, a line for each piece, so it is in
// no argument on this computer, and no shell reads it as anything but text. `input` writes a space for "%s", so a text that holds
// those two characters is typed in two pieces.
func typing(text string) doing {
	pieces := strings.Split(text, "%s")
	for i := range pieces {
		if i < len(pieces)-1 {
			pieces[i] += "%"
		}
		if i > 0 {
			pieces[i] = "s" + pieces[i]
		}
		pieces[i] = strings.ReplaceAll(pieces[i], " ", "%s")
	}
	return doing{keys: len(text), line: fmt.Sprintf(`i=0; while [ $i -lt %d ] && IFS= read -r t; do input text "$t" </dev/null || exit 1; i=$((i+1)); done`, len(pieces)),
		input: strings.Join(pieces, "\n") + "\n"}
}

// clearing deletes long characters of the field: to its end, then a delete for each. "" when there is nothing.
func clearing(long int) string {
	if long == 0 {
		return ""
	}
	return "input keyevent 123" + strings.Repeat(" 67", min(long, typeMost))
}
