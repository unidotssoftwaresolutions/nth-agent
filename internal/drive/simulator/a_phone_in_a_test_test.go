package simulator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── IPHONES THAT LIVE IN MEMORY ──────────────────────────────────────────────────────────────────────────────────────

const (
	adasUDID   = "00008110-0000C0FFEE0000B2"
	officeUDID = "00008130-0000C0FFEE0000C3"
	itsOwn     = "com.nthcase.agent.helper.0123456789.xctrunner"
	settings   = "com.apple.Preferences"
)

// somebodysPhones is a stand-in for the iPhones on a cable, for Apple's devicectl, and for the helper on each.
type somebodysPhones struct {
	t      *testing.T
	phones []*aPhone
	fails  error // the iPhones cannot be read
}

// aPhone is one of them. Its embedded Mac is only the screen, and the helper app that tells it.
type aPhone struct {
	*aMac
	about    simhelper.Phone
	notReady error
	out      bool // its cable
	behind   bool // it is locked behind its code
	apps     []map[string]any
	pids     map[string]int
	next     int
	lines    map[int]chan ios.Line
	reports  map[string]string // by name
	refuses  string            // the devicectl command iOS refuses
	code     int               // with this number
	profile  ios.Profile
	asked    []string
}

func phoneOf(t *testing.T, name, udid string) *aPhone {
	mac := newMac(t)
	mac.letGo = "stop the helper"
	app := func(id, name string, more map[string]any) map[string]any {
		all := map[string]any{"bundleIdentifier": id, "name": name, "url": "file:///private/var/containers/Bundle/Application/" + id + "/App.app/", "hidden": false, "appClip": false, "defaultApp": false}
		for k, v := range more {
			all[k] = v
		}
		return all
	}
	return &aPhone{aMac: mac, about: simhelper.Phone{UDID: udid, Name: name, IOS: "27.2", Trusts: true, DeveloperMode: true}, next: 700,
		pids: map[string]int{}, lines: map[int]chan ios.Line{}, reports: map[string]string{},
		apps: []map[string]any{app(shop, "Shop Demo", nil), app(notes, "Notes", nil), app(itsOwn, "WebDriverAgentRunner-Runner", nil),
			app(settings, "Settings", map[string]any{"defaultApp": true}), app(springboard, "SpringBoard", map[string]any{"defaultApp": true, "hidden": true})},
		profile: ios.Profile{Expires: "2199-01-02T03:04:05Z", ProvisionedDevices: []string{adasUDID}}}
}

func adas(t *testing.T) *aPhone { return phoneOf(t, "Ada's iPhone", adasUDID) }

func (p *aPhone) change(do func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	do()
}

// cable takes it out or puts it back.
func (p *aPhone) cable(out bool) {
	p.change(func() {
		p.out, p.cut = out, out
		if out {
			for pid, c := range p.lines {
				close(c)
				delete(p.lines, pid)
			}
		}
	})
}

// says is a line an app writes to its log now, and whether anybody heard it.
func (p *aPhone) says(app string, l ios.Line) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.lines[p.pids[app]]
	if ok {
		c <- l
	}
	return ok
}

// asks is what devicectl was told that changes something, and how often each question was put.
func (p *aPhone) count(what string) (n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, one := range p.asked {
		if strings.HasPrefix(one, what) {
			n++
		}
	}
	return n
}

func (s *somebodysPhones) of(udid string) *aPhone {
	for _, p := range s.phones {
		if p.about.UDID == udid {
			return p
		}
	}
	s.t.Errorf("no such iPhone")
	return phoneOf(s.t, "", udid)
}

func (s *somebodysPhones) Phones(context.Context) (all []simhelper.Phone, err error) {
	if s.fails != nil {
		return nil, s.fails
	}
	for _, p := range s.phones {
		if there, _ := s.OnTheCable(p.about.UDID); there {
			all = append(all, p.about)
		}
	}
	if len(all) == 0 {
		return nil, simhelper.ErrNoPhone
	}
	return all, nil
}

func (s *somebodysPhones) PhoneReady(_ context.Context, p simhelper.Phone) error {
	return s.of(p.UDID).notReady
}

func (s *somebodysPhones) StartOnPhone(ctx context.Context, about simhelper.Phone) (Helper, error) {
	p := s.of(about.UDID)
	p.mu.Lock()
	locked, out := p.behind, p.out
	p.mu.Unlock()
	switch {
	case out:
		return nil, ios.ErrNoCable
	case locked:
		return nil, simhelper.ErrLocked
	}
	run, err := p.Start(ctx, simhelper.Simulator{Name: about.Name})
	if err == nil {
		p.change(func() { p.page = homeScreen })
	}
	return run, err
}

func (s *somebodysPhones) OnTheCable(udid string) (bool, error) {
	p := s.of(udid)
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.out, nil
}

func (s *somebodysPhones) Profile(_ context.Context, file string) (ios.Profile, error) {
	said, err := os.ReadFile(file)
	if err != nil || string(said) != "a profile" {
		return ios.Profile{}, errors.New("not a profile")
	}
	return s.phones[0].profile, nil
}

