package farm

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A_REPORT_TOO_LONG_TO_HEAR — every report this agent sends fits the farm's caps (fit.go).

// farmRecord is the farm's record for each wire type, so a field's cap is looked up as the farm looks it up.
var farmRecord = map[reflect.Type]string{
	reflect.TypeOf(RegisterRequest{}):   "RegisterNodeRequest",
	reflect.TypeOf(HeartbeatRequest{}):  "HeartbeatRequest",
	reflect.TypeOf(WireDevice{}):        "DeviceRegistration",
	reflect.TypeOf(WireDescriptor{}):    "DeviceDescriptor",
	reflect.TypeOf(WireFinding{}):       "DeviceCheckFinding",
	reflect.TypeOf(WireOutcome{}):       "PlatformInventoryOutcome",
	reflect.TypeOf(WireUnusable{}):      "UnusableDevice",
	reflect.TypeOf(WirePresentDevice{}): "PresentDevice",
	reflect.TypeOf(WireIosSigning{}):    "NodeIosSigning",
}

// vocabulary is the farm's own words this agent sends as constants: not fitted, and not made long here.
var vocabulary = map[string]bool{"platform": true, "status": true, "kind": true, "nodeId": true, "reachability": true,
	"captureAvailability": true, "liveViewAvailability": true, "captureReadiness": true}

var fat = strings.Repeat(strings.Repeat("f", 49)+"\n", 100) // 5,000 characters, 5,500 as the farm reads them

func jsonName(f reflect.StructField) string { return strings.Split(f.Tag.Get("json"), ",")[0] }

// walk calls visit for every string the value carries, with the farm's record and the field's JSON name. A string
// in a list (none today) would be visited with its list's field.
func walk(t *testing.T, v reflect.Value, record, field string, visit func(v reflect.Value, record, field string)) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			walk(t, v.Elem(), record, field, visit)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			walk(t, v.Index(i), record, field, visit)
		}
	case reflect.String:
		visit(v, record, field)
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			return
		}
		name, ok := farmRecord[v.Type()]
		if !ok {
			t.Fatalf("%s has no farm record in farmRecord: a wire type added since; say which record the farm reads it as", v.Type())
		}
		for i := 0; i < v.NumField(); i++ {
			walk(t, v.Field(i), name, jsonName(v.Type().Field(i)), visit)
		}
	}
}

func fattened(t *testing.T, report any) {
	walk(t, reflect.ValueOf(report), "", "", func(v reflect.Value, _, field string) {
		if !vocabulary[field] {
			v.SetString(fat)
		}
	})
}

func fitsEverywhere(t *testing.T, report any) {
	t.Helper()
	walk(t, reflect.ValueOf(report), "", "", func(v reflect.Value, record, field string) {
		if got, limit := farmLength(v.String()), capOf(record, field); got > limit {
			t.Errorf("%s.%s is %d characters as the farm reads it; its cap is %d", record, field, got, limit)
		}
	})
}

func str(s string) *string { return &s }

func fullRegistration() RegisterRequest {
	reason, remedy, n := "why", "do this", 1
	return RegisterRequest{
		HostName: "rack", NodeID: "8d3c2f1e-0000-4000-8000-000000000001",
		Devices: []WireDevice{{LocalID: "R5CT00000001", Descriptor: WireDescriptor{Platform: WireAndroid, Kind: "Physical",
			OsVersion: str("16"), FormFactor: str("phone"), Udid: "R5CT00000001", AppiumURL: "http://127.0.0.1:4723", Status: "Available",
			Manufacturer: str("samsung"), Model: str("SM-S921B"), CloudSpec: str("spec"),
			Findings: []WireFinding{{Check: "trust-dialog", State: "trusted", CheckedAtUtc: time.Unix(0, 0).UTC()}}}}},
		UnusableDevices:  &[]WireUnusable{{Serial: "R5CT2", State: "unauthorized", Platform: WireAndroid, Remedy: "tap Allow"}},
		PlatformOutcomes: []WireOutcome{{Platform: WireAndroid, Status: WireAnswered, Reason: &reason, Remedy: &remedy, OfferableCount: &n}},
		IosSigning:       &WireIosSigning{TeamID: "TEAM", WdaBundleID: "com.x.wda", SigningID: "Apple Development"},
		AgentVersion:     str("0.5.8"),
		PresentDevices: &[]WirePresentDevice{{ID: "R5CT3", Platform: WireAndroid, Model: str("Pixel"), Manufacturer: str("Google"),
			OsVersion: str("16"), FormFactor: str("phone")}},
	}
}

