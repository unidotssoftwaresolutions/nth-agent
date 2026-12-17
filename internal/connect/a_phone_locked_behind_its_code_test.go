package connect_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/connect"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A_PHONE_LOCKED_BEHIND_ITS_CODE, tick by tick through the loop: a phone locked behind its code is taken off offer and said
// once; unlocked, it is offered on the next tick; a phone in a run's hands is never judged — whether the farm's answer named
// its lease or the tunnel saw the run's session first; and "cannot tell" keeps it offered and is said once.

const lockSerial = "R5LOCKTICK"

// The dumps as the farm's rack node recorded them (API 36 / Android 16), cut to the lines read; the user's name replaced.
func trustSays(locked string) string {
	return " User \"Owner\" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=" + locked + ", isActiveUnlockRunning=0\n"
}

const pinSet = "User State:\n  User 0\n    CredentialType: PIN\n"

// tickPhone is one phone on the cable whose lock state the test scripts per probe — probe 1 is the registration's, probe
// n+1 the n-th heartbeat's — and the probes that read its lock state.
type tickPhone struct {
	mu        sync.Mutex
	probe     int
	trust     []string // per probe; "" = adb answered nothing
	trustRead []int    // the probes that read dumpsys trust
}

func (p *tickPhone) run(_ context.Context, args ...string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case args[0] == "devices":
		p.probe++
		return "List of devices attached\n" + lockSerial + " device usb:1-1 transport_id:3\n", nil
	case len(args) == 5 && args[3] == "getprop" && args[4] == "ro.product.model":
		return "Test Phone\n", nil
	case len(args) == 5 && args[3] == "dumpsys" && args[4] == "lock_settings":
		return pinSet, nil
	case len(args) == 5 && args[3] == "dumpsys" && args[4] == "trust":
		p.trustRead = append(p.trustRead, p.probe)
		return p.trust[min(p.probe, len(p.trust))-1], nil
	}
	return "", nil
}

func (p *tickPhone) readAt() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.trustRead...)
}

// lockFarm answers each heartbeat with the leased list the test scripts for it, and keeps every report it was sent.
type lockFarm struct {
	mu        sync.Mutex
	leased    [][]string // per heartbeat; nil = the field is not sent
	reports   [][]byte   // registration first, then each heartbeat
	onArrival func(heartbeat int)
}

func (f *lockFarm) serve(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reports = append(f.reports, body)
		heartbeat := len(f.reports) - 1
		var leased []string
		if heartbeat >= 1 && heartbeat <= len(f.leased) {
			leased = f.leased[heartbeat-1]
		}
		arrival := f.onArrival
		f.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/register") {
			w.Write([]byte(`{"success":true,"data":{"nodeId":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}}`))
			return
		}
		if arrival != nil {
			arrival(heartbeat)
		}
		data := map[string]any{"provisionTasks": []any{}, "commands": []any{}}
		if leased != nil {
			data["leasedDeviceIds"] = leased
		}
		answer, _ := json.Marshal(map[string]any{"success": true, "data": data})
		w.Write(answer)
	}))
	t.Cleanup(server.Close)
	return server
}

// android says what report n (0 = the registration) told the farm about Android: how many it offered, and why not.
func (f *lockFarm) android(t *testing.T, n int) (offered int, reason string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if n >= len(f.reports) {
		t.Fatalf("report %d was never sent (%d were)", n, len(f.reports))
	}
	var report struct {
		PlatformOutcomes []struct {
			Platform       string  `json:"platform"`
			Reason         *string `json:"reason"`
			OfferableCount *int    `json:"offerableCount"`
		} `json:"platformOutcomes"`
	}
	if err := json.Unmarshal(f.reports[n], &report); err != nil {
		t.Fatal(err)
	}
	for _, o := range report.PlatformOutcomes {
		if o.Platform == "Android" {
			if o.Reason != nil {
				reason = *o.Reason
			}
			return *o.OfferableCount, reason
		}
	}
	t.Fatalf("report %d said nothing about Android", n)
	return 0, ""
}

