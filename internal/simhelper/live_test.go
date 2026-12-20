//go:build darwin

package simhelper

import (
	"bufio"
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
)

// LIVE, ON ONE SIMULATOR A PERSON MADE FOR IT. It is asked for by name and skips everywhere else:
//
//	NTH_AGENT_LIVE_SIMULATOR=<the id of an open simulator> go test ./internal/simhelper -run TestLive -v -count=1 -timeout 20m
//
// It builds the helper with this Mac's Xcode into a folder of its own, and touches no simulator but that one.
func TestLive(t *testing.T) {
	udid := os.Getenv("NTH_AGENT_LIVE_SIMULATOR")
	if udid == "" {
		t.Skip("NTH_AGENT_LIVE_SIMULATOR names no simulator")
	}
	sim := Simulator{UDID: udid, Name: "the live simulator"}
	h := New(filepath.Join(t.TempDir(), "a folder with spaces"), "live")
	started := time.Now()
	if err := h.Build(t.Context()); err != nil {
		var failed *BuildFailed
		errors.As(err, &failed)
		t.Fatalf("%v (%+v)", err, failed)
	}
	t.Logf("first build: %.1f s", time.Since(started).Seconds())
	started = time.Now()
	if ready, err := h.Built(t.Context()); !ready || err != nil {
		t.Fatalf("Built: %v %v", ready, err)
	}
	if err := h.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Logf("finding it built, twice: %.3f s", time.Since(started).Seconds())

	start := func(t *testing.T) *Running {
		t.Helper()
		began := time.Now()
		running, err := h.Start(t.Context(), sim)
		if err != nil {
			var twice *StoppedTwice
			errors.As(err, &twice)
			t.Fatalf("%v (%+v)", err, twice)
		}
		t.Logf("started and answered: %.2f s", time.Since(began).Seconds())
		return running
	}
	before := crashReports(t)

	t.Run("only 127.0.0.1 is open, and only to the key", func(t *testing.T) {
		running := start(t)
		defer running.Stop(t.Context())
		onlyLoopback(t, running)
		onlyTheKey(t, running)
		keyIsInNoLog(t, running)
	})

	t.Run("twenty starts and stops", func(t *testing.T) {
		for range 20 {
			if err := start(t).Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	})

	// The agent never uses the helper's own stop address; the patch is there for whoever does.
	t.Run("its own stop address does not crash it", func(t *testing.T) {
		for range 5 {
			running := start(t)
			request, _ := http.NewRequest(http.MethodGet, running.base+"/wda/shutdown", nil)
			running.admit(request)
			answer, err := running.client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			answer.Body.Close()
			select {
			case <-running.Died():
			case <-time.After(10 * time.Second):
				t.Error("it was told to stop and did not")
				_ = running.Stop(t.Context())
			}
		}
	})

	t.Run("a death on start is noticed, and tried once more", func(t *testing.T) {
		launches := 0
		real := h.on.run
		h.on.run = func(ctx context.Context, env []string, program string, args ...string) ([]byte, error) {
			said, err := real(ctx, env, program, args...)
			if len(args) > 1 && args[1] == "launch" {
				if launches++; launches == 1 { // the first one is ended as it starts, after simctl said it was launched
					if pid, err := launchedAs(said); err == nil {
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
			}
			return said, err
		}
		defer func() { h.on.run = real }()
		running := start(t)
		if launches != 2 {
			t.Errorf("%d launches, want 2", launches)
		}
		if err := running.LetGo(t.Context()); err != nil {
			t.Error(err)
		}
		if said, err := exec.Command("xcrun", "simctl", "get_app_container", udid, BundleID).CombinedOutput(); err == nil {
			t.Errorf("the helper is still on the simulator: %s", said)
		}
	})

	// macOS writes a crash report some seconds after the crash. The last two starts, which end in no crash, took longer.
	after := crashReports(t)
	t.Logf("crash reports of the helper: %d before, %d after", before, after)
	if after != before {
		t.Errorf("%d new crash report(s)", after-before)
	}
}

func crashReports(t *testing.T) int {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	found, err := filepath.Glob(filepath.Join(home, "Library", "Logs", "DiagnosticReports", "WebDriverAgentRunner*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

// onlyLoopback reads every internet socket the helper's process has, and then tries its port from the Mac's other addresses.
func onlyLoopback(t *testing.T, running *Running) {
	t.Helper()
	said, err := exec.Command("/usr/sbin/lsof", "-nP", "-w", "-a", "-p", strconv.Itoa(running.pid), "-i").Output()
	if err != nil {
		t.Fatalf("lsof: %v", err)
	}
	listening := 0
	for line := range strings.Lines(string(said)) {
		if strings.HasPrefix(line, "COMMAND") {
			continue
		}
		t.Logf("open: %s", strings.Join(strings.Fields(line)[4:], " "))
		if !strings.Contains(line, "TCP 127.0.0.1:") {
			t.Errorf("open to more than this Mac: %s", strings.TrimSpace(line))
		}
		if strings.Contains(line, "(LISTEN)") {
			listening++
		}
	}
	if listening != 1 {
		t.Errorf("it listens %d times, want once", listening)
	}
	port := running.base[strings.LastIndex(running.base, ":")+1:]
	tried := 0
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		ip, _, err := net.ParseCIDR(address.String())
		if err != nil || ip.String() == "127.0.0.1" || ip.IsLinkLocalUnicast() {
			continue
		}
		tried++
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), port), 2*time.Second); err == nil {
			c.Close()
			t.Error("its port answers on another address of this Mac")
		}
	}
	t.Logf("refused on %d other addresses of this Mac", tried)
}

func onlyTheKey(t *testing.T, running *Running) {
	t.Helper()
	ask := func(method, path, key string) (int, http.Header) {
		t.Helper()
		request, _ := http.NewRequest(method, running.base+path, nil)
		request.Header.Set("Origin", "https://example.com")
		switch key {
		case "right":
			running.admit(request)
		case "wrong":
			request.Header.Set(keyHeader, "not-the-key")
		}
		answer, err := running.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		return answer.StatusCode, answer.Header
	}
	for _, path := range []string{"/status", "/health", "/source", "/screenshot", "/wda/activeAppInfo", "/wda/shutdown"} {
		none, _ := ask(http.MethodGet, path, "")
		wrong, _ := ask(http.MethodGet, path, "wrong")
		t.Logf("%s: no key %d, wrong key %d", path, none, wrong)
		if none != http.StatusNotFound || wrong != http.StatusNotFound {
			t.Errorf("%s was answered without the key", path)
		}
	}
	if code, _ := ask(http.MethodPost, "/session", ""); code != http.StatusNotFound {
		t.Errorf("POST /session without the key: %d", code)
	}
	code, headers := ask(http.MethodGet, "/status", "right")
	if code != http.StatusOK {
		t.Errorf("/status with the key: %d", code)
	}
	asked, first := ask(http.MethodOptions, "/status", "")
	t.Logf("/status with the key %d; a browser asking first (OPTIONS) %d", code, asked)
	for _, set := range []http.Header{headers, first} {
		for name := range set {
			if strings.HasPrefix(name, "Access-Control") {
				t.Errorf("an answer tells browsers %s", name)
			}
		}
	}
	// It is the helper that answers, and after all those refusals it still does its work.
	answer, err := running.Ask(t.Context(), http.MethodGet, "/wda/activeAppInfo", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	var front struct {
		Value struct{ BundleID string }
	}
	if err := json.NewDecoder(answer.Body).Decode(&front); err != nil || front.Value.BundleID == "" {
		t.Errorf("what is in front: %+v %v", front, err)
	}
}

// keyIsInNoLog reads the simulator's own log since the start, line by line, for the key. It never prints it.
func keyIsInNoLog(t *testing.T, running *Running) {
	t.Helper()
	request, _ := http.NewRequest(http.MethodGet, running.base, nil)
	running.admit(request)
	key := request.Header.Get(keyHeader)
	log := exec.Command("xcrun", "simctl", "spawn", running.sim.UDID, "log", "show", "--last", "2m", "--info", "--debug", "--style", "compact")
	out, err := log.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Start(); err != nil {
		t.Fatal(err)
	}
	lines, ours, held := 0, 0, 0
	read := bufio.NewScanner(out)
	read.Buffer(nil, 16<<20)
	for read.Scan() {
		lines++
		if strings.Contains(read.Text(), "WebDriverAgentRunner") {
			ours++
		}
		if strings.Contains(read.Text(), key) {
			held++
		}
	}
	if err := errors.Join(read.Err(), log.Wait()); err != nil {
		t.Fatal(err)
	}
	t.Logf("the simulator's log: %d lines, %d of them name the helper, %d hold the key", lines, ours, held)
	if held > 0 || ours == 0 {
		t.Error("the key is in the simulator's log, or the log was not read")
	}
}
