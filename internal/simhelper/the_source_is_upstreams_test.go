package simhelper

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// ── THE SOURCE IS UPSTREAM'S, CLEAN ──────────────────────────────────────────────────────────────────────────────────
//
// A copy of WebDriverAgent on somebody's Mac holds their own signing team and bundle id sooner or later: Xcode writes both
// into the project. This repository is public, so its copy comes from upstream's tag and is held to it here:
//   - every file is named in upstream.tsv with its git blob id at that tag, and is that file, or one CHANGES.md describes;
//   - what changed in a source file is exactly changes.patch: taken back, the file is upstream's again;
//   - no team, no profile, no signing identity, no bundle id but ours, nothing built;
//   - no file the build does not need.

// changesNote is the one file that is ours: the note of what changed.
const changesNote = "CHANGES.md"

// neededByName are the files the build or a licence needs, besides the sources the project lists and what they include.
var neededByName = []string{
	changesNote, "LICENSE", "WebDriverAgentLib/Vendor/CocoaHTTPServer/LICENSE", "WebDriverAgentLib/Vendor/RoutingHTTPServer/LICENSE",
	"WebDriverAgent.xcodeproj/project.pbxproj", "WebDriverAgent.xcodeproj/xcshareddata/xcschemes/WebDriverAgentRunner.xcscheme",
	"Configurations/IOSSettings.xcconfig", "WebDriverAgentLib/Info.plist", "WebDriverAgentRunner/Info.plist",
}

var ourBundleIDs = []string{"com.nthcase.agent.helper", "com.nthcase.agent.helper.lib"}

type upstreamFile struct{ blob, state string }

func upstream(t *testing.T) map[string]upstreamFile {
	t.Helper()
	data, err := os.ReadFile("upstream.tsv")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]upstreamFile{}
	for line := range strings.Lines(string(data)) {
		if fields := strings.Split(strings.TrimSpace(line), "\t"); len(fields) == 3 {
			files[fields[2]] = upstreamFile{fields[0], fields[1]}
		}
	}
	if len(files) < 250 {
		t.Fatalf("instrument guard: upstream.tsv names %d files", len(files))
	}
	return files
}

// blobID is a file's id in git, which anybody can compare with upstream's tag: git ls-tree -r v13.2.0.
func blobID(data []byte) string {
	sum := sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(data)), data...))
	return hex.EncodeToString(sum[:])
}

var signingWords = regexp.MustCompile(`DEVELOPMENT_TEAM|DevelopmentTeam|PROVISIONING_PROFILE|ProvisioningStyle|CODE_SIGN_IDENTITY|CODE_SIGN_STYLE|CODE_SIGN_ENTITLEMENTS`)

var (
	bundleIDLine = regexp.MustCompile(`(?:PRODUCT_BUNDLE_IDENTIFIER|BUNDLE_ID)\S*\s*=\s*"?([^";]+)"?`)
	bundleIDKey  = regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]*)</string>`)
	included     = regexp.MustCompile(`(?m)^\s*#\s*(?:import|include)\s+[<"]([^>"]+)[>"]`)
	built        = regexp.MustCompile(`(?i)\.(app|xctest|framework|a|o|dylib|xctestrun|ipa|zip|mobileprovision|provisionprofile|p12|cer|pem|entitlements)$`)
)