func lockLoop(t *testing.T, phone *tickPhone, farm *lockFarm, heartbeats int, sessions connect.PhoneSessions) string {
	t.Helper()
	var out strings.Builder
	cfg := config(farm.serve(t), &out, heartbeats)
	cfg.Probes = connect.ProbeSetFor("linux", map[inventory.Platform]bool{inventory.IOS: true}, phone.run, nil, time.Second, false)
	cfg.Sessions = sessions
	if err := connect.Run(context.Background(), cfg); err != nil {
		t.Fatalf("the loop: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestALockedPhoneIsTakenOutSaidOnceAndOfferedAgainOnceUnlocked(t *testing.T) {
	open, locked := trustSays("0"), trustSays("1")
	phone := &tickPhone{trust: []string{open, locked, locked, locked, open}}
	farm := &lockFarm{}
	out := lockLoop(t, phone, farm, 4, nil)

	sentence := android.LockedReason("Test Phone")
	for n, want := range []int{1, 0, 0, 0, 1} {
		offered, reason := farm.android(t, n)
		if offered != want {
			t.Fatalf("report %d: offered %d, want %d", n, offered, want)
		}
		if (want == 0) != strings.Contains(reason, sentence) {
			t.Fatalf("report %d: the platform outcome says why exactly while the phone is taken out: %q", n, reason)
		}
	}
	farm.mu.Lock()
	lockedReport := string(farm.reports[2])
	farm.mu.Unlock()
	if !strings.Contains(lockedReport, `"presentDevices":[{"id":"`+lockSerial+`","platform":"Android","model":"Test Phone"`) {
		t.Fatalf("a phone taken out is still the machine's phone, named present with what it said of itself:\n%s", lockedReport)
	}
	if got := strings.Count(out, sentence); got != 1 {
		t.Fatalf("the console says it ONCE over three locked ticks, said it %d time(s):\n%s", got, out)
	}
	if !strings.Contains(out, android.LockedRemedy) {
		t.Fatalf("the console says what to do:\n%s", out)
	}
	if got := strings.Count(out, "Test Phone is offered again"); got != 1 {
		t.Fatalf("unlocked, it is said to be offered again, once; said %d time(s):\n%s", got, out)
	}
	if strings.Contains(out, "Owner") {
		t.Fatal("the user's name the trust dump quotes is never printed")
	}
}

func TestAPhoneTheFarmSaysIsLeasedIsNotJudgedUntilTheLeaseIsGivenBack(t *testing.T) {
	open, locked := trustSays("0"), trustSays("1")
	// Offered at the registration and the first heartbeat; the farm's answers to heartbeats 1 and 2 name it leased, and the
	// run locks it; the answer to heartbeat 3 does not name it — the lease is given back, still locked.
	phone := &tickPhone{trust: []string{open, open, locked, locked, locked}}
	farm := &lockFarm{leased: [][]string{{lockSerial}, {lockSerial}, {}, {}}}
	out := lockLoop(t, phone, farm, 4, nil)

	if got := phone.readAt(); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 5 {
		t.Fatalf("a leased phone's lock state is not even read: read at probes %v, want [1 2 5]", got)
	}
	for n, want := range []int{1, 1, 1, 1, 0} {
		if offered, _ := farm.android(t, n); offered != want {
			t.Fatalf("report %d: offered %d, want %d — a run's phone stays offered, locked or not, until its lease ends", n, offered, want)
		}
	}
	if strings.Count(out, android.LockedReason("Test Phone")) != 1 {
		t.Fatalf("judged again once the lease is given back, and said once:\n%s", out)
	}
}

// fakeSessions is the tunnel's record of sessions, as the loop reads it (tunnel.Tunnel's SessionMark and UsedSince).
type fakeSessions struct {
	mu        sync.Mutex
	started   uint64
	startedAt map[string]uint64
	open      map[string]bool
}

func (s *fakeSessions) SessionMark() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

func (s *fakeSessions) UsedSince(phone string, mark uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open[phone] || s.startedAt[phone] > mark
}

func (s *fakeSessions) start(phone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started++
	s.startedAt[phone], s.open[phone] = s.started, true
}

func (s *fakeSessions) end(phone string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open[phone] = false
}

// THE GAP THE FARM'S LIST CANNOT COVER: a lease granted after the farm answered. Its run starts a session — the tunnel sees it
// at once — locks the phone and ends the session, all before the next answer could name the lease. The phone is not judged.
func TestALeaseTheFarmHasNotNamedYetIsSeenByItsSession(t *testing.T) {
	open, locked := trustSays("0"), trustSays("1")
	phone := &tickPhone{trust: []string{open, open, locked, locked, locked}}
	sessions := &fakeSessions{startedAt: map[string]uint64{}, open: map[string]bool{}}
	farm := &lockFarm{
		// The answer to heartbeat 1 was written before the lease; the one to heartbeat 2 names it; the one to heartbeat 3 does
		// not — given back.
		leased: [][]string{{}, {lockSerial}, {}, {}},
		onArrival: func(heartbeat int) {
			if heartbeat == 1 { // just after the loop took its mark for heartbeat 1: the run starts, locks, and its session ends
				sessions.start(lockSerial)
				sessions.end(lockSerial)
			}
		},
	}
	out := lockLoop(t, phone, farm, 4, sessions)

	if got := phone.readAt(); len(got) != 3 || got[2] != 5 {
		t.Fatalf("the run's phone is not judged on probes 3 and 4 (its session, then the farm's list), and judged on 5: read at %v", got)
	}
	for n, want := range []int{1, 1, 1, 1, 0} {
		if offered, _ := farm.android(t, n); offered != want {
			t.Fatalf("report %d: offered %d, want %d", n, offered, want)
		}
	}
	if strings.Count(out, android.LockedReason("Test Phone")) != 1 {
		t.Fatalf("said once, when it was judged:\n%s", out)
	}
}

func TestCannotTellIsOfferedAndSaidOnceUntilItCanBeToldAgain(t *testing.T) {
	open := trustSays("0")
	// Untold for three ticks, told once (open), untold again.
	phone := &tickPhone{trust: []string{"", "", "", open, ""}}
	farm := &lockFarm{}
	out := lockLoop(t, phone, farm, 4, nil)

	for n := range 5 {
		if offered, reason := farm.android(t, n); offered != 1 || strings.Contains(reason, "is locked") {
			t.Fatalf("report %d: cannot tell keeps the phone offered and tells the farm nothing: offered %d, %q", n, offered, reason)
		}
	}
	if got := strings.Count(out, "the agent cannot tell whether Test Phone is locked behind a code"); got != 2 {
		t.Fatalf("said once over the first three ticks, and once more when it became untellable again — %d time(s):\n%s", got, out)
	}
	if strings.Contains(out, "offered again") {
		t.Fatalf("a phone that was never taken out is not said to be offered again:\n%s", out)
	}
}
