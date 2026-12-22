package simulator

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// ── A MAC THAT LIVES IN MEMORY ───────────────────────────────────────────────────────────────────────────────────────

const (
	udid  = "11111111-2222-3333-4444-555555555555"
	other = "11111111-2222-3333-4444-666666666666"
	shop  = "com.example.shop-demo" // with a hyphen, which no Android app has
	notes = "com.example.notes"
)

var iPhone17 = simhelper.Simulator{UDID: udid, Name: "iPhone 17", IOS: "26.2"}

// aMac is a stand-in for simhelper.Helper, and for the helper app it starts.
type aMac struct {
	t *testing.T

	mu         sync.Mutex
	open       []simhelper.Simulator
	closed     error // why none is open
	built      bool
	buildTakes time.Duration
	buildFails error
	startTakes time.Duration
	startFails error
	leftover   bool // a killed agent's helper is on it
	running    []string
	log        string
	page       string // the helper's answer about the screen
	typing     string // what a picture shows besides the screen: it changes with every one when set
	did        []string
	helper     *anApp
	locked     bool   // the simulator's screen is locked
	next       string // the page an act leads to, if it changes the screen
	opens      string // the page an app shows when it is opened
	typed      string // what the helper typed, as a field would hold it
	slow       bool   // a finger never comes back
	cut        bool   // nothing reaches the helper, as with a cable that is out
	letGo      string // what ending the helper is called, where it is not taken off
}

// turn is an act's: the screen turns to the page set for it.
func (m *aMac) turn() {
	if m.next != "" {
		m.page, m.next = m.next, ""
	}
}

func (m *aMac) done(what string) { m.did = append(m.did, what) }

func (m *aMac) told() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.did, ", ")
}

func (m *aMac) Open(context.Context) ([]simhelper.Simulator, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.open), m.closed
}

func (m *aMac) Built(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.built, nil
}

func (m *aMac) Build(ctx context.Context) error {
	m.mu.Lock()
	m.done("build")
	takes, fails := m.buildTakes, m.buildFails
	m.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.built = fails == nil
	return fails
}

func (m *aMac) Start(ctx context.Context, sim simhelper.Simulator) (Helper, error) {
	m.mu.Lock()
	m.done("start on " + sim.Name)
	takes, fails := m.startTakes, m.startFails
	m.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if fails != nil {
		return nil, fails
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.helper = &anApp{on: m, died: make(chan struct{})}
	return m.helper, nil
}

func (m *aMac) Sweep(context.Context, simhelper.Simulator) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.leftover {
		m.done("take off a leftover helper")
	}
	was := m.leftover
	m.leftover = false
	return was, nil
}

// listed is simctl's list of apps, in the old form it writes: one app of the person's, and another, the helper and two of Apple's.
const listed = `{
    "com.example.shop-demo" =     { ApplicationType = User; CFBundleDisplayName = "Shop Demo"; CFBundleExecutable = ShopDemo; };
    "com.example.notes" =     { ApplicationType = User; CFBundleName = Notes; };
    "com.nthcase.agent.helper.xctrunner" =     { ApplicationType = User; CFBundleDisplayName = "A helper"; };
    "com.apple.Preferences" =     { ApplicationType = System; CFBundleDisplayName = Settings; SBAppTags =         ( ); };
    "com.apple.springboard" =     { ApplicationType = System; CFBundleDisplayName = SpringBoard; };
}`

