// Package fakephone is a stand-in for an Android phone behind adb, for the tests of `nth-agent mcp` and for a transcript of it. It
// answers the command lines the agent sends with what Android prints, and it changes as a phone would: a tap lands on what stands there,
// a key goes to the field that has the focus, an app opens, crashes, or asks for a permission. A command line it does not know is
// an error, so an agent that sends a new one is noticed.
//
// FOUR SCREENS ARE REAL. The shop's lobby (lobby.xml, lobby.png) was read and photographed on a Pixel 8 running Android 16, through
// Appium, and rewritten in the shape `uiautomator dump` gives; only the app's package name was changed. Three of a phone's own settings
// (settings.xml, connections.xml, settings-search.xml) are what `uiautomator dump` wrote on a mid-range phone with Android 16; the names, the
// network and the searches on them are made up. The others are written by hand. What it answers is in the words of that second phone, and pace.go
// holds how long it took.
package fakephone

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

//go:embed lobby.xml
var lobbyXML string

//go:embed lobby.png
var lobbyPNG []byte

//go:embed settings.xml
var settingsXML string

//go:embed connections.xml
var connectionsXML string

//go:embed settings-search.xml
var settingsSearchXML string

// Serial, Shop and the rest are what this phone calls itself and its app.
const (
	Serial = "R5CT10ABCDE"
	Shop   = "com.example.shop"
	// Settings is the phone's own settings, whose screens are real.
	Settings = "com.android.settings"
	Width    = 1080
	Height   = 2400
)

// Phone is one phone. Its fields are its whole state, so it can be kept in a file between two runs of the stand-in adb.
type Phone struct {
	Screen     string            // home, signin, keep, lobby, permission, crashed, twins, search, moving, settings, connections, settings-search, feed, web
	Focus      string            // the field that has the focus
	Fields     map[string]string // what is in each field
	Choice     string            // the lobby's radio button
	Off        bool
	Locked     bool   // behind a code
	Gone       bool   // not attached
	State      string // what adb says of it when it is not "device": unauthorized, offline, …
	Second     bool   // a second phone, R5CT20FGHIJ, is attached
	OverWiFi   bool   // a phone reached over the network is attached
	Keyboard   bool
	Installed  []string          // third-party apps
	Crashed    int64             // when the shop crashed, in the phone's seconds
	ShowsField bool              // the password is shown in letters, as a person may ask it to be
	Secret     bool              // the app keeps its window out of pictures, as a bank's does
	Playing    bool              // a video plays: its elements are still, its picture never is
	Settles    bool              // a screen an action opened slides in for two pictures, and holds still after
	Sliding    int               // how many of them are left
	Fades      bool              // a scroll leaves a button on the screen that fades away while the elements are read
	Fading     bool              // it is there
	Caret      bool              // the caret blinks: it shows in three pictures, and not in the next three
	Names      bool              // it writes the flags of a window by their names, and not as one number
	Paced      bool              // it takes as long as a real phone (pace.go)
	Slow       int               // …and this many times as long, when it is more than one
	Silent     bool              // it is attached, and answers nothing
	NoPicture  bool              // screencap gives nothing
	Keeps      bool              // after a sign-in Android's autofill framework offers to keep the login
	Refuses    bool              // it lets no computer touch it, as some makers' phones do until a second switch is on
	Asks       bool              // an install waits until a person taps to allow it, which a test does by taking this away
	Asked      int               // how many times it asked
	Displays   int               // beside the first
	Shown      string            // a screen of a test's own, in place of what Screen names: what the hierarchy holds
	Next       string            // the one a tap on Shown then opens
	Frame      int               // pictures taken
	Ran        []string          // every command line it was given
	Typed      []string          // every text typed, as it arrived
	Sums       map[string]string // the sum of each picture taken so far: making one takes time

	mu sync.Mutex // an agent asks several things at once
}

// New is a phone with the shop installed, on its sign-in screen.
func New() *Phone {
	return &Phone{Screen: "signin", Fields: map[string]string{}, Choice: "20 s", Installed: []string{Shop, "com.example.notes"}}
}

// Be changes the phone, or looks at it, while nothing is being asked of it.
func (p *Phone) Be(what func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	what()
}

