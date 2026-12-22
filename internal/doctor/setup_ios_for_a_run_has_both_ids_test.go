package doctor_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// SINCE 0.10.0 setup-ios WITHOUT ITS IDS DOES ANOTHER JOB: it puts an AI tool's helper app on the iPhone. All that doctor's checks and steps say is
// about runs, so each setup-ios they give has both ids: the ones declared here, or a placeholder. The line about an AI tool on a real iPhone gives
// the bare one, which is right there (iphones_test.go).
var (
	aSetup     = regexp.MustCompile(`(\S+ )?setup-ios(\S*(?: \S+){0,4})`)
	withTheIDs = regexp.MustCompile(`^ --ios-team-id [\w.]+ --ios-wda-bundle-id [\w.]+`)
)

// bareSetups is each setup-ios in what a report says that a person would run without both ids. In what to do, any mention is one to run; in a fact,
// only a command that is spelled whole.
func bareSetups(r doctor.Report) (bare []string, given int) {
	look := func(where, text string, toDo bool) {
		for _, m := range aSetup.FindAllStringSubmatch(text, -1) {
			if !toDo && !strings.HasSuffix(m[1], "@latest ") {
				continue
			}
			given++
			if !withTheIDs.MatchString(m[2]) {
				bare = append(bare, where+": "+m[0])
			}
		}
	}
	for _, c := range r.Checks {
		look(c.Name+", detail", c.Detail, false)
		look(c.Name+", limits", c.Limits, false)
		look(c.Name+", need", c.Need, false)
		look(c.Name+", remedy", c.Remedy, true)
	}
	for _, s := range r.Steps {
		look(s.Title+", why", s.Why, false)
		look(s.Title+", note", s.Note, true)
		for _, typed := range s.Commands {
			look(s.Title, typed, true)
		}
		for _, way := range s.Ways {
			look(s.Title, way.Command, true)
		}
	}
	return bare, given
}

func TestNoSentenceForARunGivesSetupIosWithoutBothIDs(t *testing.T) {
	const team, bundle = "TEAM7QZ4X2", "com.example.ada.WebDriverAgentRunner"
	good := map[string]string{"WebDriverAgentLib": team, "WebDriverAgentRunner": team}
	forAnotherPhone := realProfiles()
	forAnotherPhone[0].ProvisionedDevices = []string{"00008110-0000C0FFEE0000B2"}
	for _, c := range []struct {
		name     string
		change   func(*doctor.Env)
		check    string // whose remedy gives the command, "" when none does
		declared string
	}{
		{"all is well", func(*doctor.Env) {}, "", ""},
		{"no profile", func(e *doctor.Env) { e.IosProfiles = profilesOf(nil) }, "iOS provisioning profile", team + " " + bundle},
		{"no profile, and no team declared", func(e *doctor.Env) { e.IosProfiles, e.IosTeamID = profilesOf(nil), "" }, "iOS provisioning profile", "TEAM " + bundle},
		{"a profile without this phone", func(e *doctor.Env) { e.IosProfiles = profilesOf(forAnotherPhone) }, "iOS provisioning profile", team + " " + bundle},
		{"no project", func(e *doctor.Env) { e.WdaProjectPath = "" }, "iOS WebDriverAgent project", team + " " + bundle},
		{"a project that cannot be read", func(e *doctor.Env) {
			e.Run = func(context.Context, string, ...string) (string, error) { return "", errors.New("no") }
		}, "iOS WebDriverAgent project", team + " " + bundle},
		{"a target with no team", func(e *doctor.Env) { e.Run = envFor(team, nil, map[string]string{"WebDriverAgentRunner": team}).Run }, "iOS WebDriverAgent project", team + " " + bundle},
		{"a target with no team, and nothing declared", func(e *doctor.Env) {
			e.Run, e.IosTeamID, e.IosWdaBundleID = envFor(team, nil, nil).Run, "", ""
		}, "iOS WebDriverAgent project", "TEAM com.yourcompany.WebDriverAgentRunner"},
		{"a target of another team", func(e *doctor.Env) {
			e.Run = envFor(team, nil, map[string]string{"WebDriverAgentLib": "SOMEONEELS", "WebDriverAgentRunner": team}).Run
		}, "iOS WebDriverAgent project", team + " " + bundle},
	} {
		for _, d := range []platforms.Decision{{}, {By: platforms.Told, IOS: true}} {
			env := envFor(team, realProfiles(), good)
			env.Platforms = d
			c.change(&env)
			report := doctor.Diagnose(t.Context(), env, iphoneSeen())
			bare, given := bareSetups(report)
			if len(bare) > 0 {
				t.Errorf("%s: %d of %d have no ids:\n%s", c.name, len(bare), given, strings.Join(bare, "\n"))
			}
			if given == 0 {
				t.Errorf("instrument guard: %s: no setup-ios was read at all", c.name)
			}
			if c.check == "" {
				continue
			}
			ids := strings.Fields(c.declared)
			want := "npx nthcase-agent@latest setup-ios --ios-team-id " + ids[0] + " --ios-wda-bundle-id " + ids[1]
			if said := checkNamed(t, report, c.check); !strings.Contains(said.Remedy, want) {
				t.Errorf("%s: its remedy does not give %q: %q", c.name, want, said.Remedy)
			}
		}
	}

	// And on a computer with no iPhone, or that is no Mac, where the same paragraphs are printed by --why.
	for _, system := range []string{"darwin", "linux", "windows"} {
		env := envFor("", nil, good)
		env.System, env.IosWdaBundleID = system, ""
		if bare, given := bareSetups(doctor.Diagnose(t.Context(), env, []inventory.Outcome{inventory.NotHere(inventory.IOS, ios.NeedsAMac)})); len(bare) > 0 || given == 0 {
			t.Errorf("%s, no iPhone: %d given, without ids: %v", system, given, bare)
		}
	}
}

func profilesOf(p []ios.Profile) func(context.Context) ([]ios.Profile, error) {
	return func(context.Context) ([]ios.Profile, error) { return p, nil }
}
