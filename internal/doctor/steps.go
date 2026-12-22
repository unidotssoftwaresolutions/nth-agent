package doctor

import (
	"net/url"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// ── WHAT TO DO, IN THE ORDER TO DO IT (AN_AGENT_ANYONE_CAN_SET_UP) ───────────────────────────────────────────────────
//
// The checks say what is true, one fact each, and a person with a new computer met nine of them in no order: Appium before
// the Node.js it runs on, its driver before Appium, adb and the SDK and Java apart though one install brings all three.
// The steps are the same facts as work: merged where one action settles several checks, in the order each one needs the one
// before, each a title, one sentence of why, and the commands of THIS system, whole, to copy.
//
// EVERY CHECK THAT STOPS A RUN IS IN A STEP: one no step here knows gets its own, in its own words (see the end of
// stepsFor), so a new check is never silently missing from the list.

// Step is one thing to do.
type Step struct {
	Title string `json:"title"`
	Why   string `json:"why,omitempty"`
	// Commands are typed one after the other, each whole.
	Commands []string `json:"commands,omitempty"`
	// Note is what no command here can do: a page to open, a switch on the phone.
	Note string `json:"note,omitempty"`
	// Ways is said in place of one command when what to do depends on something only a person can find out — whose program
	// it is. In order: the first costs nobody anything, and the last says what it costs.
	Ways []Way `json:"ways,omitempty"`
	// Checks are the checks this step settles, by name.
	Checks []string `json:"checks,omitempty"`
	// Platform is whose step it is, "" for both.
	Platform inventory.Platform `json:"platform,omitempty"`
}

// Way is one line of a step's Ways, and the command for it when there is one.
type Way struct {
	Says    string `json:"says"`
	Command string `json:"command,omitempty"`
}

func (s Step) about(p inventory.Platform) bool { return s.Platform == "" || s.Platform == p }

// stepper builds the list: each step takes the checks it settles, and what is left over gets a step of its own.
type stepper struct {
	env     Env
	checks  []Check
	settled map[string]bool
	steps   []Step
}

// stops is the check of that name when it stops a run here.
func (b *stepper) stops(name string) (Check, bool) {
	for _, c := range b.checks {
		if c.Name == name && c.Blocks() {
			return c, true
		}
	}
	return Check{}, false
}

func (b *stepper) missing(name string) bool { _, stops := b.stops(name); return stops }

func (b *stepper) add(s Step) {
	for _, name := range s.Checks {
		b.settled[name] = true
	}
	b.steps = append(b.steps, s)
}

func (b *stepper) has(program string) bool {
	if b.env.LookPath == nil {
		return false
	}
	_, err := b.env.LookPath(program)
	return err == nil
}

func stepsFor(env Env, checks []Check, outcomes []inventory.Outcome) []Step {
	b := &stepper{env: env, checks: checks, settled: map[string]bool{}}
	b.node()
	b.appium(outcomes)
	b.androidTools()
	b.adbServer()
	b.iphone(outcomes)
	// What no step above settles, in the checks' own order and words.
	for _, c := range checks {
		if !c.Blocks() || b.settled[c.Name] || c.Name == appiumEndpointName {
			continue
		}
		b.add(ownStep(c))
	}
	// A platform asked for, whose phones could not be listed for a reason no check here found.
	for _, o := range outcomes {
		if !o.IsCouldNotAsk() || !env.Platforms.Decided() || env.Platforms.Beside(o.Platform()) || b.settled["adb"] && o.Platform() == inventory.Android || b.settled["adb server"] && o.Platform() == inventory.Android {
			continue
		}
		b.add(Step{Title: "Let the agent list your " + platforms.Phones(o.Platform()), Why: o.Reason(), Note: o.Remedy(), Platform: o.Platform()})
	}
	b.startAppium()
	return b.steps
}

// ownStep is a check no step knows, as a step of its own: a title that says what to do (stops.go), what it stops, and what
// was found. AMENDED (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS). WAS: "<check name>: <everything the check found>" for a
// title, which a person read as the name of something they had never heard of.
func ownStep(c Check) Step {
	s := Step{Title: firstOf(TitleOf(c), "Settle this before a run"), Why: WhatItStops(c), Note: c.Remedy, Checks: []string{c.Name}, Platform: c.Platform}
	if c.Detail != "" {
		s.Why = strings.TrimSpace(s.Why + " What was found: " + strings.TrimSuffix(c.Detail, ".") + ".")
	}
	return s
}

// adbServer is an adb server the agent will not use. Every fact of it — the account's number, the address — is in its check,
// which doctor --why and --json carry whole.
func (b *stepper) adbServer() {
	var c Check
	for _, each := range b.checks {
		if each.server != nil && !each.Advisory && b.env.Platforms.For(inventory.Android) {
			c = each
		}
	}
	if c.server == nil {
		return
	}
	s := Step{Title: "The agent cannot tell whose adb is running here", Checks: []string{c.Name}, Platform: c.Platform,
		Why: "adb is the program that talks to Android phones. A phone on the cable answers only one adb at a time, and the agent uses only yours."}
	if c.server.Pointed {
		s.Title, s.Why, s.Note = "Let adb use this computer's own server", c.Detail+".", c.Remedy
		b.add(s)
		return
	}
	if c.server.Known {
		s.Title = android.AnotherAccountHasThePhones
		s.Why = "It runs adb, the program that talks to Android phones, and a phone on the cable answers only one adb at a time."
	}
	see := "See which account it is"
	if n := localconn.WhoseNeeds(b.env.System); n != "" {
		see += ", " + n
	}
	s.Ways = []Way{
		{Says: see + ":", Command: localconn.WhoseCommand(b.env.System, c.server.UID, c.server.Known, c.server.Port)},
		{Says: "If it is yours, or a tool you run under that account: stop it there."},
		{Says: "If it is somebody else's: ask them to let the phones go."},
		{Says: "Last, stop it from here. Careful: " + android.WhatThatEnds + ".", Command: android.StopTheirServer},
	}
	b.add(s)
}

func (b *stepper) node() {
	if !b.missing("Node.js") {
		return
	}
	s := Step{Title: "Install Node.js", Why: "Appium, the program that drives the phones, runs on it.", Checks: []string{"Node.js"}}
	switch {
	case b.env.System == "darwin" && b.has("brew"):
		s.Commands = []string{"brew install node"}
	case b.env.System == "windows":
		s.Commands = []string{"winget install OpenJS.NodeJS.LTS"}
		s.Note = "Then open a new terminal."
	case b.env.System == "linux":
		s.Note = "Open https://nodejs.org/en/download, choose Linux, and run the commands it shows."
	default:
		s.Note = "Download the installer from https://nodejs.org/en/download and open it, then open a new terminal."
	}
	b.add(s)
}

// drivers are Appium's drivers, and whose each is.
var drivers = []struct {
	platform inventory.Platform
	name     string
}{{inventory.Android, "uiautomator2"}, {inventory.IOS, "xcuitest"}}

func (b *stepper) appium(outcomes []inventory.Outcome) {
	if b.missing("Appium") {
		s := Step{Why: "Appium drives the phones; a driver teaches it one kind of phone.", Checks: []string{"Appium"}, Commands: []string{"npm install -g appium"}}
		var names []string
		for _, d := range drivers {
			if notHere(d.platform, outcomes) != "" || b.env.Platforms.Decided() && !b.env.Platforms.For(d.platform) || !b.env.Platforms.Decided() && !sawDevice(d.platform, outcomes) {
				continue
			}
			names = append(names, platforms.Name(d.platform))
			s.Commands = append(s.Commands, "appium driver install "+d.name)
			s.Checks = append(s.Checks, "Appium driver "+d.name)
		}
		s.Title = "Install Appium and its " + strings.Join(names, " and ") + " driver"
		if len(names) > 1 {
			s.Title += "s"
		}
		b.add(s)
		return
	}
	for _, d := range drivers {
		if c, stops := b.stops("Appium driver " + d.name); stops {
			b.add(Step{Title: "Install Appium's " + platforms.Name(d.platform) + " driver", Why: "Without it, Appium cannot drive " + platforms.Phones(d.platform) + ".",
				Commands: []string{"appium driver install " + d.name}, Checks: []string{c.Name}, Platform: d.platform})
		}
	}
}

// androidTools: adb, the SDK and Java. Android Studio brings all three on a Mac and on Windows, and the first two on Linux.
func (b *stepper) androidTools() {
	noAdb, noSDK, noJava := b.missing("adb"), b.missing("Android SDK"), b.missing("Java")
	if b.env.SDK == nil || !noAdb && !noSDK && !noJava {
		return
	}
	where, system := *b.env.SDK, b.env.System
	sdk := android.StudioSDK(where)
	haveSDK := sdk != "" && isSDK(where, sdk)
	installStudio := (noAdb || noSDK) && !haveSDK
	if installStudio {
		s := Step{Title: "Install Android Studio", Why: "It brings the Android tools that talk to the phone, and Java.",
			Note: "Then open it once and finish its setup: that is what downloads the tools.", Platform: inventory.Android}
		if noAdb {
			s.Checks = append(s.Checks, "adb")
		}
		switch {
		case system == "darwin" && b.has("brew"):
			s.Commands = []string{"brew install --cask android-studio"}
		case system == "windows":
			s.Commands = []string{"winget install Google.AndroidStudio"}
		case system == "linux" && b.has("snap"):
			s.Commands = []string{"sudo snap install android-studio --classic"}
		default:
			s.Note = "Download it from https://developer.android.com/studio, open it once and finish its setup: that is what downloads the tools."
		}
		if system == "linux" {
			s.Why = "It brings the Android tools that talk to the phone."
		}
		b.add(s)
	}

	java, javaIsThere := studioJava[system], false
	if java != "" {
		program := "java"
		if system == "windows" {
			program = "java.exe"
		}
		javaIsThere = installStudio || where.IsFile(where.Join(java, "bin", program))
	}
	if noJava && !javaIsThere && !(system == "linux" && b.has("javac")) {
		s := Step{Title: "Install Java", Why: "Appium signs its own helper app with it before it puts that app on the phone.", Platform: inventory.Android}
		switch {
		case system == "linux" && b.has("apt-get"):
			s.Commands = []string{"sudo apt-get install -y default-jdk"}
		case system == "linux" && b.has("dnf"):
			s.Commands = []string{"sudo dnf install -y java-latest-openjdk-devel"}
		case system == "linux":
			s.Note = "Install a JDK, version 17 or newer, with your distribution's package manager."
		case system == "darwin" && b.has("brew"):
			s.Commands = []string{"brew install --cask temurin"}
		case system == "windows":
			s.Commands = []string{"winget install EclipseAdoptium.Temurin.21.JDK"}
			s.Note = "In its installer, turn on “Set JAVA_HOME variable”."
			s.Checks, noJava = []string{"Java"}, false
		default:
			s.Note = "Download a JDK from https://adoptium.net and open it."
		}
		b.add(s)
	}
	if !noSDK && !noJava {
		return
	}

	s := Step{Title: "Tell Appium where the Android tools are", Why: "Appium reads this from the terminal it is started in.",
		Note: "Then open a new terminal: it is the first one that has them.", Platform: inventory.Android}
	if noSDK {
		s.Checks = append(s.Checks, "Android SDK")
		switch system {
		case "windows":
			s.Commands = append(s.Commands, `setx ANDROID_HOME "`+firstOf(sdk, `%LOCALAPPDATA%\Android\Sdk`)+`"`)
		case "darwin":
			s.Commands = append(s.Commands, `echo 'export ANDROID_HOME="$HOME/Library/Android/sdk"' >> ~/.zshrc`)
		default:
			s.Commands = append(s.Commands, `echo 'export ANDROID_HOME="$HOME/Android/Sdk"' >> ~/.bashrc`)
		}
	}
	if noJava {
		s.Checks = append(s.Checks, "Java")
		switch {
		case system == "windows":
			s.Commands = append(s.Commands, `setx JAVA_HOME "`+java+`"`)
		case system == "darwin" && javaIsThere:
			s.Commands = append(s.Commands, `echo 'export JAVA_HOME="`+java+`"' >> ~/.zshrc`)
		case system == "darwin":
			s.Commands = append(s.Commands, `echo 'export JAVA_HOME="$(/usr/libexec/java_home)"' >> ~/.zshrc`)
		default:
			s.Commands = append(s.Commands, `echo 'export JAVA_HOME="$(dirname "$(dirname "$(readlink -f "$(command -v javac)")")")"' >> ~/.bashrc`)
		}
	}
	b.add(s)
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (b *stepper) iphone(outcomes []inventory.Outcome) {
	const iphone = inventory.IOS
	if b.missing("Xcode command-line tools") {
		b.add(Step{Title: "Install Xcode", Why: "Only Xcode can build the app that drives an iPhone.", Platform: iphone, Checks: []string{"Xcode command-line tools"},
			Commands: []string{`open "macappstore://apps.apple.com/app/xcode/id497799835"`, xcodeSelect},
			Note:     "Install it from the page the first command opens, open Xcode once, then run the second."})
	}
	if b.missing("iOS signing identity") {
		b.add(Step{Title: "Add your Apple ID to Xcode", Why: "An iPhone runs only apps that somebody signed. A free Apple ID is enough.", Platform: iphone, Checks: []string{"iOS signing identity"},
			Note: "In Xcode: Settings > Accounts, add your Apple ID, then Manage Certificates > + > Apple Development."})
	}
	b.signing(outcomes)
	if c, stops := b.stops("iOS Developer Mode"); stops {
		b.add(Step{Title: "Turn on Developer Mode on the iPhone", Why: c.Detail + ". With it off, the iPhone refuses the app that drives it.", Platform: iphone, Checks: []string{c.Name},
			Note: "On the iPhone: Settings > Privacy & Security > Developer Mode, turn it on, and let the iPhone restart."})
	}
}

// signing: WebDriverAgent built and signed. With no bundle id given there is nothing to check and the iPhone is NOT ready:
// the farm is offered no iPhone whose signature this computer did not declare.
func (b *stepper) signing(outcomes []inventory.Outcome) {
	profile, stops := b.stops("iOS provisioning profile")
	unsaid := b.env.IosWdaBundleID == "" && !b.env.Platforms.Beside(inventory.IOS) &&
		(b.env.Platforms.Decided() && b.env.inPlay(inventory.IOS, outcomes) || sawDevice(inventory.IOS, outcomes))
	if !stops && !unsaid && !b.missing("iOS WebDriverAgent project") {
		return
	}
	if profile.rightTeam != "" {
		b.add(Step{Title: "Use the Apple team id your profile belongs to", Why: profile.Detail + ".", Platform: inventory.IOS,
			Commands: []string{command.Line("doctor --ios-team-id " + profile.rightTeam + " --ios-wda-bundle-id " + b.env.IosWdaBundleID)},
			Checks:   []string{profile.Name, "iOS WebDriverAgent project"}})
		return
	}
	s := Step{Title: "Build WebDriverAgent for your iPhone, and check it", Why: "It is the app that drives the iPhone, and it must carry your own Apple team's signature.",
		Commands: []string{setupForRuns(b.env), command.Line(command.ForRuns("doctor", b.env.IosTeamID, b.env.IosWdaBundleID))},
		Note:     "Connect the iPhone by its cable first. The first command asks before it does anything; built already? Run only the second.",
		Checks:   []string{"iOS provisioning profile", "iOS WebDriverAgent project"}, Platform: inventory.IOS}
	b.add(s)
}

// setupForRuns is the setup-ios that builds WebDriverAgent for runs, whole: with the ids declared here, or a placeholder for each.
func setupForRuns(env Env) string {
	return command.Line(command.ForRuns("setup-ios", env.IosTeamID, env.IosWdaBundleID))
}

// appiumEndpointName is the check of the Appium this computer's phones are driven through.
const appiumEndpointName = "Appium endpoint"

// startAppium is last: everything above is what it needs to start.
func (b *stepper) startAppium() {
	c, stops := b.stops(appiumEndpointName)
	if !stops {
		return
	}
	// "Start Appium" is said beside the command that keeps it on this computer, every time.
	s := Step{Title: "Start Appium, and leave it running", Commands: []string{"appium --address 127.0.0.1 --log-level info"},
		Why: "It drives the phones for as long as tests run.", Note: "In a terminal of its own.", Checks: []string{c.Name}}
	onPort := func(port string) []string {
		return []string{"appium --address 127.0.0.1 --port " + port + " --log-level info"}
	}
	switch port := portOf(b.env.AppiumURL); {
	case c.portTaken:
		taken := firstOf(b.env.AppiumURL, DefaultAppiumURL)
		own := localconn.OtherAppiumURL(taken)
		s.Title, s.Commands = "Start an Appium of your own, and leave it running", onPort(portOf(own))
		s.Why = firstOf(c.whose, "What is on port "+portOf(taken)+" did not answer as an Appium does, so the agent does not use it.")
		s.Note = "In a terminal of its own. Then check it: " + command.Line("doctor --appium "+own)
	case c.State != NotRunning:
		s.Title, s.Why, s.Note, s.Commands = "Give the address of an Appium that answers", c.Detail+".", c.Remedy, nil
	case port != "" && port != portOf(DefaultAppiumURL):
		s.Commands = onPort(port)
	}
	b.add(s)
}

func portOf(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	return u.Port()
}

// next is the command that comes next: none while there is a step to do, and none when nothing here is asked for yet.
func next(env Env, r Report) string {
	if len(r.Steps) > 0 {
		return ""
	}
	for _, line := range r.Platforms {
		if line.Readiness == Ready || line.Readiness == NotKnown {
			return ConnectLine(env)
		}
	}
	return ""
}

// ConnectLine is the one command that comes next on a computer that is ready.
func ConnectLine(env Env) string {
	line := "connect"
	if !env.AppiumFromEnvironment {
		line += " --appium " + firstOf(env.AppiumURL, DefaultAppiumURL)
	}
	if env.Platforms.Decided() && !env.Platforms.IOS || env.IosWdaBundleID == "" || env.IosTeamID == "" {
		return command.Line(line)
	}
	return command.Line(line + " --ios-team-id " + env.IosTeamID + " --ios-wda-bundle-id " + env.IosWdaBundleID)
}