// Answer is adb with these arguments and this standard input. It is stopped when ctx ends.
func (p *Phone) Answer(ctx context.Context, args []string, input string) ([]byte, error) {
	return Serve(ctx, func(what func(*Phone)) { p.Be(func() { what(p) }) }, args, input)
}

func (p *Phone) do(args []string, input string) ([]byte, error) {
	p.Ran = append(p.Ran, strings.Join(args, " "))
	if len(args) == 2 && args[0] == "devices" {
		return []byte(p.devices()), nil
	}
	if len(args) < 3 || args[0] != "-s" {
		return nil, fmt.Errorf("fakephone: adb %q is not known", args)
	}
	if p.Gone {
		return nil, fmt.Errorf("adb: device '%s' not found", args[1])
	}
	switch args[2] {
	case "exec-out":
		if len(args) == 4 && args[3] == "screencap 2>/dev/null | gzip -1 2>/dev/null" {
			return squeezed(p.raw()), nil
		}
		return p.picture()
	case "install":
		app := "com.example.new"
		p.Installed = append(p.Installed, app)
		return []byte("Performing Streamed Install\nSuccess\n"), nil
	case "shell":
		out, err := p.shell(strings.Join(args[3:], " "), input)
		return []byte(out), err
	}
	return nil, fmt.Errorf("fakephone: adb %q is not known", args)
}

func (p *Phone) devices() string {
	out := "List of devices attached\n"
	if p.State != "" {
		return out + Serial + " " + p.State + " usb:2-1 transport_id:1\n"
	}
	if !p.Gone {
		out += Serial + " device usb:2-1 product:shiba model:Pixel_8 device:shiba transport_id:1\n"
	}
	if p.Second {
		out += "R5CT20FGHIJ device usb:2-2 product:m34x model:SM_M346B device:m34x transport_id:2\n"
	}
	if p.OverWiFi {
		out += "192.168.1.20:5555 device product:akita model:Pixel_8a device:akita transport_id:3\n"
	}
	return out
}

var (
	tapLine    = regexp.MustCompile(`^input tap (\d+) (\d+)$`)
	swipeLine  = regexp.MustCompile(`^input swipe (\d+) (\d+) (\d+) (\d+) (\d+)$`)
	keyLine    = regexp.MustCompile(`^input keyevent ([\d ]+)$`)
	typeLine   = regexp.MustCompile(`^i=0; while \[ \$i -lt (\d+) \] && IFS= read -r t; do input text "\$t" </dev/null \|\| exit 1; i=\$\(\(i\+1\)\); done$`)
	typePart   = regexp.MustCompile(`i=0; while \[.*?; done`)
	actLine    = regexp.MustCompile(`^\( (.*) \) 2>&1; echo "nth-did \$\?"`)
	skipLine   = regexp.MustCompile(`^screencap 2>/dev/null \| \{ dd bs=4 count=4 2>/dev/null \| od -An -tu4; tail -c \+(\d+) \| md5sum; \}; `)
	startLine  = regexp.MustCompile(`^am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n '([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)'$`)
	stopLine   = regexp.MustCompile(`^am force-stop ([a-z.]+)$`)
	changeLine = regexp.MustCompile(`^pm (uninstall|clear) ([a-z.]+)$`)
	logLine    = regexp.MustCompile(`^p=\$\(pidof ([a-z.]+)\); if `)
)

