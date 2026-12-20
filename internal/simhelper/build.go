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
)

// ── BUILT ONCE FOR EACH XCODE AND EACH VERSION OF THE AGENT ──────────────────────────────────────────────────────────
//
// A built helper is kept as <folder>/<Xcode's build>-<the agent's version>-<a sum>/. The sum is over the source and the way
// it is built, so a development agent, whose version never changes, builds again when either does. A build happens in a
// folder beside it and is renamed into place, so a helper that is there is whole.

const (
	project = "WebDriverAgent.xcodeproj"
	scheme  = "WebDriverAgentRunner"
	appName = "WebDriverAgentRunner-Runner.app"
	// keptUnused is how long a built helper nobody started stays: another version of the agent may be using it.
	keptUnused = 30 * 24 * time.Hour
)

// xcode is the Xcode of this Mac.
type xcode struct {
	developer string // its Contents/Developer folder
	build     string // "27B52": changes with every Xcode
	lowestIOS string // the lowest iOS version its simulator SDK builds for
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
	home, err := h.home(xcode)
	return err == nil && whole(home), err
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
	home, err := h.home(x)
	if err != nil {
		return "", x, err
	}
	app = filepath.Join(home, appName)
	if whole(home) {
		now := time.Now()
		_ = os.Chtimes(home, now, now) // used today: keptUnused counts from here
		return app, x, nil
	}
	h.one.Lock()
	defer h.one.Unlock()
	if err := private.Folder(h.folder); err != nil {
		return "", x, err
	}
	unlock, err := h.alone(ctx)
	if err != nil {
		return "", x, err
	}
	defer unlock()
	if whole(home) { // somebody else built it while this one waited
		return app, x, nil
	}
	err = h.buildInto(ctx, x, home)
	h.keepFailure(err)
	return app, x, err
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

func (h *Helper) buildInto(ctx context.Context, x xcode, home string) error {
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
	said, err := h.on.run(ctx, x.environment(), "/usr/bin/xcodebuild", append([]string{
		"-project", filepath.Join(source, project), "-derivedDataPath", products}, recipe(x, h.on.arch)...)...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return &BuildFailed{Reason: complaint(said, err)}
	}
	made := filepath.Join(products, "Build", "Products", "Debug-iphonesimulator", appName)
	if id := bundleIDOf(made); id != BundleID {
		return &BuildFailed{Reason: "Xcode said it was done, and the app it made is not the helper"}
	}
	ready := filepath.Join(work, "ready")
	if err := os.Mkdir(ready, 0o700); err != nil {
		return err
	}
	if err := os.Rename(made, filepath.Join(ready, appName)); err != nil {
		return err
	}
	return os.Rename(ready, home)
}

// recipe is how the helper is built: for a simulator and this Mac's own processor, signed by nobody, and with no option that
// lets Xcode talk to Apple.
func recipe(x xcode, arch string) []string {
	return []string{"build-for-testing", "-quiet", "-scheme", scheme, "-destination", "generic/platform=iOS Simulator",
		"CODE_SIGNING_ALLOWED=NO", "IPHONEOS_DEPLOYMENT_TARGET=" + x.lowestIOS, "ARCHS=" + arch,
		"RUN_CLANG_STATIC_ANALYZER=NO", "COMPILER_INDEX_STORE_ENABLE=NO"}
}

var notInAName = regexp.MustCompile(`[^A-Za-z0-9.]+`)

// home is the folder this Xcode's and this agent's helper is kept in.
func (h *Helper) home(x xcode) (string, error) {
	sum := sha256.New()
	_, _ = sum.Write([]byte(strings.Join(recipe(x, h.on.arch), "\x00")))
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
	return filepath.Join(h.folder, name(x.build)+"-"+name(h.version)+"-"+hex.EncodeToString(sum.Sum(nil))[:12]), err
}

func whole(home string) bool { return bundleIDOf(filepath.Join(home, appName)) == BundleID }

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

var xcodeError = regexp.MustCompile(`(?m)(?:^|\s)error: (.+)$`)

// complaint is the first error Xcode printed, or how it ended.
func complaint(said []byte, err error) string {
	if found := xcodeError.FindSubmatch(said); found != nil {
		return strings.TrimSpace(string(found[1]))
	}
	return err.Error()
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
		var sdk struct {
			Targets map[string]struct {
				Lowest string `plist:"MinimumDeploymentTarget"`
			} `plist:"SupportedTargets"`
		}
		if readPlist(filepath.Join(developer, "..", "version.plist"), &version) != nil ||
			readPlist(filepath.Join(x.simulatorPlatform(), "Developer", "SDKs", "iPhoneSimulator.sdk", "SDKSettings.plist"), &sdk) != nil {
			continue
		}
		x.build, x.lowestIOS = version.Build, sdk.Targets["iphonesimulator"].Lowest
		if x.build != "" && x.lowestIOS != "" {
			return x, nil
		}
	}
	return xcode{}, ErrNoXcode
}
