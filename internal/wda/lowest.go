package wda

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"
)

// ── A PROJECT OLDER THAN XCODE ───────────────────────────────────────────────────────────────────────────────
//
// Every Xcode drops the oldest iOS versions, and Appium's WebDriverAgent project asks for one that Xcode 27.2 no longer
// builds for, so the build fails before it compiles a line. The lowest version an Xcode builds for is in its own SDK, so
// it is read there, and no version is written here.

// LowestIOS is the lowest iOS version one of Xcode's SDKs builds for, as the SDK itself says it; "" when it cannot be read.
// sdk is the SDK's folder; target is "iphoneos" or "iphonesimulator".
func LowestIOS(sdk, target string) string {
	var settings struct {
		Targets map[string]struct {
			Lowest string `plist:"MinimumDeploymentTarget"`
		} `plist:"SupportedTargets"`
	}
	data, err := os.ReadFile(filepath.Join(sdk, "SDKSettings.plist"))
	if err != nil {
		return ""
	}
	if _, err := plist.Unmarshal(data, &settings); err != nil {
		return ""
	}
	return settings.Targets[target].Lowest
}

// MadeForIOS is the iOS version one of Xcode's SDKs is of, "27.2", as the SDK itself says it; "" when it cannot be read.
func MadeForIOS(sdk string) string {
	var settings struct {
		Version string `plist:"Version"`
	}
	data, err := os.ReadFile(filepath.Join(sdk, "SDKSettings.plist"))
	if err != nil {
		return ""
	}
	if _, err := plist.Unmarshal(data, &settings); err != nil || version(settings.Version) == nil {
		return ""
	}
	return settings.Version
}

// askXcodeWithin bounds the question where the SDK for iPhones is. The first one after an Xcode update takes seconds.
const askXcodeWithin = 20 * time.Second

var asksForIOS = regexp.MustCompile(`\bIPHONEOS_DEPLOYMENT_TARGET\s*=\s*([^;\n]*);`)

// DeploymentTarget is the iOS version to build project for when it asks for one older than this Mac's Xcode has: the lowest
// that Xcode builds for. It is "" when the project is to be built as it is: it asks for nothing older, or one of the two
// values cannot be read.
//
// A setting on xcodebuild's command line covers every target, so when only some of the project's are too old it is the
// project's own highest: what the project asks for is never lowered.
func DeploymentTarget(ctx context.Context, project string, run Runner) string {
	source, err := os.ReadFile(filepath.Join(project, "project.pbxproj"))
	if err != nil {
		return ""
	}
	highest, all := "", []string{}
	for _, found := range asksForIOS.FindAllSubmatch(source, -1) {
		asked := strings.Trim(strings.TrimSpace(string(found[1])), `"`)
		if version(asked) == nil {
			return ""
		}
		if highest == "" || slices.Compare(version(asked), version(highest)) > 0 {
			highest = asked
		}
		all = append(all, asked)
	}
	if highest == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, askXcodeWithin)
	defer cancel()
	// xcrun answers for the Xcode that xcodebuild runs from, also when DEVELOPER_DIR names it.
	said, code, err := run(ctx, "xcrun", "--sdk", "iphoneos", "--show-sdk-path")
	if err != nil || code != 0 {
		return ""
	}
	lowest := ""
	for line := range strings.Lines(said) {
		if sdk := strings.TrimSpace(line); filepath.IsAbs(sdk) {
			lowest = LowestIOS(sdk, "iphoneos")
		}
	}
	least := version(lowest)
	switch {
	case least == nil || !slices.ContainsFunc(all, func(v string) bool { return slices.Compare(version(v), least) < 0 }):
		return ""
	case slices.Compare(version(highest), least) > 0:
		return highest
	}
	return lowest
}

// version is "15.0" as numbers that compare, without the zeros it ends in; nil when it is not a version.
func version(text string) []int {
	var parts []int
	for part := range strings.SplitSeq(text, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil
		}
		parts = append(parts, n)
	}
	for len(parts) > 1 && parts[len(parts)-1] == 0 {
		parts = parts[:len(parts)-1]
	}
	return parts
}