func (s *somebodysPhones) ListenTo(ctx context.Context, udid string, pid int, each func(ios.Line)) error {
	p := s.of(udid)
	p.mu.Lock()
	if p.out {
		p.mu.Unlock()
		return ios.ErrNoCable
	}
	c := make(chan ios.Line, 5000)
	p.lines[pid] = c
	p.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case l, ok := <-c:
			if !ok {
				return io.EOF
			}
			each(l)
		}
	}
}

func (s *somebodysPhones) Devicectl(context.Context) (wda.Runner, error) {
	return func(_ context.Context, name string, args ...string) (string, int, error) {
		at := slices.Index(args, "--device")
		if name != "xcrun" || at < 0 {
			s.t.Errorf("asked to run %s %v", name, args)
			return "", 1, errors.New("no")
		}
		p := s.of(args[at+1])
		what := strings.Join(args[2:4], " ")
		into := slices.Index(args, "--json-output")
		answer, err := p.devicectl(what, args)
		if into >= 0 {
			said, _ := json.Marshal(answer)
			if err := os.WriteFile(args[into+1], said, 0o600); err != nil {
				return "", 1, err
			}
		}
		if err != nil {
			return "ERROR: devicectl's own words", 1, err
		}
		return "", 0, nil
	}, nil
}

func (p *aPhone) devicectl(what string, args []string) (answer map[string]any, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	last := args[len(args)-1]
	p.asked = append(p.asked, what+" "+last)
	if p.out {
		p.t.Errorf("devicectl was asked %s while the cable was out: it would have used Wi-Fi", what)
		return nil, errors.New("exit status 1")
	}
	refuse := func(number int) (map[string]any, error) {
		return map[string]any{"error": map[string]any{"code": 10002, "domain": "com.apple.dt.CoreDeviceError", "userInfo": map[string]any{
			"NSUnderlyingError": map[string]any{"error": map[string]any{"code": number, "domain": "FBSOpenApplicationErrorDomain"}}}}}, errors.New("exit status 1")
	}
	if p.refuses == what {
		return refuse(p.code)
	}
	result := map[string]any{}
	switch what {
	case "info apps":
		if !slices.Contains(args, "--include-all-apps") {
			p.t.Error("only a developer's apps were asked for")
		}
		result["apps"] = p.apps
	case "info lockState":
		result["passcodeRequired"] = p.behind
	case "info processes":
		all := []map[string]any{{"processIdentifier": 1, "executable": "file:///sbin/launchd"}}
		for app, pid := range p.pids {
			all = append(all, map[string]any{"processIdentifier": pid, "executable": "file:///var/containers/Bundle/Application/" + app + "/App.app/ShopDemo"})
		}
		result["runningProcesses"] = all
	case "process launch":
		if slices.Contains(args, "--terminate-existing") {
			p.t.Error("an app of the person's was ended to open it")
		}
		if p.behind {
			return refuse(7)
		}
		if p.pids[last] == 0 {
			p.next++
			p.pids[last] = p.next
		}
		p.done("open " + last)
		if p.opens != "" {
			p.page = p.opens
		}
		result["process"] = map[string]any{"processIdentifier": p.pids[last], "executable": "file:///private/var/containers/Bundle/Application/" + last + "/App.app/ShopDemo"}
	case "process terminate":
		for app, pid := range p.pids {
			if fmt.Sprint(pid) == last {
				p.done("end " + app)
				delete(p.pids, app)
			}
		}
	case "install app":
		p.done("install " + filepath.Base(last))
	case "uninstall app":
		p.done("uninstall " + last)
	case "info files":
		var files []map[string]any
		for name := range p.reports {
			files = append(files, map[string]any{"relativePath": name, "name": name})
		}
		if filter := args[slices.Index(args, "--filter")+1]; filter != `name BEGINSWITH "ShopDemo-"` {
			p.t.Errorf("crash reports were asked for with %q", filter)
		}
		result["files"] = files
	case "copy from":
		name := args[slices.Index(args, "--source")+1]
		p.done("read " + name)
		return nil, os.WriteFile(args[slices.Index(args, "--destination")+1], []byte(p.reports[name]), 0o600)
	default:
		p.t.Errorf("devicectl was told %v", args)
		return nil, errors.New("no such thing")
	}
	return map[string]any{"result": result}, nil
}

// withPhones is an AI tool on a Mac with these iPhones, and no simulator open.
func withPhones(t *testing.T, phones ...*aPhone) *talk {
	mac := newMac(t)
	mac.open, mac.closed = nil, simhelper.ErrNoneOpen
	return at(t, mac, &somebodysPhones{t: t, phones: phones})
}

// inTheShop is one whose AI tool opened the app and looked at it.
func inTheShop(t *testing.T, p *aPhone) *talk {
	t.Helper()
	p.opens = signIn
	ai := withPhones(t, p)
	if said, failed := ai.call("open_app", map[string]any{"app": shop}); failed {
		t.Fatalf("open_app says %s", said)
	}
	if said, failed := ai.call("elements", nil); failed || !strings.Contains(said, "Sign in") {
		t.Fatalf("elements says %s", said)
	}
	p.change(func() { p.did = nil })
	return ai
}

var _ drive.Driver = (*Driver)(nil)
