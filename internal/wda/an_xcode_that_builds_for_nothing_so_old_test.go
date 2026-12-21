package wda_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// setup-ios failed in three seconds with an Xcode that builds for nothing older than iOS 15: Appium's WebDriverAgent project asks
// for 13. The plan now carries the lowest version this Mac's own Xcode names, read from its iPhone SDK, and never lowers what the
// project asks for.

// projectAsking is a WebDriverAgent.xcodeproj whose settings ask for these iOS versions, as Xcode writes them.
func projectAsking(t *testing.T, versions ...string) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "WebDriverAgent.xcodeproj")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	text := "// !$*UTF8*$!\n{\n"
	for _, v := range versions {
		text += "\t\t\tbuildSettings = {\n\t\t\t\tIPHONEOS_DEPLOYMENT_TARGET = " + v + ";\n\t\t\t\tTVOS_DEPLOYMENT_TARGET = 99.0;\n\t\t\t};\n"
	}
	if err := os.WriteFile(filepath.Join(project, "project.pbxproj"), []byte(text+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return project
}

// sdkFrom is an iPhone SDK whose own settings name lowest ("" = it names none).
func sdkFrom(t *testing.T, lowest string) string {
	t.Helper()
	sdk := t.TempDir()
	named := ""
	if lowest != "" {
		named = "<key>MinimumDeploymentTarget</key><string>" + lowest + "</string>"
	}
	text := `<plist version="1.0"><dict><key>SupportedTargets</key><dict>` +
		`<key>iphoneos</key><dict>` + named + `</dict>` +
		`<key>other</key><dict><key>MinimumDeploymentTarget</key><string>1.0</string></dict></dict></dict></plist>`
	if err := os.WriteFile(filepath.Join(sdk, "SDKSettings.plist"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return sdk
}

func TestTheBuildAsksForTheLowestVersionThisXcodeHasAndNeverLowersTheProjects(t *testing.T) {
	for _, c := range []struct {
		name    string
		project []string
		lowest  string
		want    string
	}{
		{"the project asks for less than Xcode has", []string{"13.0", "13.0"}, "15.0", "15.0"},
		{"another Xcode, another value", []string{"13.0"}, "16.4", "16.4"},
		{"versions are numbers, not text", []string{"9.0"}, "15.0", "15.0"},
		{"the project asks for more", []string{"17.0"}, "15.0", ""},
		{"the project asks for the same", []string{"15.0"}, "15", ""},
		{"one target asks for more than Xcode's lowest and one for less", []string{"13.0", "17.2"}, "15.0", "17.2"},
		{"the project names a setting, not a version", []string{"13.0", `"$(SOMETHING)"`}, "15.0", ""},
		{"the project asks for nothing", nil, "15.0", ""},
		{"the SDK names no lowest version", []string{"13.0"}, "", ""},
		{"the SDK's lowest is not a version", []string{"13.0"}, "new", ""},
	} {
		sdk := sdkFrom(t, c.lowest)
		run := func(_ context.Context, name string, args ...string) (string, int, error) {
			if got := name + " " + strings.Join(args, " "); got != "xcrun --sdk iphoneos --show-sdk-path" {
				t.Errorf("asked %q", got)
			}
			return "a remark of xcrun's\n" + sdk + "\n", 0, nil
		}
		if got := wda.DeploymentTarget(context.Background(), projectAsking(t, c.project...), run); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAValueThatCannotBeReadLeavesTheBuildAsItWas(t *testing.T) {
	project := projectAsking(t, "13.0")
	for name, run := range map[string]wda.Runner{
		"no Xcode": func(context.Context, string, ...string) (string, int, error) {
			return "xcrun: error: SDK \"iphoneos\" cannot be located\n", 1, errors.New("exit status 1")
		},
		"no such folder": func(context.Context, string, ...string) (string, int, error) {
			return filepath.Join(project, "nowhere") + "\n", 0, nil
		},
		"nothing said": func(context.Context, string, ...string) (string, int, error) { return "", 0, nil },
	} {
		if got := wda.DeploymentTarget(context.Background(), project, run); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	asked := false
	got := wda.DeploymentTarget(context.Background(), filepath.Join(project, "nowhere.xcodeproj"), func(context.Context, string, ...string) (string, int, error) {
		asked = true
		return "", 0, nil
	})
	if got != "" || asked {
		t.Errorf("no project: %q, Xcode asked: %v", got, asked)
	}
}

func TestThePlanSaysTheVersionItBuildsForInFullAndOnlyWhenItSetsOne(t *testing.T) {
	plan := wda.Plan{ProjectPath: "/a/WebDriverAgent.xcodeproj", UDID: "U", TeamID: "T", BundleID: "com.example.W", SigningID: "Apple Development", DerivedDataPath: "/d"}
	_, before := plan.Command()
	if said := plan.Describe(); strings.Contains(strings.Join(before, " ")+said, "DEPLOYMENT_TARGET") || strings.Contains(said, "iOS  ") {
		t.Errorf("no version is set and the plan names one:\n%s", said)
	}
	plan.BuiltForIOS = "15.0"
	_, after := plan.Command()
	if len(after) != len(before)+1 || after[len(after)-1] != "IPHONEOS_DEPLOYMENT_TARGET=15.0" {
		t.Errorf("the command: %v", after)
	}
	said := plan.Describe()
	if !strings.Contains(said, "  iOS       15.0 and later") || !strings.Contains(said, "CODE_SIGN_IDENTITY=Apple Development' IPHONEOS_DEPLOYMENT_TARGET=15.0") {
		t.Errorf("the plan does not say it:\n%s", said)
	}
}
