package farm

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A_REPORT_TOO_LONG_TO_HEAR — A REPORT THE FARM REFUSES FOR LENGTH CANNOT LEAVE THIS AGENT.
//
// The farm refuses a WHOLE registration or heartbeat when one list or one string in it is past its cap (the farm's
// NodeReportCaps, in its contracts): a phone that reports a model name longer than 100 characters, or a Go error longer
// than 4,000 that a probe quotes, would make every heartbeat of this machine refused, and the farm would offer none of its
// phones. On 2026-11-18 the farm's own rack node did exactly that with a reason it had joined from many sentences. This
// agent's composed sentences are bounded (adb's reason is cut at 400, one machine caveat is joined), but what a phone or a
// tool says is not, so every report is fitted here, on a copy, before it is sent: each list cut to its cap, each string cut
// so the farm reads it as at most its cap. The farm measures a string after writing each control character as the six
// characters \uXXXX, in UTF-16 units; farmLength measures it the same way.
//
// The words of the farm's own vocabulary (a platform, a status, a kind, a reachability or availability, the node's id) are
// not fitted: they are this agent's constants, and a cut one would be refused as unreadable anyway.
//
// The caps mirror the farm's, and the farm's own seal (AReportTooLongToHearTests) reads this file's table and compares it with
// the farm's, entry by entry: the keys are the farm's record names and the JSON names of their fields.

const (
	maxReportDevices         = 200  // entries per device list (devices, unusableDevices, presentDevices)
	maxReportPlatformEntries = 16   // entries per platform list (platformOutcomes)
	maxReportSentenceChars   = 4000 // every string not named in reportTextCaps: a reason, a remedy, a finding
)

type capKey struct{ Record, Field string }

// reportTextCaps is the farm's NodeReportCaps.TextCaps, by the farm's record name and the field's JSON name.
var reportTextCaps = map[capKey]int{
	{"RegisterNodeRequest", "hostName"}:              256,
	{"RegisterNodeRequest", "agentVersion"}:          64,
	{"RegisterNodeRequest", "iosWdaDerivedDataPath"}: 1024,
	{"NodeIosSigning", "teamId"}:                     64,
	{"NodeIosSigning", "wdaBundleId"}:                256,
	{"NodeIosSigning", "signingId"}:                  256,
	{"NodeCapabilities", "osVersions"}:               64,
	{"NodeCapabilities", "formFactors"}:              64,
	{"NodeCapabilities", "deviceProfiles"}:           256,
	{"DeviceRegistration", "localId"}:                256,
	{"DeviceDescriptor", "osVersion"}:                64,
	{"DeviceDescriptor", "formFactor"}:               64,
	{"DeviceDescriptor", "udid"}:                     256,
	{"DeviceDescriptor", "appiumUrl"}:                1000,
	{"DeviceDescriptor", "manufacturer"}:             100,
	{"DeviceDescriptor", "model"}:                    100,
	{"DeviceDescriptor", "cloudSpec"}:                256,
	{"DeviceDescriptor", "transport"}:                64,
	{"PresentDevice", "id"}:                          256,
	{"PresentDevice", "model"}:                       100,
	{"PresentDevice", "manufacturer"}:                100,
	{"PresentDevice", "osVersion"}:                   64,
	{"PresentDevice", "formFactor"}:                  64,
	{"UnusableDevice", "serial"}:                     256,
	{"UnusableDevice", "state"}:                      256,
}

// Cut is one thing fitted so the farm would hear the report: the field as the farm names it, and its size before and
// after (characters as the farm reads them, or entries for a list).
type Cut struct {
	Field    string
	From, To int
	Entries  bool
}

func (c Cut) String() string {
	unit := "characters"
	if c.Entries {
		unit = "entries"
	}
	return fmt.Sprintf("'%s' from %d to %d %s", c.Field, c.From, c.To, unit)
}

// farmEscapes is whether the farm writes r as \uXXXX before it measures: a control character (C0, DEL, C1) or one of
// the two Unicode line separators — .NET's char.IsControl, and U+2028/U+2029.
func farmEscapes(r rune) bool { return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 }