func (p *Phone) shell(line, input string) (string, error) {
	// The agent ends each question with a word of its own, so that it knows an answer that was cut short.
	if asked, ours := strings.CutSuffix(line, "; echo nth-end"); ours {
		out, err := p.looked(asked, input)
		return out + "nth-end\n", err
	}
	if m := typeLine.FindStringSubmatch(line); m != nil {
		pieces, _ := strconv.Atoi(m[1])
		lines := strings.Split(input, "\n")
		for i := range pieces {
			p.Typed = append(p.Typed, lines[i])
			if p.Focus != "" {
				p.Fields[p.Focus] += strings.ReplaceAll(lines[i], "%s", " ")
			}
		}
		return "", nil
	}
	switch {
	case strings.HasPrefix(line, "getprop "):
		return map[string]string{"ro.product.model": "Pixel 8", "ro.product.manufacturer": "Google", "ro.build.version.release": "16",
			"ro.build.characteristics": "nosdcard"}[line[len("getprop "):]] + "\n", nil
	case line == "dumpsys lock_settings":
		return "    CredentialType: PIN\n", nil
	case line == "dumpsys trust":
		return p.trust(), nil
	case strings.HasPrefix(line, "wm size; dumpsys power"): // asked of a phone that is only listed
		var out string
		for _, one := range []string{"wm size", "dumpsys power ", "dumpsys SurfaceFlinger "} {
			said, _ := p.looked(one, "")
			out += said
		}
		return out, nil
	case strings.HasPrefix(line, "settings get"):
		return "null\n", nil
	case strings.HasPrefix(line, "dumpsys input_method"):
		return fmt.Sprintf("  mInputShown=%v\n", p.Keyboard), nil
	case line == "input keyevent 224; wm dismiss-keyguard":
		p.Off = false
		return "", nil
	case strings.Contains(line, " && "):
		for _, part := range strings.Split(line, " && ") {
			if strings.HasPrefix(part, "IFS= read") { // the middle of the line that types
				continue
			}
			if strings.HasPrefix(part, "i=0; while ") {
				part = typePart.FindString(line)
			}
			if out, err := p.shell(part, input); err != nil {
				return out, err
			}
		}
		return "", nil
	case strings.HasPrefix(line, "cmd package query-activities"):
		out := "3 activities found:\n  priority=0\n  com.android.settings/.Settings\n"
		for _, app := range p.Installed {
			out += "  " + app + "/.MainActivity\n"
		}
		out += "nth-installed\n"
		for _, app := range p.Installed {
			out += "package:" + app + "\n"
		}
		return out, nil
	case strings.HasPrefix(line, "date +%s; logcat -b crash"):
		return strconv.FormatInt(time.Now().Unix(), 10) + "\n" + p.crash(false), nil
	}
	if m := tapLine.FindStringSubmatch(line); m != nil {
		x, _ := strconv.Atoi(m[1])
		y, _ := strconv.Atoi(m[2])
		p.tap(x, y)
		return "", nil
	}
	if swipeLine.MatchString(line) {
		if p.Screen == "feed" { // a long list: each finger that goes up brings in two more items
			var from, to int
			_, _ = fmt.Sscanf(line, "input swipe %d %d %d %d", new(int), &from, new(int), &to)
			at, _ := strconv.Atoi(p.Fields["feed"])
			if at += 2; to > from {
				at -= 4
			}
			p.Fields["feed"] = strconv.Itoa(min(max(at, 0), 8))
		}
		if p.Screen == "lobby" || p.Screen == "settings" {
			p.Fields["scrolled"], p.Fading = "yes", p.Fades
		}
		return "", nil
	}
	if m := keyLine.FindStringSubmatch(line); m != nil {
		for _, key := range strings.Fields(m[1]) {
			p.key(key)
		}
		return "", nil
	}
	if m := startLine.FindStringSubmatch(line); m != nil {
		p.Screen, p.Focus = "signin", ""
		switch m[1] {
		case "com.example.notes":
			p.Screen, p.Crashed = "home", time.Now().Unix()
		case Settings:
			p.Screen = "settings"
		}
		return "Starting: Intent { act=android.intent.action.MAIN cmp=" + m[1] + "/" + m[2] + " }\nStatus: ok\nComplete\n", nil
	}
	if stopLine.MatchString(line) {
		p.Screen, p.Focus, p.Keyboard = "home", "", false
		return "", nil
	}
	if m := changeLine.FindStringSubmatch(line); m != nil {
		return "Success\n", nil
	}
	if m := logLine.FindStringSubmatch(line); m != nil {
		if p.Screen == "home" || p.Screen == "crashed" {
			return "nth-gone\n" + p.crash(true), nil
		}
		return "nth-running\n--------- beginning of main\n12-18 10:00:01.120 I/Shop    ( 4321): opened the sign-in screen\n" +
			"12-18 10:00:02.480 W/Shop    ( 4321): signed in with " + p.Fields["password"] + "\n", nil
	}
	return "", fmt.Errorf("fakephone: the phone does not know %q", line)
}