func (m *aMac) Simctl(_ context.Context, args ...string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case args[0] == "getenv":
		return []byte(map[string]string{"WIDTH": "1206\n", "HEIGHT": "2622\n", "SCALE": "3.000000\n"}[args[2][strings.LastIndex(args[2], "_")+1:]]), nil
	case args[0] == "listapps":
		return []byte(listed), nil
	case args[0] == "spawn" && args[2] == "launchctl":
		said := "PID\tStatus\tLabel\n-\t0\tUIKitApplication:com.apple.Preferences[1a2b][rb-legacy]\n88\t0\tcom.apple.SpringBoard\n"
		for i, app := range append(m.running, simhelper.BundleID) {
			said += fmt.Sprintf("%d\t0\tUIKitApplication:%s[1a2b][rb-legacy]\n", 4242+i, app)
		}
		return []byte(said), nil
	case args[0] == "spawn" && args[2] == "log":
		m.done(args[len(args)-1])
		return []byte(m.log), nil
	case args[0] == "launch":
		m.done("launch " + args[2])
		if !slices.Contains(m.running, args[2]) {
			m.running = append(m.running, args[2])
		}
		if m.opens != "" {
			m.page = m.opens
		}
		return []byte(args[2] + ": 4300\n"), nil
	case args[0] == "terminate":
		m.done("terminate " + args[2])
		m.running = slices.DeleteFunc(m.running, func(app string) bool { return app == args[2] })
		return nil, nil
	case args[0] == "install":
		m.done("install " + filepath.Base(args[2]))
		return nil, nil
	case args[0] == "uninstall":
		m.done("uninstall " + args[2])
		return nil, nil
	}
	m.t.Errorf("simctl was told %v", args)
	return nil, errors.New("no such thing")
}

// anApp is the helper, started.
type anApp struct {
	on   *aMac
	once sync.Once
	died chan struct{}
}

func (a *anApp) die() { a.once.Do(func() { close(a.died) }) }

func (a *anApp) Died() <-chan struct{} { return a.died }

func (a *anApp) LetGo(context.Context) error {
	a.on.mu.Lock()
	defer a.on.mu.Unlock()
	a.on.done(cmp.Or(a.on.letGo, "take off the helper"))
	a.die()
	return nil
}

func (a *anApp) Ask(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	select {
	case <-a.died:
		return nil, errors.New("connection refused")
	default:
	}
	var asked struct {
		Value   []string `json:"value"`
		Actions []struct {
			Actions []struct {
				Type     string
				Duration int
				X, Y     float64
			}
		}
	}
	if body != nil {
		if err := json.NewDecoder(body).Decode(&asked); err != nil {
			a.on.t.Errorf("the helper was sent %v", err)
		}
	}
	a.on.mu.Lock()
	slow, cut := a.on.slow, a.on.cut
	a.on.mu.Unlock()
	if cut {
		return nil, errors.New(`Get "http://127.0.0.1:50123": connection reset`)
	}
	if slow && path == "/session/S/actions" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a.on.mu.Lock()
	defer a.on.mu.Unlock()
	says := func(code int, v any) (*http.Response, error) {
		b, err := json.Marshal(v)
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(b))}, err
	}
	switch {
	case path == "/wda/screen":
		return says(200, map[string]any{"value": map[string]any{"screenSize": map[string]any{"width": 402, "height": 874}, "scale": 3}})
	case path == lockedPath:
		return says(200, map[string]any{"value": a.on.locked})
	case method == http.MethodPost && path == "/session/S/actions":
		a.on.done(finger(asked.Actions[0].Actions))
		a.on.turn()
		return says(200, map[string]any{"value": nil})
	case method == http.MethodPost && path == "/session/S/wda/keys":
		for _, r := range strings.Join(asked.Value, "") {
			switch r {
			case '\b', '\x7f':
				if typed := []rune(a.on.typed); len(typed) > 0 && r == '\b' {
					a.on.typed = string(typed[:len(typed)-1])
				}
			case '\n':
				a.on.done("enter")
			default:
				a.on.typed += string(r)
			}
		}
		a.on.done("keys")
		a.on.turn()
		return says(200, map[string]any{"value": nil})
	case method == http.MethodPost && path == "/wda/homescreen":
		a.on.done("home")
		a.on.page = homeScreen
		return says(200, map[string]any{"value": nil})
	case method == http.MethodPost && (path == "/session" || path == "/session/S/appium/settings"):
		return says(200, map[string]any{"value": nil, "sessionId": "S"})
	case path == picture:
		if a.on.typing == "" {
			return says(200, map[string]any{"value": blank()})
		}
		a.on.typing += "."
		return says(200, map[string]any{"value": pictureOf(len(a.on.typing))})
	case path == source && a.on.page == "":
		return says(500, map[string]any{"value": map[string]any{"message": "it could not be read"}})
	case path == source:
		return says(200, map[string]any{"value": a.on.page})
	}
	a.on.t.Errorf("the helper was asked %s %s", method, path)
	return nil, errors.New("no such thing")
}