// farmLength is how long the farm reads s to be: UTF-16 units, each escaped character six. A byte that is not UTF-8 is
// sent as U+FFFD by encoding/json: one unit.
func farmLength(s string) int {
	n := 0
	for _, r := range s {
		n += runeCost(r)
	}
	return n
}

func runeCost(r rune) int {
	switch {
	case farmEscapes(r):
		return 6
	case r > 0xFFFF:
		return 2
	default:
		return 1
	}
}

// cutMark ends a sentence this agent cut, so a person reading it knows it goes on.
const cutMark = " … (cut by the agent to fit the farm's cap)"

// shortened is s cut so the farm reads it as at most limit characters: a sentence (a cap of 1000 or more) ends with
// cutMark, a short word with an ellipsis. Never splits a character.
func shortened(s string, limit int) string {
	if farmLength(s) <= limit {
		return s
	}
	mark := "…"
	if limit >= 1000 {
		mark = cutMark
	}
	room := limit - farmLength(mark)
	if room < 0 {
		room = 0
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if !utf8.ValidRune(r) {
			r = utf8.RuneError
		}
		cost := runeCost(r)
		if n+cost > room {
			break
		}
		n += cost
		b.WriteRune(r)
	}
	return b.String() + mark
}

func capOf(record, field string) int {
	if c, ok := reportTextCaps[capKey{record, field}]; ok {
		return c
	}
	return maxReportSentenceChars
}

type fitter struct{ cuts []Cut }

func (f *fitter) text(s, record, field, at string) string {
	limit := capOf(record, field)
	if farmLength(s) <= limit {
		return s
	}
	cut := shortened(s, limit)
	f.cuts = append(f.cuts, Cut{Field: at, From: farmLength(s), To: farmLength(cut)})
	return cut
}

// ptr fits a *string without changing the value the caller's pointer points at.
func (f *fitter) ptr(s *string, record, field, at string) *string {
	if s == nil {
		return nil
	}
	if cut := f.text(*s, record, field, at); cut != *s {
		return &cut
	}
	return s
}

func take[T any](f *fitter, list []T, limit int, field string) []T {
	if len(list) <= limit {
		return list
	}
	f.cuts = append(f.cuts, Cut{Field: field, From: len(list), To: limit, Entries: true})
	return list[:limit]
}

func (f *fitter) devices(list []WireDevice) []WireDevice {
	if list == nil {
		return nil // null stays null: the bytes the farm reads are unchanged when nothing is cut
	}
	list = take(f, list, maxReportDevices, "devices")
	out := make([]WireDevice, len(list))
	for i, d := range list {
		at := fmt.Sprintf("devices[%d]", i)
		d.LocalID = f.text(d.LocalID, "DeviceRegistration", "localId", at+".localId")
		at += ".descriptor"
		x := d.Descriptor
		x.OsVersion = f.ptr(x.OsVersion, "DeviceDescriptor", "osVersion", at+".osVersion")
		x.FormFactor = f.ptr(x.FormFactor, "DeviceDescriptor", "formFactor", at+".formFactor")
		x.Udid = f.text(x.Udid, "DeviceDescriptor", "udid", at+".udid")
		x.AppiumURL = f.text(x.AppiumURL, "DeviceDescriptor", "appiumUrl", at+".appiumUrl")
		x.Manufacturer = f.ptr(x.Manufacturer, "DeviceDescriptor", "manufacturer", at+".manufacturer")
		x.Model = f.ptr(x.Model, "DeviceDescriptor", "model", at+".model")
		x.CloudSpec = f.ptr(x.CloudSpec, "DeviceDescriptor", "cloudSpec", at+".cloudSpec")
		if x.Findings != nil {
			findings := make([]WireFinding, len(x.Findings))
			for j, w := range x.Findings {
				fat := fmt.Sprintf("%s.findings[%d]", at, j)
				w.Check = f.text(w.Check, "DeviceCheckFinding", "check", fat+".check")
				w.State = f.text(w.State, "DeviceCheckFinding", "state", fat+".state")
				findings[j] = w
			}
			x.Findings = findings
		}
		d.Descriptor = x
		out[i] = d
	}
	return out
}