func (p *Phone) trust() string {
	locked := "0"
	if p.Locked {
		locked = "1"
	}
	return " User \"Owner\" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=" + locked + ", isActiveUnlockRunning=0\n"
}

func (p *Phone) crash(short bool) string {
	if p.Crashed == 0 {
		return ""
	}
	app := Shop
	if p.Screen == "home" {
		app = "com.example.notes"
	}
	begin := fmt.Sprintf("%d.120  4321  4321 E AndroidRuntime: ", p.Crashed)
	if short {
		begin = "12-18 10:00:05.120 E/AndroidRuntime( 4321): "
	}
	return begin + "FATAL EXCEPTION: main\n" + begin + "Process: " + app + ", PID: 4321\n" +
		begin + "java.lang.IllegalStateException: the offers list is empty\n" + begin + "\tat " + app + ".Offers.show(Offers.kt:42)\n"
}

func (p *Phone) app() (app, activity string) {
	switch p.Screen {
	case "home":
		return "com.google.android.apps.nexuslauncher", ".NexusLauncherActivity"
	case "permission":
		return "com.google.android.permissioncontroller", "com.android.permissioncontroller.permission.ui.GrantPermissionsActivity"
	}
	switch p.Screen {
	case "settings":
		return Settings, ".homepage.SettingsHomepageActivity"
	case "connections":
		return Settings, ".SubSettings"
	case "settings-search":
		return Settings + ".intelligence", ".search.SearchActivity"
	}
	return Shop, ".MainActivity"
}

// bar is the height of the status bar.
const bar = 100

// looked answers the short questions a look is made of.
func (p *Phone) looked(line, input string) (string, error) {
	if m := actLine.FindStringSubmatch(line); m != nil {
		if p.Refuses {
			return "Exception occurred while executing 'tap':\njava.lang.SecurityException: Injecting input events requires INJECT_EVENTS permission\nnth-did 255\n", nil
		}
		was := p.XML()
		said, err := p.shell(m[1], input)
		if p.Settles && was != p.XML() {
			p.Sliding = 2
		}
		return said + "nth-did 0\n", err
	}
	if m := skipLine.FindStringSubmatch(line); m != nil {
		from, _ := strconv.Atoi(m[1])
		return p.sum(from-1) + clock(), nil
	}
	switch kind([]string{"", "", "", line}) {
	case "read":
		said := clock() + p.XML() + "\n"
		p.Fading = false
		if p.Screen == "moving" {
			return "ERROR: could not get idle state.\n" + clock() + "\n", nil
		}
		return "UI hierchary dumped to: /data/local/tmp/nth-agent-screen.xml\n" + said, nil
	case "windows":
		return p.windows(), nil
	case "awake":
		awake := "Awake"
		if p.Off {
			awake = "Asleep"
		}
		return "  mWakefulness=" + awake + "\n", nil
	case "lock":
		out := ""
		for i := range p.Displays + 1 {
			out += fmt.Sprintf("Display 461982725983564467%d (HWC display %d): port=0\n", i, i)
		}
		return out + "nth-trust\n" + p.trust(), nil
	case "size":
		return fmt.Sprintf("Physical size: %dx%d\n", Width, Height), nil
	}
	return p.shell(line, input)
}

func clock() string {
	now := time.Now().UnixMicro()
	return fmt.Sprintf("nth-clock %d.%06d\n", now/1e6, now%1e6)
}

// windows is what dumpsys says of them, of which the agent asks these lines. MOST PHONES WRITE A WINDOW'S FLAGS AS ONE NUMBER.
func (p *Phone) windows() string {
	shade, flags := "81840048", "81810100"
	if p.Secret {
		flags = "81812100"
	}
	if p.Names {
		shade, flags = "NOT_FOCUSABLE SECURE", "SPLIT_TOUCH HARDWARE_ACCELERATED"
		if p.Secret {
			flags += " SECURE"
		}
	}
	app, activity := p.app()
	out := fmt.Sprintf("    init=%dx%d 420dpi cur=%dx%d app=%dx%d rng=1080x1008-2400x2328\n", Width, Height, Width, Height, Width, Height-72)
	out += fmt.Sprintf("      InsetsSource id=7 type=statusBars frame=[0,0][%d,%d] visible=true flags=\n", Width, bar)
	out += "  Window #0 Window{9c8 u0 NotificationShade}:\n      fl=" + shade + "\n    isVisible=false\n" +
		"  Window #1 Window{a1b2c3 u0 " + app + "/" + activity + "}:\n      fl=" + flags + "\n    isVisible=true\n"
	if p.Screen == "crashed" {
		out += "  mCurrentFocus=Window{5f1 u0 Application Error: " + Shop + "}\n"
	} else if p.Screen == "keep" {
		out += "  mCurrentFocus=Window{5f2 u0 Autofill}\n"
	} else {
		out += fmt.Sprintf("  mCurrentFocus=Window{a1b2c3 u0 %s/%s}\n", app, activity)
	}
	return out + fmt.Sprintf("  mFocusedApp=ActivityRecord{d4e5 u0 %s/%s t12}\n", app, activity)
}

