package farm_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A_PHONE_LOCKED_BEHIND_ITS_CODE — the farm hears whether each Android phone's lock needs a code (lockNeedsCode on the
// device descriptor), and the agent hears which of its phones are leased (leasedDeviceIds on the heartbeat's answer).

func boolean(v bool) *bool { return &v }

// descriptorsJSON publishes outcomes as rows and returns each row's descriptor as the farm reads it, by local id.
func descriptorsJSON(t *testing.T, outcomes []inventory.Outcome) map[string]map[string]any {
	t.Helper()
	report := farm.AttachDevices(farm.DeclareIosSigning(farm.BuildReport(outcomes), "TEAM", "com.example.wda", ""), outcomes,
		"http://127.0.0.1:4723", nil, nil, nil)
	body, err := json.Marshal(report.Devices)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		LocalID    string         `json:"localId"`
		Descriptor map[string]any `json:"descriptor"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, r := range rows {
		out[r.LocalID] = r.Descriptor
	}
	return out
}

func TestTheWireSaysTrueAndFalseAndLeavesUnknownOut(t *testing.T) {
	rows := descriptorsJSON(t, []inventory.Outcome{
		inventory.Answered(inventory.Android, []inventory.Offerable{
			{ID: "R5CODE0001", LockNeedsCode: boolean(true)},
			{ID: "R5SWIPE001", LockNeedsCode: boolean(false)},
			{ID: "R5UNREAD01"},
		}, nil),
		// An iPhone has no such read here: whatever the Offerable held, nothing is sent for it.
		inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: "00008030-IPHONE", LockNeedsCode: boolean(true)}}, nil),
	})
	if len(rows) != 4 {
		t.Fatalf("instrument guard: four rows published, got %d", len(rows))
	}
	for id, want := range map[string]any{"R5CODE0001": true, "R5SWIPE001": false} {
		got, present := rows[id]["lockNeedsCode"]
		if !present || got != want {
			t.Fatalf("%s: lockNeedsCode must be sent as %v, got %v (present=%v)", id, want, got, present)
		}
	}
	for _, id := range []string{"R5UNREAD01", "00008030-IPHONE"} {
		if got, present := rows[id]["lockNeedsCode"]; present {
			t.Fatalf("%s: unknown is OMITTED, never sent as %v — the farm reads absent as unknown, never as false", id, got)
		}
	}
}

// The field's name and shape are the farm's: DeviceDescriptor.LockNeedsCode, bool?, camelCase on the wire.
func TestTheFieldIsTheFarmsOwn(t *testing.T) {
	field, ok := reflect.TypeOf(farm.WireDescriptor{}).FieldByName("LockNeedsCode")
	if !ok {
		t.Fatal("WireDescriptor has no LockNeedsCode")
	}
	if field.Tag.Get("json") != "lockNeedsCode,omitempty" || field.Type != reflect.TypeOf((*bool)(nil)) {
		t.Fatalf("want *bool `json:\"lockNeedsCode,omitempty\"`, got %s `json:%q`", field.Type, field.Tag.Get("json"))
	}
	// It is a descriptor fact, not a present-phone one: the farm's PresentDevice has no such field, and a field it does not
	// bind would be noise.
	if _, onPresent := reflect.TypeOf(farm.WirePresentDevice{}).FieldByName("LockNeedsCode"); onPresent {
		t.Fatal("lockNeedsCode rides the descriptor only, as the farm's contract puts it")
	}
}

func TestTheLeasedListIsReadAsTheFarmWritesItAndAnythingElseIsNone(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want []string
	}{
		{`["R5LEASED01","emulator-5554"]`, []string{"R5LEASED01", "emulator-5554"}},
		{`[]`, []string{}},
		{``, nil},     // a farm older than the field
		{`null`, nil}, // said nothing
		{`"R5LEASED01"`, nil},
		{`{"id":"R5LEASED01"}`, nil},
		{`["R5LEASED01", 7, null, "", {"x":1}, "R5LEASED02"]`, []string{"R5LEASED01", "R5LEASED02"}},
	} {
		got := farm.LeasedDeviceIDs(json.RawMessage(c.raw))
		if len(got) != len(c.want) || (len(got) > 0 && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%s: want %v, got %v", c.raw, c.want, got)
		}
	}
}

