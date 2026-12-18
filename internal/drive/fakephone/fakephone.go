// Package fakephone is a stand-in for an Android phone behind adb, for the tests of `nth-agent mcp` and for a transcript of it. It
// answers the command lines the agent sends with what Android prints, and it changes as a phone would: a tap lands on what stands there,
// a key goes to the field that has the focus, an app opens, crashes, or asks for a permission. A command line it does not know is
// an error, so an agent that sends a new one is noticed.
//
// ONE SCREEN IS REAL: the shop's lobby (lobby.xml, lobby.png) was read and photographed on a Pixel 8 running Android 16, through
// Appium, and rewritten in the shape `uiautomator dump` gives; only the app's package name was changed. The others are written by hand.
package fakephone

import (
	"bytes"
	_ "embed"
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
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

//go:embed lobby.xml
var lobbyXML string

//go:embed lobby.png
var lobbyPNG []byte

// Serial, Shop and the rest are what this phone calls itself and its app.
const (
	Serial = "R5CT10ABCDE"
	Shop   = "com.example.shop"
	Width  = 1080
	Height = 2400
)

// Phone is one phone. Its fields are its whole state, so it can be kept in a file between two runs of the stand-in adb.
type Phone struct {
	Screen     string            // home, signin, lobby, permission, crashed, twins, moving
	Focus      string            // the field that has the focus
	Fields     map[string]string // what is in each field
	Choice     string            // the lobby's radio button
	Off        bool
	Locked     bool // behind a code
	Gone       bool // not attached
	Second     bool // a second phone, R5CT20FGHIJ, is attached
	OverWiFi   bool // a phone reached over the network is attached
	Keyboard   bool
	Installed  []string // third-party apps
	Crashed    int64    // when the shop crashed, in the phone's seconds
	ShowsField bool     // the password is shown in letters, as a person may ask it to be
	Ran        []string // every command line it was given
	Typed      []string // every text typed, as it arrived
}

// New is a phone with the shop installed, on its sign-in screen.
func New() *Phone {
	return &Phone{Screen: "signin", Fields: map[string]string{}, Choice: "20 s", Installed: []string{Shop, "com.example.notes"}}
}

// Answer is adb with these arguments and this standard input.
func (p *Phone) Answer(args []string, input string) ([]byte, error) {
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
	typeLine   = regexp.MustCompile(`^i=0; while \[ \$i -lt (\d+) \] && IFS= read -r t; do input text "\$t" </dev/null; i=\$\(\(i\+1\)\); done$`)
	startLine  = regexp.MustCompile(`^am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n '([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)'$`)
	stopLine   = regexp.MustCompile(`^am force-stop ([a-z.]+)$`)
	changeLine = regexp.MustCompile(`^pm (uninstall|clear) ([a-z.]+)$`)
	logLine    = regexp.MustCompile(`^p=\$\(pidof ([a-z.]+)\); if `)
)

func (p *Phone) shell(line, input string) (string, error) {
	switch {
	case strings.HasPrefix(line, "getprop "):
		return map[string]string{"ro.product.model": "Pixel 8", "ro.product.manufacturer": "Google", "ro.build.version.release": "16",
			"ro.build.characteristics": "nosdcard"}[line[len("getprop "):]] + "\n", nil
	case line == "dumpsys lock_settings":
		return "    CredentialType: PIN\n", nil
	case line == "dumpsys trust":
		return p.trust(), nil
	case strings.HasPrefix(line, "settings get"):
		return "null\n", nil
	case strings.HasPrefix(line, "wm size; dumpsys power"):
		return p.look(strings.Contains(line, "uiautomator dump")), nil
	case strings.HasPrefix(line, "dumpsys input_method"):
		return fmt.Sprintf("  mInputShown=%v\n", p.Keyboard), nil
	case line == "input keyevent 224; wm dismiss-keyguard":
		p.Off = false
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
		if p.Screen == "lobby" {
			p.Fields["scrolled"] = "yes"
		}
		return "", nil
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
	if m := keyLine.FindStringSubmatch(line); m != nil {
		for _, key := range strings.Fields(m[1]) {
			p.key(key)
		}
		return "", nil
	}
	if m := startLine.FindStringSubmatch(line); m != nil {
		p.Screen, p.Focus = "signin", ""
		if m[1] == "com.example.notes" {
			p.Screen, p.Crashed = "home", time.Now().Unix()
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
	return Shop, ".MainActivity"
}

func (p *Phone) look(whole bool) string {
	awake := "Awake"
	if p.Off {
		awake = "Asleep"
	}
	app, activity := p.app()
	out := fmt.Sprintf("Physical size: %dx%d\n  mWakefulness=%s\n", Width, Height, awake)
	if whole {
		out += fmt.Sprintf("    init=%dx%d 420dpi cur=%dx%d app=%dx%d rng=1080x1008-2400x2328\n", Width, Height, Width, Height, Width, Height-72)
		if p.Screen == "crashed" {
			out += "  mCurrentFocus=Window{5f1 u0 Application Error: " + Shop + "}\n"
		} else {
			out += fmt.Sprintf("  mCurrentFocus=Window{a1b2c3 u0 %s/%s}\n", app, activity)
		}
		out += fmt.Sprintf("  mFocusedApp=ActivityRecord{d4e5 u0 %s/%s t12}\n", app, activity)
	}
	out += "nth-trust\n" + p.trust() + "nth-screen\n"
	if !whole {
		return out
	}
	if p.Screen == "moving" {
		return out + "ERROR: could not get idle state.\n"
	}
	return out + "UI hierchary dumped to: /data/local/tmp/nth-agent-screen.xml\n" + p.XML()
}

// XML is the phone's screen as uiautomator writes it.
func (p *Phone) XML() string {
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
	case "crashed":
		add("android", "android.widget.TextView", "android:id/alertTitle", "Shop keeps stopping", "", 90, 1100, 990, 1200, plain)
		add("android", "android.widget.Button", "android:id/aerr_app_info", "App info", "", 90, 1220, 990, 1360, press)
		add("android", "android.widget.Button", "android:id/aerr_close", "Close app", "", 90, 1380, 990, 1520, press)
	}
	return `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="0">` + b.String() + `</hierarchy>`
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
			delete(p.Fields, "error")
		}
	case "lobby":
		switch name {
		case "Live":
			p.Screen = "permission"
		case "Offers":
			p.Screen, p.Crashed = "crashed", time.Now().Unix()
		default:
			p.Fields["touched"] = name
		}
	case "twins":
		p.Fields["bought"] = strconv.Itoa(y)
	case "permission":
		p.Screen = "lobby"
	case "crashed":
		p.Screen = "home"
	case "home":
		p.Screen = "signin"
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
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	if p.Screen == "signin" {
		draw.Draw(img, image.Rect(64, 680, 1016, 820), image.NewUniform(Secret), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(64, 900, 1016, 1040), image.NewUniform(color.RGBA{0x20, 0x50, 0xd0, 0xff}), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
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

// Save keeps p in a file.
func (p *Phone) Save(path string) error {
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