// moving is what is another thing in this picture than in one of the same elements: 0 when nothing is. It counts the picture.
func (p *Phone) moving() byte {
	p.Frame++
	if p.Sliding > 0 {
		p.Sliding--
		return byte(250 + p.Sliding)
	}
	switch {
	case p.Playing || p.Screen == "moving":
		return byte(1 + p.Frame%200)
	case p.Fading:
		return 240
	case p.Caret && p.Focus != "" && p.Frame/3%2 == 1:
		return 241
	}
	return 0
}

// summed is Sums for every phone of this process. The key says all that is on a picture, so two phones that show the same have one sum, and
// the tests do not draw and add up the same ten megabytes for each phone.
var summed sync.Map

// sum is what the phone's own shell prints of its picture: its size, its form, and the sum of all but the first skip bytes.
func (p *Phone) sum(skip int) string {
	if p.NoPicture {
		p.Frame++
		return "d41d8cd98f00b204e9800998ecf8427e  -\n"
	}
	moves := p.moving()
	key := fmt.Sprintf("%x %d %v %d", md5.Sum([]byte(p.XML())), moves, p.Secret, skip)
	if skip < Width*bar*4 {
		key += " " + strconv.Itoa(p.Frame) // the clock is in it
	}
	if p.Sums[key] == "" {
		if p.Sums == nil || len(p.Sums) > 200 {
			p.Sums = map[string]string{}
		}
		made, known := summed.Load(key)
		if !known {
			made = fmt.Sprintf("%x", md5.Sum(p.pixels(moves)[16+skip:]))
			summed.Store(key, made)
		}
		p.Sums[key] = made.(string)
	}
	return fmt.Sprintf("       %d       %d          1          1\n%s  -\n", Width, Height, p.Sums[key])
}

// raw is the picture as screencap writes it when it is asked for no format.
func (p *Phone) raw() []byte {
	if p.NoPicture {
		return nil
	}
	return p.pixels(p.moving())
}

func squeezed(raw []byte) []byte {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	_, _ = z.Write(raw)
	_ = z.Close()
	return b.Bytes()
}

// pixels is the picture. The clock in the status bar is another one each time.
func (p *Phone) pixels(moves byte) []byte {
	raw := make([]byte, 16+Width*Height*4)
	img := &image.RGBA{Pix: raw[16:], Stride: Width * 4, Rect: image.Rect(0, 0, Width, Height)}
	if p.Secret {
		draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
	} else {
		draw.Draw(img, img.Bounds(), p.drawn(), image.Point{}, draw.Src)
		seen := md5.Sum([]byte(p.XML())) // what its elements say shows in its picture, as it does on a phone
		copy(img.Pix[Width*(Height-1)*4:], seen[:])
		if moves != 0 {
			img.Pix[Width*1500*4] = moves
		}
	}
	for x := range Width * bar {
		img.Pix[x*4] = byte(p.Frame)
	}
	for i, v := range []uint32{Width, Height, 1, 1} {
		binary.LittleEndian.PutUint32(raw[i*4:], v)
	}
	return raw
}