func TestEveryStringOfAReportMadeTooLongIsFittedToTheFarmsCap(t *testing.T) {
	sent := fullRegistration()
	fattened(t, &sent)
	before, _ := json.Marshal(sent)

	fitted, cuts := FitRegister(sent)

	fitsEverywhere(t, &fitted)
	if len(cuts) < 20 {
		t.Fatalf("%d cuts: %v", len(cuts), cuts)
	}
	if after, _ := json.Marshal(sent); string(after) != string(before) {
		t.Fatal("fitting changed the caller's report")
	}
	heartbeat := HeartbeatRequest{Devices: sent.Devices, UnusableDevices: sent.UnusableDevices, PlatformOutcomes: sent.PlatformOutcomes,
		PresentDevices: sent.PresentDevices}
	fittedBeat, _ := FitHeartbeat(heartbeat)
	fitsEverywhere(t, &fittedBeat)
}

func TestAReportWithinItsCapsIsSentByteForByte(t *testing.T) {
	sent := fullRegistration()
	fitted, cuts := FitRegister(sent)
	if cuts != nil {
		t.Fatalf("cut %v", cuts)
	}
	a, _ := json.Marshal(sent)
	b, _ := json.Marshal(fitted)
	if string(a) != string(b) {
		t.Fatalf("a report within its caps changed:\n%s\n%s", a, b)
	}
	empty, _ := FitHeartbeat(HeartbeatRequest{})
	if body, _ := json.Marshal(empty); string(body) != `{"devices":null,"platformOutcomes":null}` {
		t.Fatalf("an empty heartbeat became %s", body)
	}
}

func TestListsPastTheirCapsAreCutToThem(t *testing.T) {
	devices := make([]WireDevice, 230)
	unusable := make([]WireUnusable, 230)
	outcomes := make([]WireOutcome, 20)
	_, cuts := FitHeartbeat(HeartbeatRequest{Devices: devices, UnusableDevices: &unusable, PlatformOutcomes: outcomes})
	var said []string
	for _, c := range cuts {
		said = append(said, c.String())
	}
	want := "'devices' from 230 to 200 entries; 'unusableDevices' from 230 to 200 entries; 'platformOutcomes' from 20 to 16 entries"
	if got := strings.Join(said, "; "); got != want {
		t.Fatalf("got %s", got)
	}
}

func TestTheFarmsLengthIsUTF16WithEachEscapeSix(t *testing.T) {
	for s, want := range map[string]int{"abc": 3, "a\n": 7, "é": 1, "📱": 2, " ": 6, "\x7f": 6, "\u0085": 6, "\xff": 1} {
		if got := farmLength(s); got != want {
			t.Errorf("farmLength(%q) = %d, want %d", s, got, want)
		}
	}
	model := strings.Repeat("📱", 80) // 160 as the farm reads it, past a model's 100
	cut := shortened(model, 100)
	if farmLength(cut) > 100 || !strings.HasSuffix(cut, "…") || !strings.HasPrefix(model, strings.TrimSuffix(cut, "…")) {
		t.Fatalf("cut %q (%d)", cut, farmLength(cut))
	}
	if got := shortened(strings.Repeat("r", 5000), 4000); farmLength(got) != 4000 || !strings.HasSuffix(got, cutMark) {
		t.Fatalf("a sentence cut to %d", farmLength(got))
	}
}

// The farm's golden registration (correspondence_test.go's) is sent unchanged.
func TestTheGoldenRegistrationIsNotCut(t *testing.T) {
	var golden RegisterRequest
	raw, err := os.ReadFile("testdata/samsung-register.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if _, cuts := FitRegister(golden); cuts != nil {
		t.Fatalf("the golden registration was cut: %v", cuts)
	}
}
