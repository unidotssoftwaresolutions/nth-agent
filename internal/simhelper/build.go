package simhelper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"howett.net/plist"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── BUILT ONCE FOR EACH XCODE AND EACH VERSION OF THE AGENT ──────────────────────────────────────────────────────────
//
// A built helper is kept as <folder>/<Xcode's build>-<the agent's version>-<a sum>/. The sum is over the source and the way
// it is built, so a development agent, whose version never changes, builds again when either does. A build happens in a
// folder beside it and is renamed into place, so a helper that is there is whole.

const (
	project = "WebDriverAgent.xcodeproj"
	scheme  = "WebDriverAgentRunner"
	appName = IconName + ".app"
	// keptUnused is how long a built helper nobody started stays: another version of the agent may be using it.
	keptUnused = 30 * 24 * time.Hour
)

// xcode is the Xcode of this Mac.
type xcode struct {
	developer string // its Contents/Developer folder
	build     string // "27B52": changes with every Xcode
	lowestIOS string // the lowest iOS version its simulator SDK builds for
}

// lowestOnPhone is the lowest iOS version its SDK for iPhones builds for, "" when it has none.
func (x xcode) lowestOnPhone() string { return wda.LowestIOS(x.sdkForPhones(), "iphoneos") }

// madeForIOS is the iOS version this Xcode came with, "" when it cannot be read.
func (x xcode) madeForIOS() string { return wda.MadeForIOS(x.sdkForPhones()) }

func (x xcode) sdkForPhones() string {
	return filepath.Join(x.developer, "Platforms", "iPhoneOS.platform", "Developer", "SDKs", "iPhoneOS.sdk")
}

func (x xcode) simulatorPlatform() string {
	return filepath.Join(x.developer, "Platforms", "iPhoneSimulator.platform")
}