// XML is the phone's screen as uiautomator writes it.
func (p *Phone) XML() string {
	if p.Shown != "" {
		return fmt.Sprintf(hierarchy, p.Shown)
	}
	if p.Screen == "lobby" {
		s := lobbyXML
		if p.Fields["touched"] != "" {
			s = strings.Replace(s, `text="Nothing touched"`, `text="Touched: `+p.Fields["touched"]+`"`, 1)
			s = strings.Replace(s, `content-desc="Nothing touched"`, `content-desc="Touched: `+p.Fields["touched"]+`"`, 1)
		}
		if p.Fields["scrolled"] != "" {
			s = strings.ReplaceAll(s, "Stoneware Mug", "Oak Tray")
		}
		return s
	}
	switch p.Screen {
	case "settings":
		if p.Fields["scrolled"] != "" {
			return strings.NewReplacer(`"Connections"`, `"Accessibility"`, `"Display"`, `"Language"`, `"Battery"`, `"Help"`).Replace(settingsXML)
		}
		return settingsXML
	case "connections":
		return connectionsXML
	case "settings-search":
		if typed := p.Fields["settings-search"]; typed != "" {
			return strings.Replace(settingsSearchXML, `text="Search"`, `text="`+escape(typed)+`"`, 1)
		}
		return settingsSearchXML
	case "feed":
		return p.feed()
	case "web":
		return p.web()
	}
	var b strings.Builder
	n := 0
	add := func(pkg, class, id, text, desc string, x1, y1, x2, y2 int, more string) {
		fmt.Fprintf(&b, `<node index="%d" text="%s" resource-id="%s" class="%s" package="%s" content-desc="%s" checkable="false" checked="false" `+
			`enabled="true" focusable="true" scrollable="false" long-clickable="false" selected="false" %s bounds="[%d,%d][%d,%d]" />`,
			n, escape(text), id, class, pkg, escape(desc), more, x1, y1, x2, y2)
		n++
	}
	const plain, press = `clickable="false" focused="false" password="false"`, `clickable="true" focused="false" password="false"`
	field := func(name string, secret bool) string {
		return fmt.Sprintf(`clickable="true" focused="%v" password="%v"`, p.Focus == name, secret)
	}
	shown := strings.Repeat("•", len(p.Fields["password"]))
	if p.ShowsField {
		shown = p.Fields["password"]
	}
	app, _ := p.app()
	switch p.Screen {
	case "signin":
		add(app, "android.widget.TextView", "", "Welcome back", "", 64, 300, 700, 380, plain)
		add(app, "android.widget.EditText", app+":id/email", p.Fields["email"], "Email", 64, 480, 1016, 620, field("email", false))
		add(app, "android.widget.EditText", app+":id/password", shown, "Password", 64, 680, 1016, 820, field("password", true))
		add(app, "android.widget.Button", app+":id/sign_in", "Sign in", "", 64, 900, 1016, 1040, press)
		if p.Fields["error"] != "" {
			add(app, "android.widget.TextView", "", p.Fields["error"], "", 64, 1080, 1016, 1140, plain)
		}
	case "search":
		// BY HAND, after a phone's own search: the box is an AutoCompleteTextView that shows its hint as its text while it is empty, and a
		// suggestion stands over its middle.
		text := p.Fields["search"]
		if text == "" {
			text = "Search settings"
		}
		add(app, "android.widget.AutoCompleteTextView", app+":id/search_text", text, "", 100, 1170, 760, 1290, `hint="Search settings" `+field("search", false))
		add(app, "android.widget.TextView", "", "lamp", "", 301, 1160, 516, 1250, press)
		add(app, "android.widget.ImageButton", "", "", "Search", 900, 1170, 1016, 1290, press)
	case "twins":
		add(app, "android.widget.Button", "", "Buy", "", 64, 480, 400, 620, press)
		add(app, "android.widget.Button", "", "Buy", "", 64, 680, 400, 820, press)
		if p.Fields["banner"] != "" {
			add(app, "android.widget.TextView", "", p.Fields["banner"], "", 64, 80, 1016, 140, plain)
		}
	case "home":
		add(app, "android.widget.TextView", "", "Shop", "Shop", 64, 1800, 264, 2060, press)
		add(app, "android.widget.TextView", "", "Notes", "Notes", 300, 1800, 500, 2060, press)
	case "permission":
		add(app, "android.widget.TextView", app+":id/permission_message", "Allow Shop to take pictures and record video?", "", 90, 1300, 990, 1440, plain)
		add(app, "android.widget.Button", app+":id/permission_allow_foreground_only_button", "While using the app", "", 90, 1500, 990, 1640, press)
		add(app, "android.widget.Button", app+":id/permission_deny_button", "Don’t allow", "", 90, 1660, 990, 1800, press)
	case "keep": // BY HAND, with the ids the framework gives its own panel
		add("android", "android.widget.LinearLayout", "android:id/autofill_save", "", "", 28, 1400, 1052, 2180, plain)
		add("android", "android.widget.TextView", "android:id/autofill_save_title", "Merken für Shop?", "", 96, 1470, 984, 1570, plain)
		add("android", "android.widget.Button", "android:id/autofill_save_no", "Später", "", 96, 1740, 480, 1840, press)
		add("android", "android.widget.Button", "android:id/autofill_save_yes", "Merken", "", 600, 1740, 984, 1840, press)
	case "crashed":
		add("android", "android.widget.TextView", "android:id/alertTitle", "Shop keeps stopping", "", 90, 1100, 990, 1200, plain)
		add("android", "android.widget.Button", "android:id/aerr_app_info", "App info", "", 90, 1220, 990, 1360, press)
		add("android", "android.widget.Button", "android:id/aerr_close", "Close app", "", 90, 1380, 990, 1520, press)
	}
	return `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">` + b.String() + `</hierarchy>`
}

