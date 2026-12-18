package doctor

import (
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
)

// WhatItStops is WHY A CHECK MATTERS, in one short line: what it stops (AN_AGENT_THAT_SPEAKS_PLAINLY). It is the second
// of the three parts every problem is said in — after what is wrong, before what to do — and it is never printed for a
// check that is ready or not needed here.
//
// A BLOCKER SAYS WHAT IT STOPS, by its own name: a sentence written for adb would be wrong about a provisioning profile.
// A check that could not be established says it may stop a run, and one that stops nothing says what it still costs.
// "" means this build has no sentence for a blocker of that name, which the census reads as a defect.
func WhatItStops(c Check) string {
	switch {
	case c.Name == appiumLogLevelName:
		return appiumDebugWrites // what debug writes, whether or not the level could be read (appium_log.go)
	case c.State == Unknown:
		return "The agent could not tell whether this stops a run here."
	case !c.Blocks():
		return whatItCosts(c)
	}
	for _, s := range stops {
		if s.names(c) {
			return s.sentence
		}
	}
	return ""
}

// TitleOf is a blocker's title where no step of its own names it (steps.go): what to do, in words somebody who never heard of
// the check can act on. Never the check's name with its detail behind it; the census reads a missing one as a defect.
func TitleOf(c Check) string {
	for _, s := range stops {
		if s.names(c) {
			return s.title
		}
	}
	return ""
}

// stop is one blocker: its check's name, its title as a step, and what it stops.
type stop struct{ name, title, sentence string }

func (s stop) names(c Check) bool {
	return c.Name == s.name || strings.HasSuffix(s.name, " ") && strings.HasPrefix(c.Name, s.name)
}

// stops is each blocker's title and sentence, by check name. A name ending in a space is a prefix: "Appium driver " is every driver.
var stops = []stop{
	{"adb", "Install adb, the program that talks to Android phones",
		"Without adb, this machine's Android phones cannot be listed or driven."},
	{"adb server", "Get adb answering for you",
		"Until it answers, this machine's Android phones cannot be listed or driven."},
	{"Appium", "Install Appium",
		"Without Appium, no phone on this machine can be driven in a run."},
	{"Appium endpoint", "Give the agent an Appium that answers",
		"Until this Appium answers, no phone on this machine is offered for a run."},
	{"Appium driver ", "Install Appium's driver for these phones",
		"Without this driver, Appium cannot drive these phones in a run."},
	{"Node.js", "Install Node.js",
		"Without Node.js, Appium cannot run, so no phone on this machine can be driven."},
	{"Android SDK", "Tell Appium where the Android tools are",
		"Without it, Appium cannot start a session on this machine's Android phones or emulators."},
	{"Java", "Install Java",
		"Without it, Appium cannot install its server on this machine's Android phones or emulators."},
	{"Xcode command-line tools", "Install Xcode",
		"Without them, WebDriverAgent cannot be built, so no run on this machine's iPhones can start."},
	{"iOS Developer Mode", "Turn on Developer Mode on the iPhone",
		"An iPhone with Developer Mode off cannot be driven in a run."},
	{"iOS provisioning profile", "Sign the app that drives your iPhone",
		"Without one, WebDriverAgent cannot be signed, so no run on this machine's iPhones can start."},
	{"iOS WebDriverAgent project", "Give the app that drives your iPhone your Apple team",
		"WebDriverAgent cannot be built from it, so no run on this machine's iPhones can start."},
	{"iOS WebDriverAgent port", "Free the port that runs on this iPhone use",
		"A run on that iPhone cannot start while something else holds the port."},
	{"iOS signing identity", "Add your Apple ID to Xcode",
		"Without it, WebDriverAgent cannot be signed on this Mac, so no run on its iPhones can start."},
	{"unusable devices", "Get this phone ready to use",
		"Those phones are not offered for a run until this is done."},
	{"devices left out", "Connect these phones by USB cable",
		"Those phones are not offered for a run."},
	{"live view", "Make runs on this phone watchable",
		"A run on this phone cannot be watched live."},
	{"live view ", "Make runs on this phone watchable",
		"A run on this phone cannot be watched live."},
}

// whatItCosts is what a true fact that stops nothing still costs — the advisory checks' "why it matters".
func whatItCosts(c Check) string {
	switch {
	case c.Name == "devices left out":
		return "They are not offered for a run; the phones on the cable still are."
	case c.Name == "unusable devices":
		return "Those phones are not offered for a run; the others still are."
	case c.Name == "Appium endpoint":
		return localconn.AppiumBeyondLoopbackWhy // the one look it carries: an Appium on more than loopback (appium_address.go)
	case strings.HasPrefix(c.Name, "live view"):
		return "A run on this phone is still driven; it cannot be watched live."
	case c.Name == "iOS WebDriverAgent project":
		return "Both builds that run here pass your team themselves, which overrides what the project stores."
	}
	return "Worth knowing; it stops nothing here."
}