// environment is all a tool of Xcode's is given: this Xcode, and who runs it. The person's own variables stay out, because
// some change a build (XCODE_XCCONFIG_FILE can name a signing team) and SIMCTL_CHILD_ ones would reach the helper.
func (x xcode) environment() []string {
	env := []string{"DEVELOPER_DIR=" + x.developer, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8"}
	for _, name := range []string{"HOME", "USER", "LOGNAME", "TMPDIR"} {
		if value := os.Getenv(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// Built says whether the helper is ready to start, so the next Start builds nothing.
func (h *Helper) Built(ctx context.Context) (bool, error) {
	if h.on.goos != "darwin" {
		return false, ErrNeedsAMac
	}
	xcode, err := h.on.xcode(ctx)
	if err != nil {
		return false, err
	}
	home, err := h.home(xcode, "", recipe(xcode, h.on.arch))
	return err == nil && whole(home, BundleID), err
}

// Build makes the helper if it is not there. It takes no simulator, and may take a minute.
func (h *Helper) Build(ctx context.Context) error {
	_, _, err := h.build(ctx)
	return err
}

func (h *Helper) build(ctx context.Context) (app string, x xcode, err error) {
	if h.on.goos != "darwin" {
		return "", x, ErrNeedsAMac
	}
	if x, err = h.on.xcode(ctx); err != nil {
		return "", x, err
	}
	home, err := h.home(x, "", recipe(x, h.on.arch))
	if err != nil {
		return "", x, err
	}
	app = filepath.Join(home, appName)
	if whole(home, BundleID) {
		used(home)
		return app, x, nil
	}
	release, err := h.toBuild(ctx)
	if err != nil {
		return "", x, err
	}
	defer release()
	if whole(home, BundleID) { // somebody else built it while this one waited
		return app, x, nil
	}
	err = h.buildInto(ctx, build{home: home, id: BundleID, recipe: recipe(x, h.on.arch), products: "Debug-iphonesimulator",
		run: func(ctx context.Context, args ...string) ([]byte, error) {
			return h.on.run(ctx, x.environment(), "/usr/bin/xcodebuild", args...)
		}})
	h.keepFailure(err)
	return app, x, err
}

// used says that a built helper was used today: keptUnused counts from here.
func used(home string) {
	now := time.Now()
	_ = os.Chtimes(home, now, now)
}

// toBuild waits until nobody else of this account builds, in this process or in another.
func (h *Helper) toBuild(ctx context.Context) (release func(), err error) {
	h.one.Lock()
	if err = private.Folder(h.folder); err == nil {
		var unlock func()
		if unlock, err = h.alone(ctx); err == nil {
			return func() { unlock(); h.one.Unlock() }, nil
		}
	}
	h.one.Unlock()
	return nil, err
}

// alone waits for the lock every agent of this account builds under.
func (h *Helper) alone(ctx context.Context) (unlock func(), err error) {
	for {
		unlock, err := private.LockFile(filepath.Join(h.folder, "lock"))
		if !errors.Is(err, private.ErrLocked) {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

const underWay = "building-"

// build is one build of the helper: how, for what, and where it is kept.
type build struct {
	home     string // the folder it is kept in, in place of one that was there
	id       string // the bundle id the app must come out with
	recipe   []string
	products string // Xcode's name for the folder it puts the app in
	udid     string // the iPhone it is for, "" for a simulator
	run      func(ctx context.Context, args ...string) ([]byte, error)
}

func (h *Helper) buildInto(ctx context.Context, b build) error {
	h.clearOut()
	work, err := os.MkdirTemp(h.folder, underWay)
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, "source")
	if err := os.CopyFS(source, h.on.source); err != nil {
		return err
	}
	products := filepath.Join(work, "derived")
	said, err := b.run(ctx, append([]string{"-project", filepath.Join(source, project), "-derivedDataPath", products}, b.recipe...)...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return &BuildFailed{Reason: complaint(said, b.udid, err)}
	}
	made := filepath.Join(products, "Build", "Products", b.products, appName)
	if id := bundleIDOf(made); id != b.id {
		return &BuildFailed{Reason: "Xcode said it was done, and the app it made is not the helper"}
	}
	ready := filepath.Join(work, "ready")
	if err := os.Mkdir(ready, 0o700); err != nil {
		return err
	}
	if err := os.Rename(made, filepath.Join(ready, appName)); err != nil {
		return err
	}
	if err := os.RemoveAll(b.home); err != nil { // one that is good no more
		return err
	}
	return os.Rename(ready, b.home)
}

// recipe is how the helper is built: for a simulator and this Mac's own processor, signed by nobody, and with no option that
// lets Xcode talk to Apple.
func recipe(x xcode, arch string) []string {
	return []string{"build-for-testing", "-quiet", "-scheme", scheme, "-destination", "generic/platform=iOS Simulator",
		"CODE_SIGNING_ALLOWED=NO", "IPHONEOS_DEPLOYMENT_TARGET=" + x.lowestIOS, "ARCHS=" + arch,
		"RUN_CLANG_STATIC_ANALYZER=NO", "COMPILER_INDEX_STORE_ENABLE=NO"}
}

var notInAName = regexp.MustCompile(`[^A-Za-z0-9.]+`)

// home is the folder this Xcode's and this agent's helper is kept in, built by this recipe. kind begins its name.
func (h *Helper) home(x xcode, kind string, recipe []string) (string, error) {
	sum := sha256.New()
	_, _ = sum.Write([]byte(strings.Join(recipe, "\x00")))
	err := fs.WalkDir(h.on.source, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := fs.ReadFile(h.on.source, path)
		file := sha256.Sum256(data)
		_, _ = sum.Write([]byte("\x00" + path + "\x00"))
		_, _ = sum.Write(file[:])
		return err
	})
	name := func(s string) string { return notInAName.ReplaceAllString(s, "_") }
	return filepath.Join(h.folder, kind+name(x.build)+"-"+name(h.version)+"-"+hex.EncodeToString(sum.Sum(nil))[:12]), err
}

func whole(home, id string) bool { return bundleIDOf(filepath.Join(home, appName)) == id }

func bundleIDOf(app string) string {
	var info struct {
		ID string `plist:"CFBundleIdentifier"`
	}
	if readPlist(filepath.Join(app, "Info.plist"), &info) != nil {
		return ""
	}
	return info.ID
}

func readPlist(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	_, err = plist.Unmarshal(data, into)
	return err
}

// clearOut removes builds that never finished, and helpers nobody started for keptUnused. The lock is held, so no build is
// under way.
func (h *Helper) clearOut() {
	entries, _ := os.ReadDir(h.folder)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !entry.IsDir() {
			continue
		}
		if strings.HasPrefix(entry.Name(), underWay) || time.Since(info.ModTime()) > keptUnused {
			_ = os.RemoveAll(filepath.Join(h.folder, entry.Name()))
		}
	}
}

var (
	xcodeError = regexp.MustCompile(`(?m)(?:^|\s)error: (.+)$`)
	// notADestination is a device Xcode lists as one it cannot build for, and why: "{ platform:iOS, id:…, name:…, error:iOS 27.2 is not installed. … }"
	notADestination = regexp.MustCompile(`(?m)^\s*\{(.*?)\berror:(.+?)\s*\}\s*$`)
	notInstalled    = regexp.MustCompile(`^(iOS [0-9][0-9.]*) is not installed\b`)
)

// complaint is the first error Xcode printed, or how it ended. When it found no device to build for, that error is only a heading: the reason stands
// in the list below it, beside the device. udid is the iPhone the build was for, and its reason counts. Without it only a missing iOS does, which is
// the same for all.
func complaint(said []byte, udid string, err error) string {
	found := xcodeError.FindSubmatch(said)
	if found == nil {
		return err.Error()
	}
	first := strings.TrimSpace(string(found[1]))
	if !strings.HasPrefix(first, "Unable to find a ") {
		return first
	}
	missing := ""
	for _, one := range notADestination.FindAllSubmatch(said, -1) {
		why := strings.TrimSpace(string(one[2]))
		if udid != "" && strings.Contains(string(one[1]), udid) {
			return why
		}
		if missing == "" && notInstalled.MatchString(why) {
			missing = why
		}
	}
	if missing != "" {
		return missing
	}
	return first
}

// findXcode is this Mac's Xcode: the selected one, or the one in Applications when only Apple's command line tools are
// selected. The agent points its own calls at it, so nobody has to select it.
func findXcode(selected string, installed []string) (xcode, error) {
	for _, developer := range append([]string{selected}, installed...) {
		if developer == "" {
			continue
		}
		x := xcode{developer: developer}
		var version struct {
			Build string `plist:"ProductBuildVersion"`
		}
		if readPlist(filepath.Join(developer, "..", "version.plist"), &version) != nil {
			continue
		}
		x.build = version.Build
		x.lowestIOS = wda.LowestIOS(filepath.Join(x.simulatorPlatform(), "Developer", "SDKs", "iPhoneSimulator.sdk"), "iphonesimulator")
		if x.build != "" && x.lowestIOS != "" {
			return x, nil
		}
	}
	return xcode{}, ErrNoXcode
}