// Node is one element of a test's own screen (Shown); inner is what it holds.
func Node(class, id, text, desc, more, bounds, inner string) string {
	return plainNode(class, id, text, desc, more, bounds, inner)
}

// plainNode is one element of the two screens below, which hold others inside them; inner is what it holds.
func plainNode(class, id, text, desc, more, bounds, inner string) string {
	return fmt.Sprintf(`<node text="%s" resource-id="%s" class="%s" package="%s" content-desc="%s" enabled="true" %s bounds="%s">%s</node>`,
		escape(text), id, class, Shop, escape(desc), more, bounds, inner)
}

const hierarchy = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">%s</hierarchy>`

// feed is a list of fourteen items that shows six, BY HAND.
func (p *Phone) feed() string {
	at, _ := strconv.Atoi(p.Fields["feed"])
	rows := ""
	for i := range 6 {
		rows += plainNode("android.widget.Button", "", fmt.Sprintf("Item %d", at+i+1), "", `clickable="true"`, fmt.Sprintf("[0,%d][1080,%d]", 400+i*300, 690+i*300), "")
	}
	return fmt.Sprintf(hierarchy, plainNode("android.widget.FrameLayout", "", "", "", "", "[0,0][1080,2400]",
		plainNode("android.widget.TextView", "", "Chosen: "+p.Fields["touched"], "", "", "[0,120][1080,300]", "")+
			plainNode("android.widget.ScrollView", Shop+":id/feed", "", "", `scrollable="true"`, "[0,400][1080,2200]", rows)))
}

