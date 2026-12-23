package android_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A_MACHINE_THAT_STAYS_THE_CUSTOMERS, decision 1 — the agent offers the farm only phones on this machine's USB
// cable. adb prints a usb: key for a cabled transport and none for the others: a phone joined with `adb connect`, one
// reached by Wireless debugging (mDNS), and an emulator. Those are offered only when the customer says so.

// fourTransports is one listing with every kind of transport in state "device". Invented to adb's documented shape.
const fourTransports = "List of devices attached\n" +
	"DUMMYUSB01             device usb:1-1 product:p model:m device:d transport_id:1\n" +
	"192.0.2.10:5555        device product:p model:m device:d transport_id:2\n" +
	"adb-DUMMY0001-AbCdEf._adb-tls-connect._tcp device product:p model:m device:d transport_id:3\n" +
	"emulator-5554          device product:sdk_gphone64_arm64 model:sdk_gphone64_arm64 device:emu64a transport_id:4\n"

// listingRunner answers `devices -l` with the listing and every other command (getprop, the install reads) with nothing,
// and records which serials it was asked about.
func listingRunner(listing string, asked *[]string) android.Runner {
	return func(_ context.Context, args ...string) (string, error) {
		if len(args) >= 2 && args[0] == "-s" {
			*asked = append(*asked, args[1])
			return "", nil
		}
		return listing, nil
	}
}

func ids(offerable []inventory.Offerable) []string {
	out := []string{}
	for _, d := range offerable {
		out = append(out, d.ID)
	}
	return out
}

// AMENDED (AN_AGENT_THAT_DRIVES_ANDROID_ON_ANY_MACHINE): the emulator running on this machine is offered now — the person's
// own virtual device, not a phone that left the desk. The two network phones are still left out, and asked nothing.
// AMENDED (ANOTHER_ACCOUNT_AND_LIMITS): the emulator's ports are this account's (EmulatorPorts). WAS: not asked.
func TestOnlyAPhoneOnTheCableIsOfferedByDefault(t *testing.T) {
	var asked []string
	outcome := android.Probe{Run: listingRunner(fourTransports, &asked), Enabled: true, EmulatorPorts: thisAccountRunsEveryEmulator}.Outcome(context.Background())

	if got := ids(outcome.Offerable()); !reflect.DeepEqual(got, []string{"DUMMYUSB01", "emulator-5554"}) {
		t.Fatalf("the phone on the cable and the emulator on this machine are offered, got %v", got)
	}
	want := []inventory.LeftOut{
		{ID: "192.0.2.10:5555", How: "reached over the network (adb connect)"},
		{ID: "adb-DUMMY0001-AbCdEf._adb-tls-connect._tcp", How: "reached over Wi-Fi (wireless debugging)"},
	}
	if got := outcome.LeftOut(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the others are named as left out, each with how it is reached:\n got %+v\nwant %+v", got, want)
	}
	for _, serial := range asked {
		if serial != "DUMMYUSB01" && serial != "emulator-5554" {
			t.Fatalf("a phone that is left out is not asked anything either, but %s was", serial)
		}
	}
	if len(outcome.Unusable()) != 0 {
		t.Fatalf("a left-out phone is not an unusable one: %+v", outcome.Unusable())
	}
}

// AMENDED (ANOTHER_ACCOUNT_AND_LIMITS): the emulator's ports are this account's (EmulatorPorts). WAS: not asked.
func TestTheFlagOffersEveryTransport(t *testing.T) {
	var asked []string
	outcome := android.Probe{Run: listingRunner(fourTransports, &asked), Enabled: true, OfferUncabled: true, EmulatorPorts: thisAccountRunsEveryEmulator}.Outcome(context.Background())
	if got := ids(outcome.Offerable()); len(got) != 4 || len(outcome.LeftOut()) != 0 {
		t.Fatalf("with %s every transport is offered, got %v and left out %v", inventory.OfferUncabledFlag, got, outcome.LeftOut())
	}
}

// A PHONE ON THE NETWORK IS LEFT OUT ASLEEP TOO, whatever adb calls its state, and the report to the farm does not have it. One on the cable that is not
// ready is told, as ever; so is one whose name does not say how it is reached.
func TestAPhoneOnTheNetworkThatIsNotReadyIsLeftOut(t *testing.T) {
	const listing = "List of devices attached\n" +
		"192.0.2.10:5555 offline transport_id:2\n" +
		"[2001:db8::10]:5555 unauthorized transport_id:5\n" +
		"adb-DUMMY0001-AbCdEf._adb-tls-connect._tcp offline transport_id:3\n" +
		"DUMMYUSB01 unauthorized usb:1-1 transport_id:4\n" +
		"DUMMYUSB02 offline transport_id:6\n" +
		"emulator-5554 offline transport_id:7\n"
	var asked []string
	probe := android.Probe{Run: listingRunner(listing, &asked), Enabled: true, EmulatorPorts: thisAccountRunsEveryEmulator}
	outcome := probe.Outcome(context.Background())
	want := []inventory.LeftOut{
		{ID: "192.0.2.10:5555", How: "reached over the network (adb connect), and is offline", State: "offline"},
		{ID: "[2001:db8::10]:5555", How: "reached over the network (adb connect), and is unauthorized", State: "unauthorized"},
		{ID: "adb-DUMMY0001-AbCdEf._adb-tls-connect._tcp", How: "reached over Wi-Fi (wireless debugging), and is offline", State: "offline"},
	}
	if got := outcome.LeftOut(); !reflect.DeepEqual(got, want) {
		t.Errorf("left out:\n got %+v\nwant %+v", got, want)
	}
	report, err := json.Marshal(farm.BuildReport([]inventory.Outcome{outcome}))
	if err != nil {
		t.Fatal(err)
	}
	for id, told := range map[string]bool{"192.0.2.10": false, "2001:db8": false, "DUMMY0001": false, "DUMMYUSB01": true, "DUMMYUSB02": true, "emulator-5554": true} {
		if strings.Contains(string(report), id) != told {
			t.Errorf("the farm is told of %s: %v, want %v\n%s", id, !told, told, report)
		}
	}
	// Whoever asked for those too is told what each of them needs.
	probe.OfferUncabled = true
	outcome = probe.Outcome(context.Background())
	if len(outcome.LeftOut()) != 0 || len(outcome.Offerable()) != 0 || len(outcome.Unusable()) != 6 {
		t.Errorf("with %s: left out %v, offered %v, not usable %v", inventory.OfferUncabledFlag, outcome.LeftOut(), outcome.Offerable(), outcome.Unusable())
	}
}

func TestTheFlagIsNamedOnce(t *testing.T) {
	if inventory.OfferUncabledFlag != "--offer-uncabled-devices" || strings.Contains(inventory.OfferUncabledFlag, " ") {
		t.Fatalf("the flag's name is part of the customer's command line: %q", inventory.OfferUncabledFlag)
	}
}