// blank is the picture of a screen that holds still, made once: making it is most of what a test of this package takes.
var blank = sync.OnceValue(func() string { return pictureOf(0) })

// pictureOf is a picture with one pixel of its own, for each n above 0.
func pictureOf(n int) string {
	img := image.NewRGBA(image.Rect(0, 0, 1206, 2622))
	if n > 0 {
		img.Set(n, 0, color.White)
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// finger is a touch as a person would say it, in points.
func finger(path []struct {
	Type     string
	Duration int
	X, Y     float64
}) string {
	var at []string
	held := 0
	for _, step := range path {
		switch step.Type {
		case "pointerMove":
			at = append(at, fmt.Sprintf("%g,%g", step.X, step.Y))
		case "pause":
			held = step.Duration
		}
	}
	switch {
	case len(at) == 2:
		return "swipe " + at[0] + " to " + at[1]
	case held >= 1000:
		return "long press " + at[0]
	}
	return "tap " + at[0]
}

// page is a screen of app's as the helper tells it.
func page(app, inside string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="An app" label="An app" enabled="true" x="0" y="0" width="402" height="874" bundleId="` + app + `">` + inside + `</XCUIElementTypeApplication>`
}

func one(kind, more string) string {
	return `<XCUIElementType` + kind + ` type="XCUIElementType` + kind + `" enabled="true" ` + more + `/>`
}

var (
	homeScreen = page(springboard, one("Icon", `label="Shop Demo" name="Shop Demo" x="204" y="188" width="87" height="92"`))
	signIn     = page(shop, one("TextField", `label="" name="email" value="Email" placeholderValue="Email" x="32" y="183" width="338" height="22"`)+
		one("SecureTextField", `label="" name="password" value="•••••" placeholderValue="Password" x="32" y="236" width="338" height="21"`)+
		one("Button", `label="Sign in" name="Sign in" traits="Button" x="16" y="324" width="370" height="52"`))
)

// newMac is one with a simulator open, a built helper that starts at once, and one app of the person's running.
func newMac(t *testing.T) *aMac {
	return &aMac{t: t, open: []simhelper.Simulator{iPhone17}, built: true, startTakes: 3 * time.Second, running: []string{shop}, page: homeScreen}
}

// ── AN AI TOOL AT IT ─────────────────────────────────────────────────────────────────────────────────────────────────

type talk struct {
	*testing.T
	desk   *drive.Desk
	driver *Driver
	log    entries
	took   time.Duration // the last call
	images [][]byte
	heard  []string // what the AI tool was answered, where a test keeps it
}

type entries []sessionlog.Entry

func (e *entries) Add(one sessionlog.Entry) error { *e = append(*e, one); return nil }

// at is an AI tool on a computer whose Android side says nothing to be relied on: the tests of package drive hold that one.
func at(t *testing.T, mac *aMac, attached ...*somebodysPhones) *talk {
	ai := &talk{T: t, driver: &Driver{Mac: mac, Crashes: t.TempDir(), SetUp: "nth-agent setup-ios"}}
	for _, one := range attached {
		ai.driver.IPhones = one
	}
	ai.desk = &drive.Desk{Driver: ai.driver, Also: []drive.Driver{ai.driver}, Hold: func(string) (func(), error) { return func() {}, nil }, Log: &ai.log, Now: time.Now}
	t.Cleanup(func() { ai.desk.LetGo(); ai.driver.Close() })
	return ai
}

func (t *talk) call(name string, args map[string]any) (said string, failed bool) {
	t.Helper()
	for _, tool := range t.desk.Tools() {
		if tool.Name == name {
			began := time.Now()
			var a mcp.Answer = tool.Call(t.Context(), args)
			t.took = time.Since(began)
			t.images = nil
			for _, c := range a.Content {
				said += c.Text
				if c.Type == "image" {
					t.images = append(t.images, c.Data)
				}
			}
			return said, a.Failed
		}
	}
	t.Fatalf("there is no tool %s", name)
	return "", false
}

// is calls a tool and holds all it says.
func (t *talk) is(name string, args map[string]any, want string) {
	t.Helper()
	if said, _ := t.call(name, args); said != want {
		t.Errorf("%s says\n%s\nwant\n%s", name, said, want)
	}
}