// web is an app's screen with a web page in it, BY HAND, in the classes Android gives a page's elements.
func (p *Phone) web() string {
	page := plainNode("android.widget.EditText", "card-name", p.Fields["web"], "", fmt.Sprintf(`hint="Name on card" clickable="true" focused="%v"`, p.Focus == "web"), "[60,500][1020,640]", "") +
		plainNode("android.widget.Button", "", "Pay", "", `clickable="true"`, "[60,700][1020,840]", "") +
		plainNode("android.widget.TextView", "", "Pressed: "+p.Fields["touched"], "", "", "[60,900][1020,1000]", "")
	return fmt.Sprintf(hierarchy, plainNode("android.widget.FrameLayout", Shop+":id/checkout", "", "", "", "[0,0][1080,2400]",
		plainNode("android.widget.ImageButton", "", "", "Close", `clickable="true"`, "[0,120][140,260]", "")+
			plainNode("android.webkit.WebView", "", "Checkout", "", `scrollable="true"`, "[0,300][1080,2300]", page)))
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func (p *Phone) tap(x, y int) {
	if p.Off || p.Locked {
		return
	}
	t, err := screen.Parse(p.XML())
	if err != nil {
		return
	}
	var hit *screen.Node
	for _, n := range t.Nodes {
		if (n.Clickable || n.Checkable) && n.Box.Holds(x, y) && (hit == nil || n.Box.Area() <= hit.Box.Area()) {
			hit = n
		}
	}
	if hit == nil {
		return
	}
	if p.Shown != "" {
		if p.Next != "" {
			p.Shown, p.Next = p.Next, ""
		}
		return
	}
	name := hit.OwnName()
	switch p.Screen {
	case "signin":
		switch {
		case strings.HasSuffix(hit.ResourceID, "/email"):
			p.Focus, p.Keyboard = "email", true
		case strings.HasSuffix(hit.ResourceID, "/password"):
			p.Focus, p.Keyboard = "password", true
		case p.Fields["password"] == "":
			p.Fields["error"] = "Enter your password"
		default:
			p.Screen, p.Focus, p.Keyboard = "lobby", "", false
			if p.Keeps {
				p.Screen = "keep"
			}
			delete(p.Fields, "error")
		}
	case "keep":
		p.Screen = "lobby"
	case "lobby":
		switch name {
		case "Live":
			p.Screen = "permission"
		case "Offers":
			p.Screen, p.Crashed = "crashed", time.Now().Unix()
		default:
			p.Fields["touched"] = name
		}
	case "feed":
		p.Fields["touched"] = name
	case "web":
		if hit.Editable() {
			p.Focus, p.Keyboard = "web", true
			return
		}
		p.Fields["touched"] = name
	case "search":
		if strings.HasSuffix(hit.Class, "AutoCompleteTextView") {
			p.Focus, p.Keyboard = "search", true
		}
	case "twins":
		p.Fields["bought"] = strconv.Itoa(y)
	case "permission":
		p.Screen = "lobby"
	case "crashed":
		p.Screen = "home"
	case "home":
		p.Screen = "signin"
	case "settings":
		switch {
		case strings.HasSuffix(hit.ResourceID, "/search_plate"):
			p.Screen, p.Focus, p.Keyboard = "settings-search", "settings-search", true
		case hit.Box.Holds(300, 650): // the first row, whatever it is called
			p.Screen = "connections"
		}
	}
}

func (p *Phone) key(code string) {
	switch code {
	case "3", "4":
		p.Screen, p.Focus, p.Keyboard = "home", "", false
	case "66":
		if p.Screen == "signin" && p.Fields["password"] != "" {
			p.Screen, p.Focus, p.Keyboard = "lobby", "", false
		}
	case "67":
		if v := p.Fields[p.Focus]; v != "" {
			p.Fields[p.Focus] = v[:len(v)-1]
		}
	}
}

// Secret is the colour the stand-in's photograph draws a password field in, so a test can look for it.
var Secret = color.RGBA{0xe0, 0x10, 0x10, 0xff}

func (p *Phone) picture() ([]byte, error) {
	if p.Screen == "lobby" {
		return lobbyPNG, nil
	}
	var b bytes.Buffer
	err := png.Encode(&b, p.drawn())
	return b.Bytes(), err
}

// lobby is the real picture, read once.
var lobby = sync.OnceValue(func() image.Image {
	img, err := png.Decode(bytes.NewReader(lobbyPNG))
	if err != nil {
		panic(err)
	}
	return img
})

func (p *Phone) drawn() image.Image {
	switch p.Screen {
	case "lobby":
		return lobby()
	case "signin":
		return signin()
	}
	return blank()
}

// signin and blank are drawn once too.
var (
	signin = sync.OnceValue(func() image.Image {
		img := white()
		draw.Draw(img, image.Rect(64, 680, 1016, 820), image.NewUniform(Secret), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(64, 900, 1016, 1040), image.NewUniform(color.RGBA{0x20, 0x50, 0xd0, 0xff}), image.Point{}, draw.Src)
		return img
	})
	blank = sync.OnceValue(func() image.Image { return white() })
)

func white() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	return img
}

// ── BETWEEN TWO RUNS OF THE STAND-IN adb ─────────────────────────────────────────────────────────────────────────────

// Load reads a phone from the file Save wrote.
func Load(path string) (*Phone, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return New(), nil
	}
	if err != nil {
		return nil, err
	}
	p := New()
	return p, json.Unmarshal(b, p)
}

// Save keeps p in a file, whole or not at all: the stand-in adb may be stopped at any moment.
func (p *Phone) Save(path string) error {
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