func TestAHeartbeatAnswerCarriesTheLeasedDevices(t *testing.T) {
	answers := []string{
		`{"success":true,"data":{"provisionTasks":[],"commands":[],"leasedDeviceIds":["R5LEASED01"]}}`,
		`{"success":true,"data":{"provisionTasks":[],"commands":[]}}`, // an older farm
	}
	next := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(answers[next]))
		next++
	}))
	defer server.Close()
	client := &farm.Client{BaseURL: server.URL, Token: "sk-agent-test", HTTP: server.Client()}

	answer, status, err := client.Heartbeat(context.Background(), "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", farm.Report{})
	if status != farm.CallOK || err != nil {
		t.Fatalf("heartbeat: %v %v", status, err)
	}
	if strings.Join(answer.Leased, ",") != "R5LEASED01" {
		t.Fatalf("the answer's leased devices, as the farm named them: %v", answer.Leased)
	}
	answer, status, _ = client.Heartbeat(context.Background(), "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", farm.Report{})
	if status != farm.CallOK || answer.Leased != nil {
		t.Fatalf("a farm that does not send the field names none: %v %v", status, answer.Leased)
	}
}

// THE FARM HEARS WHY: a phone the probe took out lowers the platform's count, and the outcome says why and what to do — beside
// the caveat the platform already carried, each phone's sentence once and the shared remedy once. A note that took nothing
// out (the agent could not tell) is not sent: the farm is told only about what changes what it is offered.
func TestThePlatformOutcomeSaysWhyAPhoneIsNotOffered(t *testing.T) {
	const remedy = "Unlock it on the phone; the agent offers it again within a few seconds."
	outcome := inventory.WithNotes(
		inventory.AnsweredWithCaveat(inventory.Android, []inventory.Offerable{{ID: "R5OPEN0001"}, {ID: "R5UNTOLD01"}}, nil,
			"an install blind spot.", "approve one install by hand."),
		[]inventory.DeviceNote{
			{Device: inventory.Offerable{ID: "R5SHUT0001"}, What: "Phone A is locked, and its lock needs a code a test cannot enter, so it is not offered.", Why: "w", Do: remedy},
			{Device: inventory.Offerable{ID: "R5SHUT0002"}, What: "Phone B is locked, and its lock needs a code a test cannot enter, so it is not offered.", Why: "w", Do: remedy},
			{Device: inventory.Offerable{ID: "R5UNTOLD01"}, What: "the agent cannot tell whether Phone C is locked behind a code (…), so it stays offered as before."},
		})
	report := farm.BuildReport([]inventory.Outcome{outcome})
	o := report.Outcomes[0]
	if *o.OfferableCount != 2 {
		t.Fatalf("the count is what is offered: %d", *o.OfferableCount)
	}
	wantReason := "an install blind spot. Phone A is locked, and its lock needs a code a test cannot enter, so it is not offered. " +
		"Phone B is locked, and its lock needs a code a test cannot enter, so it is not offered."
	if o.Reason == nil || *o.Reason != wantReason {
		t.Fatalf("reason:\n got %v\nwant %q", o.Reason, wantReason)
	}
	if o.Remedy == nil || *o.Remedy != "approve one install by hand. "+remedy {
		t.Fatalf("remedy, the shared one said once: %v", o.Remedy)
	}

	// Still the machine's phones: present, and not offered — no leasable row is made for either.
	present := map[string]bool{}
	for _, p := range *report.Present {
		present[p.ID] = true
	}
	for _, id := range []string{"R5OPEN0001", "R5UNTOLD01", "R5SHUT0001", "R5SHUT0002"} {
		if !present[id] {
			t.Fatalf("%s is a phone this machine has, and must be named present: %v", id, present)
		}
	}
	rows := farm.AttachDevices(report, []inventory.Outcome{outcome}, "http://127.0.0.1:4723", nil, nil, nil).Devices
	for _, row := range rows {
		if strings.HasPrefix(row.LocalID, "R5SHUT") {
			t.Fatalf("a phone taken out has no leasable row: %s", row.LocalID)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("the two offered phones have rows, got %d", len(rows))
	}

	// With no caveat of its own, the outcome still says it; with no phone taken out, it says nothing new.
	alone := farm.BuildReport([]inventory.Outcome{inventory.WithNotes(inventory.Answered(inventory.Android, nil, nil),
		[]inventory.DeviceNote{{Device: inventory.Offerable{ID: "R5SHUT0001"}, What: "Phone A is locked.", Why: "w", Do: remedy}})}).Outcomes[0]
	if alone.Reason == nil || *alone.Reason != "Phone A is locked." || *alone.Remedy != remedy {
		t.Fatalf("a locked phone alone: %v / %v", alone.Reason, alone.Remedy)
	}
	quiet := farm.BuildReport([]inventory.Outcome{inventory.WithNotes(inventory.Answered(inventory.Android, []inventory.Offerable{{ID: "R5UNTOLD01"}}, nil),
		[]inventory.DeviceNote{{Device: inventory.Offerable{ID: "R5UNTOLD01"}, What: "the agent cannot tell…"}})}).Outcomes[0]
	if quiet.Reason != nil || quiet.Remedy != nil {
		t.Fatalf("cannot tell is said on this machine only: %v / %v", quiet.Reason, quiet.Remedy)
	}
}
