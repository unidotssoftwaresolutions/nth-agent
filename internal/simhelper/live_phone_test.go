//go:build darwin

package simhelper

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// LIVE, ON ONE REAL IPHONE A PERSON NAMES FOR IT. It is skipped everywhere else:
//
//	NTH_AGENT_LIVE_IPHONE=<its UDID> go test ./internal/simhelper -run TestLivePhone -v -count=1 -timeout 20m
//
// The iPhone is on the cable, unlocked, set up for Xcode and on a network this Mac reaches it over. IT NEVER LOOKS AT ITS SCREEN: it asks the
// helper for /status and whether the phone is locked, and nothing else with the key. It installs the helper, which it takes off at the end, also
// one that `setup-ios` had put there. No id, address or key is printed.
//
// IT RUNS BEFORE EACH RELEASE AND AFTER EVERY CHANGE TO THE HELPER'S SOURCE. The first part proves that the check finds an open door: the same
// helper, changed here to listen everywhere, which still wants the key.
func TestLivePhone(t *testing.T) {
	udid := os.Getenv("NTH_AGENT_LIVE_IPHONE")
	if udid == "" {
		t.Skip("NTH_AGENT_LIVE_IPHONE names no iPhone")
	}
	control, helper := livePhoneHelper(t, t.TempDir()), livePhoneHelper(t, t.TempDir())
	control.on.source = listeningEverywhere(t, control.on.source)
	phone := livePhone(t, helper, udid)
	release, err := state.HoldPhone(phone.UDID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	teams, err := helper.Teams(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	team, chosen := theAgentsOwn(t).Chosen(phone, teams)
	if !chosen {
		if len(teams) > 1 {
			t.Fatal("Xcode has more than one team: run setup-ios once to choose one")
		}
		team = teams[0]
	}
	defer func() {
		ctx, done := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute)
		defer done()
		if _, err := helper.TakeOffPhone(ctx, phone); err != nil {
			t.Errorf("THE HELPER IS STILL ON THE IPHONE: %s", WithoutIDs(err.Error()))
		}
	}()
	before := phonesCrashReports(t, phone)

	start := func(t *testing.T, h *Helper) *Running {
		t.Helper()
		began := time.Now()
		running, err := h.StartOnPhone(t.Context(), phone)
		if err != nil {
			t.Fatal(liveSaid(err))
		}
		t.Logf("started and answered: %.2f s", time.Since(began).Seconds())
		return running
	}
	build := func(t *testing.T, h *Helper) {
		t.Helper()
		began := time.Now()
		if err := h.BuildForPhone(t.Context(), phone, team); err != nil {
			t.Fatal(liveSaid(err))
		}
		t.Logf("built and signed: %.1f s", time.Since(began).Seconds())
	}

	if !t.Run("a helper that listens everywhere is found", func(t *testing.T) {
		build(t, control)
		running := start(t, control)
		defer running.Stop(t.Context())
		for _, door := range doorsOf(t, running, phone) {
			t.Logf("%s: %s", door.name, door.state)
			if want := doorStates[door.kind].control; door.state != want {
				t.Errorf("%s is %s, and has to be %s here: the check proves nothing", door.name, door.state, want)
			}
		}
	}) {
		return
	}

	t.Run("ours is closed, but over the cable and to the key", func(t *testing.T) {
		build(t, helper)
		running := start(t, helper) // which puts it over the other one
		defer running.Stop(t.Context())
		for _, door := range doorsOf(t, running, phone) {
			t.Logf("%s: %s", door.name, door.state)
			if want := doorStates[door.kind].ours; door.state != want {
				t.Errorf("%s is %s, and has to be %s", door.name, door.state, want)
			}
		}
		if !strings.HasPrefix(running.base, "http://127.0.0.1:") {
			t.Error("the forward is open to more than this Mac")
		}
		onlyTheKeyOnAPhone(t, running)
	})

	t.Run("twenty starts and stops", func(t *testing.T) {
		for range 20 {
			if err := start(t, helper).Stop(t.Context()); err != nil {
				t.Fatal(liveSaid(err))
			}
		}
	})

	t.Run("an agent that was killed leaves one, and the next start ends it", func(t *testing.T) {
		agent := exec.Command(os.Args[0], "-test.run=^TestLivePhonesKilledAgent$", "-test.v")
		agent.Env = append(os.Environ(), killedAgent+"="+helper.folder)
		out, err := agent.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := agent.Start(); err != nil {
			t.Fatal(err)
		}
		said := make([]byte, 0, 4096)
		for !strings.Contains(string(said), "IT RUNS") {
			more := make([]byte, 512)
			n, err := out.Read(more)
			said = append(said, more[:n]...)
			if err != nil {
				break
			}
		}
		_ = agent.Process.Signal(syscall.SIGKILL)
		_ = agent.Wait()
		tool := helper.on.tool(mustXcode(t, helper).environment())
		id := onAPhone(PhoneID(team.ID))
		left, err := wda.PlaceOf(t.Context(), tool, phone.UDID, id)
		if err != nil || left.PID == 0 {
			t.Fatalf("the killed agent left nothing to find (%v): %s", err != nil, WithoutIDs(string(said)))
		}
		running := start(t, helper)
		if running.pid == left.PID {
			t.Error("the one that was left is taken for the new one")
		}
		if err := running.Stop(t.Context()); err != nil {
			t.Fatal(liveSaid(err))
		}
		if now, err := wda.PlaceOf(t.Context(), tool, phone.UDID, id); err != nil || now.PID != 0 || now.Folder != left.Folder {
			t.Errorf("after the stop: running %v, still there %v", now.PID != 0, now.Folder != "")
		}
	})

	// iOS writes a crash report within seconds of a crash.
	time.Sleep(10 * time.Second)
	after := phonesCrashReports(t, phone)
	t.Logf("crash reports of the helper: %d before, %d after", before, after)
	if after != before {
		t.Errorf("%d new crash report(s)", after-before)
	}
}

const killedAgent = "NTH_AGENT_LIVE_IPHONE_KILLED"

// TestLivePhonesKilledAgent is the agent that is killed: it starts the helper another process built, says so, and waits for its end.
func TestLivePhonesKilledAgent(t *testing.T) {
	folder := os.Getenv(killedAgent)
	if folder == "" {
		t.Skip("only TestLivePhone starts it")
	}
	h := livePhoneHelper(t, "")
	h.folder = folder
	if _, err := h.StartOnPhone(t.Context(), livePhone(t, h, os.Getenv("NTH_AGENT_LIVE_IPHONE"))); err != nil {
		t.Fatal(liveSaid(err))
	}
	t.Log("IT RUNS")
	time.Sleep(time.Minute)
}

func livePhoneHelper(t *testing.T, folder string) *Helper {
	t.Helper()
	return New(filepath.Join(folder, "a folder with spaces"), "live")
}

func theAgentsOwn(t *testing.T) *Helper {
	t.Helper()
	folder, err := state.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return New(folder, "live")
}

func livePhone(t *testing.T, h *Helper, udid string) Phone {
	t.Helper()
	phones, err := h.Phones(t.Context())
	if err != nil {
		t.Fatal(liveSaid(err))
	}
	for _, p := range phones {
		if strings.EqualFold(p.UDID, udid) {
			if err := p.Usable(); err != nil {
				t.Fatal(err)
			}
			p.Name = "the live iPhone"
			return p
		}
	}
	t.Fatal("the iPhone that was named is not on the cable")
	return Phone{}
}

func mustXcode(t *testing.T, h *Helper) xcode {
	t.Helper()
	x, err := h.on.xcode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// liveSaid is an error with what lies behind it, and without an id.
func liveSaid(err error) string {
	said := err.Error()
	var step *Step
	var failed *BuildFailed
	if errors.As(err, &step) {
		said += " " + step.Reason
	}
	if errors.As(err, &failed) {
		said += " " + failed.Reason
	}
	return WithoutIDs(said)
}

// ── ITS DOORS ────────────────────────────────────────────────────────────────────────────────────────────────────────

type door struct {
	name  string // which holds no address
	kind  string
	state string
}

// doorStates is what each kind of door has to be. "No answer" is never good: it would mean that the phone was not reached at all. That it was
// is what Apple's own port shows, which every iPhone keeps open.
var doorStates = map[string]struct{ ours, control string }{
	"helper":   {ours: "refused", control: "open"},
	"pictures": {ours: "refused", control: "refused"},
	"apple":    {ours: "open", control: "open"},
}

// doorsOf tries the helper's port, the picture stream's and Apple's own, on each address the phone has besides its own loopback.
func doorsOf(t *testing.T, running *Running, phone Phone) (doors []door) {
	t.Helper()
	port := 0
	if on, ok := running.on.(*onPhone); ok {
		port = on.port
	}
	if port == 0 {
		t.Fatal("instrument guard: the helper's port is not known")
	}
	for where, address := range map[string]string{"its Wi-Fi address": wifiAddress(t, running), "the tunnel's address": tunnelAddress(t, running, phone)} {
		if ip := net.ParseIP(address); ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
			t.Fatalf("the phone has no address for %s: put it on this Mac's network", where)
		}
		for _, one := range []struct {
			kind, name string
			port       int
		}{{"helper", "the helper's port", port}, {"pictures", "the picture stream's port", 9100}, {"apple", "Apple's own port", 62078}} {
			doors = append(doors, door{one.name + " on " + where, one.kind, knock(net.JoinHostPort(address, strconv.Itoa(one.port)))})
		}
	}
	return doors
}

func knock(at string) string {
	for range 2 { // a phone on Wi-Fi sleeps, and may miss the first
		c, err := net.DialTimeout("tcp", at, 4*time.Second)
		if err == nil {
			_ = c.Close()
			return "open"
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			return "refused"
		}
	}
	return "without an answer"
}

func wifiAddress(t *testing.T, running *Running) string {
	t.Helper()
	answer, err := running.Ask(t.Context(), http.MethodGet, "/status", nil)
	if err != nil {
		t.Fatal(WithoutIDs(err.Error()))
	}
	defer answer.Body.Close()
	var status struct {
		Value struct{ IOS struct{ IP string } }
	}
	if err := json.NewDecoder(answer.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	return status.Value.IOS.IP
}

func tunnelAddress(t *testing.T, running *Running, phone Phone) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "details.json")
	on := running.on.(*onPhone)
	if _, _, err := on.tool(t.Context(), "xcrun", "devicectl", "device", "info", "details", "--device", phone.UDID, "--json-output", file); err != nil {
		t.Fatal(WithoutIDs(err.Error()))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var details struct {
		Result struct {
			Connection struct {
				Tunnel string `json:"tunnelIPAddress"`
			} `json:"connectionProperties"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &details); err != nil {
		t.Fatal(err)
	}
	return details.Result.Connection.Tunnel
}

// onlyTheKeyOnAPhone asks over the cable. What is asked without the key or with a wrong one would touch or show nothing even if it were let in.
func onlyTheKeyOnAPhone(t *testing.T, running *Running) {
	t.Helper()
	ask := func(method, path, key string) int {
		t.Helper()
		request, _ := http.NewRequest(method, running.base+path, nil)
		switch key {
		case "right":
			running.admit(request)
		case "wrong":
			request.Header.Set(keyHeader, "not-the-key")
		}
		answer, err := running.client.Do(request)
		if err != nil {
			t.Fatal(WithoutIDs(err.Error()))
		}
		defer answer.Body.Close()
		for name := range answer.Header {
			if strings.HasPrefix(name, "Access-Control") {
				t.Errorf("an answer tells browsers %s", name)
			}
		}
		return answer.StatusCode
	}
	for _, one := range []struct{ method, path string }{{"GET", "/status"}, {"GET", "/health"}, {"GET", "/wda/locked"}, {"GET", "/wda/shutdown"},
		{"GET", "/nothing/here"}, {"POST", "/session"}, {"OPTIONS", "/status"}} {
		none, wrong := ask(one.method, one.path, ""), ask(one.method, one.path, "wrong")
		t.Logf("%s %s: no key %d, wrong key %d", one.method, one.path, none, wrong)
		if none != http.StatusNotFound || wrong != http.StatusNotFound {
			t.Errorf("%s %s was answered without the key", one.method, one.path)
		}
	}
	status, locked := ask("GET", "/status", "right"), ask("GET", "/wda/locked", "right")
	t.Logf("with the key: /status %d, /wda/locked %d", status, locked)
	if status != http.StatusOK || locked != http.StatusOK {
		t.Error("the key opens nothing")
	}
}

// phonesCrashReports counts the helper's own. The names of all others are read past, and none is printed.
func phonesCrashReports(t *testing.T, phone Phone) int {
	t.Helper()
	file := filepath.Join(t.TempDir(), "files.json")
	if err := exec.CommandContext(t.Context(), "xcrun", "devicectl", "device", "info", "files", "--device", phone.UDID, "--domain-type", "systemCrashLogs", "--json-output", file).Run(); err != nil {
		t.Fatalf("the phone's crash reports could not be counted: %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Result struct {
			Files []struct {
				Path string `json:"relativePath"`
				Name string `json:"name"`
			} `json:"files"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &listed); err != nil || listed.Result.Files == nil {
		t.Fatalf("the phone's crash reports could not be read: %v", err)
	}
	ours := 0
	for _, one := range listed.Result.Files {
		if strings.Contains(first(one.Path, one.Name), "WebDriverAgentRunner") {
			ours++
		}
	}
	return ours
}
