package connect_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/connect"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// ── AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS ─────────────────────────────────────────────────────────────────────

// sayingFarm answers every registration with registers and every heartbeat with beats, as the workspacePlatforms field
// ("" leaves it out), and keeps the last heartbeat it was sent.
func sayingFarm(t *testing.T, registers, beats string) (*httptest.Server, *map[string]any) {
	t.Helper()
	last := &map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, field := `"nodeId":"`+goldenNode+`"`, registers
		if strings.HasSuffix(r.URL.Path, "/heartbeat") {
			data, field = `"provisionTasks":[],"commands":[]`, beats
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			*last = body
		}
		if field != "" {
			data += `,"workspacePlatforms":` + field
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{` + data + `}}`))
	}))
	t.Cleanup(server.Close)
	return server, last
}

// byTheFarm is main's rule where nobody chose: the farm's word, else undecided.
func byTheFarm(said []inventory.Platform, _ bool) platforms.Decision {
	return platforms.Heard{Platforms: said}.Decision()
}

func hearingConfig(server *httptest.Server, out *strings.Builder, probes func(context.Context) []inventory.Outcome) connect.Config {
	cfg := config(server, out, 1)
	cfg.NodeID, cfg.AgentVersion, cfg.Probes = goldenNode, "v0.6.1", probes
	cfg.Now = func() time.Time { return time.Date(2026, 12, 18, 12, 0, 10, 0, time.UTC) }
	cfg.HearsWorkspace = byTheFarm
	cfg.Driver = &connect.Driver{AppiumURL: "http://127.0.0.1:4723", Probe: func(context.Context) error { return nil },
		TunnelUp: func() bool { return true }, TunnelEverUp: func() bool { return true }}
	return cfg
}

func onePhoneEach(context.Context) []inventory.Outcome {
	return []inventory.Outcome{
		inventory.Answered(inventory.Android, []inventory.Offerable{{ID: "R5CT30ABCDE", Model: "SM-A546B"}}, nil),
		inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: "00008130-0000c0ffee0000c3", Model: "iPhone 15"}}, nil),
	}
}

// HARD LIMIT: THE FARM'S WORD NEVER STOPS AN ATTACHED PHONE FROM BEING OFFERED. Whatever the workspace is said to test, the
// heartbeat after it offers what one with no word offers.
func TestTheFarmsWordNeverStopsAnAttachedPhoneBeingOffered(t *testing.T) {
	offered := func(word string) []string {
		var out strings.Builder
		server, last := sayingFarm(t, word, word)
		cfg := hearingConfig(server, &out, onePhoneEach)
		// A signature of its own, without which no iPhone is offered to anybody (farm.AttachDevices).
		cfg.IosTeamID, cfg.IosWdaBundleID = "ABCDE12345", "com.example.WebDriverAgentRunner"
		cfg.WdaPortFor = func(context.Context, string) uint16 { return 8100 }
		if err := connect.Run(context.Background(), cfg); err != nil {
			t.Fatalf("farm %s: %v", word, err)
		}
		var ids []string
		for _, each := range (*last)["devices"].([]any) {
			text, _ := json.Marshal(each)
			for _, id := range []string{"R5CT30ABCDE", "00008130-0000c0ffee0000c3"} {
				if strings.Contains(string(text), id) {
					ids = append(ids, id)
				}
			}
		}
		return ids
	}
	silent := offered("")
	if len(silent) != 2 {
		t.Fatalf("instrument: with no word both phones are offered, got %v", silent)
	}
	for _, word := range []string{`["android"]`, `["ios"]`, `["android","ios"]`} {
		if got := offered(word); !slices.Equal(got, silent) {
			t.Errorf("farm %s: offered %v, want %v", word, got, silent)
		}
	}
}

// HARD LIMIT: THE FARM'S WORD NEVER MAKES connect REFUSE OR EXIT — not one this system cannot serve, not one that names
// nothing known, not one that changes, goes away or comes back while it runs.
func TestTheFarmsWordNeverMakesConnectRefuseOrExit(t *testing.T) {
	offAMac := func(context.Context) []inventory.Outcome {
		return []inventory.Outcome{inventory.Answered(inventory.Android, nil, nil), inventory.NotHere(inventory.IOS, "needs a Mac")}
	}
	neither := func(context.Context) []inventory.Outcome {
		return []inventory.Outcome{inventory.CouldNotAsk(inventory.Android, "no adb", "see doctor"), inventory.CouldNotAsk(inventory.IOS, "no usbmuxd", "start it")}
	}
	for _, words := range [][2]string{{`["ios"]`, `["ios"]`}, {`["tv"]`, `"android"`}, {`["android"]`, ``}, {``, `["ios"]`}, {`["ios"]`, `["android"]`}} {
		for name, probes := range map[string]func(context.Context) []inventory.Outcome{"off a Mac": offAMac, "nothing could be asked": neither, "a phone each": onePhoneEach} {
			var out strings.Builder
			server, last := sayingFarm(t, words[0], words[1])
			cfg := hearingConfig(server, &out, probes)
			cfg.MaxTicks = 3
			if err := connect.Run(context.Background(), cfg); err != nil || len(*last) == 0 {
				t.Errorf("%s, farm %v: %v after %d fields:\n%s", name, words, err, len(*last), out.String())
			}
		}
	}
}

// The screens: what the workspace tests and that this is why, in the one line that says what this machine serves.
func TestGoldenConnectThatHeardTheFarm(t *testing.T) {
	noPhone := func(context.Context) []inventory.Outcome {
		return []inventory.Outcome{inventory.Answered(inventory.Android, nil, nil), inventory.NotHere(inventory.IOS, "needs a Mac")}
	}
	noAdb := func(context.Context) []inventory.Outcome {
		return []inventory.Outcome{inventory.CouldNotAsk(inventory.Android, "the Android tools are not installed on this computer", "see doctor"),
			inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: "00008130-0000c0ffee0000c3", Model: "iPhone 15"}}, nil)}
	}
	for _, c := range []struct {
		name, word string
		probes     func(context.Context) []inventory.Outcome
		chose      platforms.Decision
	}{
		{"heard-android", `["android"]`, twoAndroidPhones, platforms.Decision{}},
		{"heard-android-iphone-there", `["android"]`, onePhoneEach, platforms.Decision{}},
		{"heard-ios-no-adb", `["ios"]`, noAdb, platforms.Decision{}},
		{"heard-ios-off-a-mac", `["ios"]`, noPhone, platforms.Decision{}},
		{"chose-iphone-heard-android", `["android"]`, func(ctx context.Context) []inventory.Outcome {
			return []inventory.Outcome{inventory.NotAsked(inventory.Android), onePhoneEach(ctx)[1]}
		}, platforms.Decision{By: platforms.Told, IOS: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out strings.Builder
			server, _ := sayingFarm(t, c.word, c.word)
			cfg := hearingConfig(server, &out, c.probes)
			if cfg.Platforms = c.chose; c.chose.Decided() {
				cfg.HearsWorkspace = func([]inventory.Platform, bool) platforms.Decision { return c.chose }
			}
			if err := connect.Run(context.Background(), cfg); err != nil {
				t.Fatal(err)
			}
			golden(t, "connect-"+c.name+".plain.golden", out.String(), server.URL)
		})
	}
}

// It is asked once the farm was heard and before anything is said of what this machine serves; what a person then leaves out
// is said as left out, though it was probed before they answered.
func TestWhatAPersonAnswersAfterTheFarmWasSilentIsWhatTheStartSays(t *testing.T) {
	var out strings.Builder
	server, _ := sayingFarm(t, "", "")
	cfg := hearingConfig(server, &out, onePhoneEach)
	calls := 0
	cfg.HearsWorkspace = func(said []inventory.Platform, registering bool) platforms.Decision {
		if calls++; calls == 1 && (!registering || len(said) != 0 || strings.Contains(out.String(), "Serves")) {
			t.Errorf("asked too late, or of a farm that spoke: registering %v, said %v:\n%s", registering, said, out.String())
		}
		return platforms.Decision{By: platforms.Told, Android: true}
	}
	if err := connect.Run(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); calls < 2 || !strings.Contains(text, "Serves    Android phones\n") || !strings.Contains(text, "Left out  iPhones — this computer is set for Android phones") {
		t.Fatalf("%d calls:\n%s", calls, text)
	}
}

// A choice that differs is a detail: under --verbose, once, and that it stands. A word that changes is said when it changes.
func TestADifferenceIsADetailAndAChangeIsSaidOnce(t *testing.T) {
	var out strings.Builder
	server, _ := sayingFarm(t, `["android","ios"]`, `["android","ios"]`)
	chosen := platforms.Decision{By: platforms.Told, Android: true}
	cfg := hearingConfig(server, &out, twoAndroidPhones)
	cfg.Platforms, cfg.MaxTicks = chosen, 3
	cfg.HearsWorkspace = func([]inventory.Platform, bool) platforms.Decision { return chosen }
	if err := connect.Run(context.Background(), cfg); err != nil || strings.Contains(out.String(), "workspace tests") {
		t.Fatalf("%v: not on the default screen:\n%s", err, out.String())
	}
	out.Reset()
	if err := connect.Run(context.Background(), verbose(cfg)); err != nil || strings.Count(out.String(), "your choice stands") != 1 {
		t.Fatalf("%v: once under --verbose:\n%s", err, out.String())
	}

	out.Reset()
	server, _ = sayingFarm(t, `["android"]`, `["android","ios"]`)
	cfg = hearingConfig(server, &out, twoAndroidPhones)
	cfg.MaxTicks = 3
	if err := connect.Run(context.Background(), cfg); err != nil || strings.Count(out.String(), "your workspace now tests Android phones and iPhones") != 1 {
		t.Fatalf("%v: a change, once:\n%s", err, out.String())
	}
}
