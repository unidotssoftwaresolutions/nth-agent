package simhelper

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
)

// ── BUILT AND SIGNED FOR ONE TEAM AND ITS IPHONES ────────────────────────────────────────────────────────────────────
//
// Kept beside the simulators' helper, by the same rule: another Xcode, agent, source or team is another folder. Besides that, a signed app
// says itself which iPhones it runs on and until when, in the profile Apple made for it. So that is read, and no day is counted.

// forPhones begins the folder's name.
const forPhones = "phone-"

// buildWithin bounds a build, which on a busy Mac compiles for minutes and asks Apple for a profile.
const buildWithin = 10 * time.Minute

// signedRecipe is how the helper is built for an iPhone. THE TEAM AND THE BUNDLE ID ARE GIVEN HERE ALONE, on the command line, where they cover
// every target. The carried source names neither.
func signedRecipe(x xcode, p Phone, team, id string) []string {
	return []string{"build-for-testing", "-quiet", "-scheme", scheme, "-destination", "id=" + p.UDID,
		"-allowProvisioningUpdates", "-allowProvisioningDeviceRegistration",
		"DEVELOPMENT_TEAM=" + team, "PRODUCT_BUNDLE_IDENTIFIER=" + id, "CODE_SIGN_STYLE=Automatic",
		"IPHONEOS_DEPLOYMENT_TARGET=" + x.lowestOnPhone(), "RUN_CLANG_STATIC_ANALYZER=NO", "COMPILER_INDEX_STORE_ENABLE=NO"}
}

// phoneHome is the folder for this team's helper, by its bundle id: the same for each of the team's iPhones.
func (h *Helper) phoneHome(x xcode, id string) (string, error) {
	return h.home(x, forPhones, signedRecipe(x, Phone{}, "", id))
}

// Why a built helper is good no more, for this iPhone.
const (
	notBuilt     = "it is not built"
	noProfile    = "its profile cannot be read"
	anotherPhone = "this iPhone is not in its profile"
	ranOut       = "its profile has run out"
)

// profileOf is where Xcode puts the profile in a signed app.
func profileOf(home string) string { return filepath.Join(home, appName, ProfileName) }

// ProfileName is the file inside a signed app that says which iPhones it runs on, and until when. It is only ever read.
const ProfileName = "embedded.mobileprovision"

// good reads the profile of a built helper, and says why it cannot be used on this iPhone, "" when it can.
func (h *Helper) good(ctx context.Context, home, id string, p Phone) (why string) {
	if !whole(home, onAPhone(id)) {
		return notBuilt
	}
	profile, err := h.on.profile(ctx, profileOf(home))
	if err != nil || !profile.Covers(onAPhone(id)) {
		return noProfile
	}
	until, err := time.Parse(time.RFC3339, profile.Expires)
	switch {
	case err != nil:
		return noProfile
	case !profile.CoversDevice(p.UDID):
		return anotherPhone
	case !h.on.now().Before(until):
		return ranOut
	}
	return ""
}

// BuiltForPhone says whether the helper is built for this iPhone and this team, so that BuildForPhone builds nothing.
func (h *Helper) BuiltForPhone(ctx context.Context, p Phone, team ios.Team) bool {
	x, err := h.on.xcode(ctx)
	if h.on.goos != "darwin" || err != nil {
		return false
	}
	home, err := h.phoneHome(x, PhoneID(team.ID))
	if err != nil {
		return false
	}
	why := h.good(ctx, home, PhoneID(team.ID), p)
	return why == ""
}

// BuildForPhone builds and signs the helper for this iPhone, unless a good one is there, and remembers the team. THE PERSON HAS SAID YES: it
// lets Apple add the iPhone to their team. A helper another team signed before is taken off the iPhone.
func (h *Helper) BuildForPhone(ctx context.Context, p Phone, team ios.Team) error {
	if h.on.goos != "darwin" {
		return needsAMac
	}
	if !phoneShape.MatchString(p.UDID) {
		return errors.New("not an iPhone's id")
	}
	x, err := h.on.xcode(ctx)
	if err != nil {
		return needsXcode
	}
	id := PhoneID(team.ID)
	home, err := h.phoneHome(x, id)
	if err != nil {
		return err
	}
	ctx, done := context.WithTimeoutCause(ctx, buildWithin, &BuildFailed{Reason: "it took longer than " + buildWithin.String()})
	defer done()
	release, err := h.toBuild(ctx)
	if err != nil {
		return err
	}
	defer release()
	tool := h.on.tool(x.environment())
	if why := h.good(ctx, home, id, p); why != "" {
		err := h.buildInto(ctx, build{home: home, id: onAPhone(id), recipe: signedRecipe(x, p, team.ID, id), products: "Debug-iphoneos", udid: p.UDID,
			run: func(ctx context.Context, args ...string) ([]byte, error) {
				said, _, err := tool(ctx, "/usr/bin/xcodebuild", args...)
				return []byte(said), err
			}})
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		var failed *BuildFailed
		if errors.As(err, &failed) {
			if missing := notInstalled.FindStringSubmatch(failed.Reason); missing != nil {
				return needsPlatform(strings.TrimRight(missing[1], "."))
			}
			return &BuildFailed{Reason: withoutNames(failed.Reason, p, team)}
		}
		if err != nil {
			return err
		}
		if why := h.good(ctx, home, id, p); why != "" {
			return &BuildFailed{Reason: "the app it made cannot be used: " + why}
		}
	}
	kept := h.remembered(p)
	if kept.ID == id {
		return nil
	}
	if kept.ID != "" {
		if _, err := h.takeOff(ctx, tool, p, kept.ID); err != nil {
			return err
		}
	}
	return h.remember(p, record{ID: id})
}

var (
	anAddress = regexp.MustCompile(`[^\s"'(]+@[^\s"')]+`)
	aPhonesID = regexp.MustCompile(`[0-9A-Fa-f]{8}-[0-9A-Fa-f]{16}|\b[0-9a-f]{40}\b`)
)

// withoutNames is what Xcode said without the ids and the address it says it with.
func withoutNames(said string, p Phone, team ios.Team) string {
	said = strings.NewReplacer(p.UDID, p.Called(), team.ID, team.Name, PhoneID(team.ID), "the helper app").Replace(said)
	return WithoutIDs(said)
}

// WithoutIDs is what a tool of Apple's said without an iPhone's id and an account's address.
func WithoutIDs(said string) string {
	return aPhonesID.ReplaceAllString(anAddress.ReplaceAllString(said, "your Apple account"), "an iPhone")
}