// problemsIn is every way tree is not the clean source.
func problemsIn(t *testing.T, tree fs.FS, known map[string]upstreamFile) []string {
	t.Helper()
	var problems []string
	say := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	texts := map[string]string{}
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if built.MatchString(name) {
			say("%s: something built, or something to sign with", name)
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(tree, name)
		if err != nil {
			return err
		}
		texts[name] = string(data)
		if slices.Contains(data, 0) {
			say("%s: not a text", name)
		}
		if found := signingWords.Find(data); found != nil {
			say("%s: says %s", name, found)
		}
		shapes := []*regexp.Regexp{bundleIDLine, bundleIDKey}
		if ext := path.Ext(name); ext == ".m" || ext == ".h" {
			shapes = nil // code names other apps and settings; an app's own id is given in the project, a setting file or a plist
		}
		for _, shape := range shapes {
			for _, id := range shape.FindAllStringSubmatch(string(data), -1) {
				if id[1] != "$(PRODUCT_BUNDLE_IDENTIFIER)" && !slices.Contains(ourBundleIDs, id[1]) {
					say("%s: the bundle id %s is not ours", name, id[1])
				}
			}
		}
		from, isUpstreams := known[name]
		switch {
		case name == changesNote:
		case !isUpstreams:
			say("%s: not one of upstream's files", name)
		case from.state == "same" && blobID(data) != from.blob:
			say("%s: differs from upstream's, and CHANGES.md does not say so", name)
		case from.state != "same" && blobID(data) == from.blob:
			say("%s: is upstream's, and upstream.tsv says it changed", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range known {
		if _, there := texts[name]; !there {
			say("%s: missing", name)
		}
	}

	// What the build needs: each source the project compiles, and every header one of them includes, at any depth.
	listed := texts["WebDriverAgent.xcodeproj/project.pbxproj"]
	headers, needed, next := map[string][]string{}, map[string]bool{}, []string{}
	for name := range texts {
		switch path.Ext(name) {
		case ".h":
			headers[path.Base(name)] = append(headers[path.Base(name)], name)
		case ".m":
			if strings.Contains(listed, "/* "+path.Base(name)+" in Sources */") {
				next = append(next, name)
			}
		}
	}
	for _, name := range neededByName {
		needed[name] = true
	}
	for len(next) > 0 {
		name := next[len(next)-1]
		next = next[:len(next)-1]
		if needed[name] {
			continue
		}
		needed[name] = true
		for _, one := range included.FindAllStringSubmatch(texts[name], -1) {
			next = append(next, headers[path.Base(one[1])]...)
		}
	}
	for name := range texts {
		if !needed[name] {
			say("%s: the build does not need it", name)
		}
	}
	slices.Sort(problems)
	return problems
}

func TestTheSourceIsCleanAndUpstreams(t *testing.T) {
	if problems := problemsIn(t, os.DirFS("WebDriverAgent"), upstream(t)); len(problems) > 0 {
		t.Fatalf("WebDriverAgent/ is not upstream's clean source:\n  %s", strings.Join(problems, "\n  "))
	}
	for name, file := range upstream(t) {
		if file.state != "same" && !slices.Contains([]string{"WebDriverAgentLib/Routing/FBWebServer.m", "WebDriverAgentLib/Utilities/FBXPath.m",
			"WebDriverAgent.xcodeproj/project.pbxproj", "WebDriverAgent.xcodeproj/xcshareddata/xcschemes/WebDriverAgentRunner.xcscheme"}, name) {
			t.Errorf("%s is marked as changed: say what changed in CHANGES.md and in changes.patch, and name it here", name)
		}
	}
}

// THE GUARD SEES WHAT IT IS FOR: each of these, planted in a copy, is found.
func TestTheGuardFindsWhatDoesNotBelong(t *testing.T) {
	const projectFile = "WebDriverAgent.xcodeproj/project.pbxproj"
	for _, c := range []struct{ name, add, says string }{
		{projectFile, "\n\t\t\t\tDEVELOPMENT_TEAM = ABCDE12345;\n", "says DEVELOPMENT_TEAM"},
		{projectFile, "\n\t\t\t\tDEVELOPMENT_TEAM = \"\";\n", "says DEVELOPMENT_TEAM"},
		{projectFile, "\n\t\t\t\t\"PROVISIONING_PROFILE_SPECIFIER[sdk=iphoneos*]\" = x;\n", "says PROVISIONING_PROFILE"},
		{projectFile, "\n\t\t\t\tPRODUCT_BUNDLE_IDENTIFIER = com.example.ada.WebDriverAgentRunner;\n", "is not ours"},
		{projectFile, "\n\t\t\t\t\"PRODUCT_BUNDLE_IDENTIFIER[sdk=iphoneos*]\" = \"com.example.ada\";\n", "is not ours"},
		{"WebDriverAgentLib/FBAlert.m", "\n", "differs from upstream's"},
		{"WebDriverAgentRunner/ada.mobileprovision", "x", "something to sign with"},
		{"WebDriverAgentRunner/Extra.m", "x", "the build does not need it"},
		{"PrivateHeaders/XCTest/Extra.h", "x", "the build does not need it"},
		{"README.md", "x", "not one of upstream's files"},
		{"WebDriverAgentLib/FBAlert.h", "", "missing"},
	} {
		tree := fstest.MapFS{}
		err := fs.WalkDir(os.DirFS("WebDriverAgent"), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(filepath.Join("WebDriverAgent", filepath.FromSlash(name)))
			tree[name] = &fstest.MapFile{Data: data}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		switch was, there := tree[c.name]; {
		case c.add == "":
			delete(tree, c.name)
		case there:
			tree[c.name] = &fstest.MapFile{Data: append(slices.Clone(was.Data), c.add...)}
		default:
			tree[c.name] = &fstest.MapFile{Data: []byte(c.add)}
		}
		found := strings.Join(problemsIn(t, tree, upstream(t)), "\n")
		if !strings.Contains(found, c.name+": ") || !strings.Contains(found, c.says) {
			t.Errorf("%s with %q was not found (%s); got:\n%s", c.name, strings.TrimSpace(c.add), c.says, found)
		}
	}
}

// THE PATCH IS ALL THAT CHANGED in the files it names: taken back with git, each is upstream's again, byte for byte.
func TestThePatchIsAllThatChanged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on this computer, so the patch was not taken back")
	}
	patch, err := filepath.Abs("changes.patch")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(patch)
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	var named []string
	for _, m := range regexp.MustCompile(`(?m)^\+\+\+ b/(.+)$`).FindAllStringSubmatch(string(text), -1) {
		named = append(named, m[1])
		data, err := os.ReadFile(filepath.Join("WebDriverAgent", filepath.FromSlash(m[1])))
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(work, filepath.FromSlash(m[1]))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if len(named) != 3 {
		t.Fatalf("the patch names %v; it is for the web server, the scheme and the field that has the focus", named)
	}
	apply := exec.Command("git", "-c", "core.autocrlf=false", "apply", "--reverse", patch)
	apply.Dir = work
	apply.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(work))
	if said, err := apply.CombinedOutput(); err != nil {
		t.Fatalf("the patch does not come off: %v\n%s", err, said)
	}
	for _, name := range named {
		data, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if blobID(data) != upstream(t)[name].blob {
			t.Errorf("%s without the patch is not upstream's file: something else changed", name)
		}
	}
}

// WHAT THE PATCH IS FOR, read in the source that is built.
func TestTheServerIsClosedInTheSource(t *testing.T) {
	data, err := os.ReadFile("WebDriverAgent/WebDriverAgentLib/Routing/FBWebServer.m")
	if err != nil {
		t.Fatal(err)
	}
	server := string(data)
	for _, must := range []string{`*bindingIP = @"127.0.0.1";`, `@"NTH_AGENT_KEY_SHA256"`, `key.length == 0 ||`, `@"` + keyHeader + `"`, `0.3 * NSEC_PER_SEC`} {
		if !strings.Contains(server, must) {
			t.Errorf("FBWebServer.m does not say %s", must)
		}
	}
	for _, never := range []string{`[self initScreenshotsBroadcaster]`, `Access-Control-Allow`} {
		if strings.Contains(server, never) {
			t.Errorf("FBWebServer.m says %s", never)
		}
	}
}

// The field the keyboard types into is told, on iOS, and nothing is told of any other element.
func TestTheFocusedFieldIsToldInTheSource(t *testing.T) {
	data, err := os.ReadFile("WebDriverAgent/WebDriverAgentLib/Utilities/FBXPath.m")
	if err != nil {
		t.Fatal(err)
	}
	for _, must := range []string{`@interface FBKeyboardFocusAttribute`, `FBKeyboardFocusAttribute.class,`, `return @"focused";`, `.hasKeyboardFocus ? @"true" : nil;`} {
		if !strings.Contains(string(data), must) {
			t.Errorf("FBXPath.m does not say %s", must)
		}
	}
}