func (f *fitter) outcomes(list []WireOutcome) []WireOutcome {
	if list == nil {
		return nil
	}
	list = take(f, list, maxReportPlatformEntries, "platformOutcomes")
	out := make([]WireOutcome, len(list))
	for i, o := range list {
		at := fmt.Sprintf("platformOutcomes[%d]", i)
		o.Reason = f.ptr(o.Reason, "PlatformInventoryOutcome", "reason", at+".reason")
		o.Remedy = f.ptr(o.Remedy, "PlatformInventoryOutcome", "remedy", at+".remedy")
		out[i] = o
	}
	return out
}

func (f *fitter) unusable(list *[]WireUnusable) *[]WireUnusable {
	if list == nil {
		return nil
	}
	kept := take(f, *list, maxReportDevices, "unusableDevices")
	out := make([]WireUnusable, len(kept))
	for i, u := range kept {
		at := fmt.Sprintf("unusableDevices[%d]", i)
		u.Serial = f.text(u.Serial, "UnusableDevice", "serial", at+".serial")
		u.State = f.text(u.State, "UnusableDevice", "state", at+".state")
		u.Remedy = f.text(u.Remedy, "UnusableDevice", "remedy", at+".remedy")
		out[i] = u
	}
	return &out
}

func (f *fitter) present(list *[]WirePresentDevice) *[]WirePresentDevice {
	if list == nil {
		return nil
	}
	kept := take(f, *list, maxReportDevices, "presentDevices")
	out := make([]WirePresentDevice, len(kept))
	for i, p := range kept {
		at := fmt.Sprintf("presentDevices[%d]", i)
		p.ID = f.text(p.ID, "PresentDevice", "id", at+".id")
		p.Model = f.ptr(p.Model, "PresentDevice", "model", at+".model")
		p.Manufacturer = f.ptr(p.Manufacturer, "PresentDevice", "manufacturer", at+".manufacturer")
		p.OsVersion = f.ptr(p.OsVersion, "PresentDevice", "osVersion", at+".osVersion")
		p.FormFactor = f.ptr(p.FormFactor, "PresentDevice", "formFactor", at+".formFactor")
		out[i] = p
	}
	return &out
}

// FitRegister is the registration as the farm will take it, and what was cut to make it so (nil when nothing was).
// The caller's report is never changed.
func FitRegister(r RegisterRequest) (RegisterRequest, []Cut) {
	f := &fitter{}
	r.HostName = f.text(r.HostName, "RegisterNodeRequest", "hostName", "hostName")
	r.Devices = f.devices(r.Devices)
	r.UnusableDevices = f.unusable(r.UnusableDevices)
	r.PlatformOutcomes = f.outcomes(r.PlatformOutcomes)
	if r.IosSigning != nil {
		s := *r.IosSigning
		s.TeamID = f.text(s.TeamID, "NodeIosSigning", "teamId", "iosSigning.teamId")
		s.WdaBundleID = f.text(s.WdaBundleID, "NodeIosSigning", "wdaBundleId", "iosSigning.wdaBundleId")
		s.SigningID = f.text(s.SigningID, "NodeIosSigning", "signingId", "iosSigning.signingId")
		r.IosSigning = &s
	}
	r.AgentVersion = f.ptr(r.AgentVersion, "RegisterNodeRequest", "agentVersion", "agentVersion")
	r.PresentDevices = f.present(r.PresentDevices)
	return r, f.cuts
}

// FitHeartbeat is FitRegister for a heartbeat.
func FitHeartbeat(h HeartbeatRequest) (HeartbeatRequest, []Cut) {
	f := &fitter{}
	h.Devices = f.devices(h.Devices)
	h.UnusableDevices = f.unusable(h.UnusableDevices)
	h.PlatformOutcomes = f.outcomes(h.PlatformOutcomes)
	h.PresentDevices = f.present(h.PresentDevices)
	return h, f.cuts
}
