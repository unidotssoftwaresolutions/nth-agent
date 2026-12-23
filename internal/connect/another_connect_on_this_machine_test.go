package connect_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/connect"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// ONE PHONE, ONE CONNECT, ON THE WHOLE MACHINE (ANOTHER_ACCOUNT_AND_LIMITS). A phone another connect on this machine
// holds is not offered by this one, and that is said once.
func TestAPhoneAnotherConnectHoldsIsNotOffered(t *testing.T) {
	stub, server := newStubFarm(t)
	var out strings.Builder
	cfg := config(server, &out, 2)
	cfg.Probes = func(context.Context) []inventory.Outcome {
		return []inventory.Outcome{inventory.Answered(inventory.Android,
			[]inventory.Offerable{{ID: "R5CT30ABCDE", Model: "SM-A546B"}, {ID: "R5CT31FGHIJ", Model: "SM-A546B"}}, nil)}
	}
	cfg.HoldPhone = func(serial string) (func(), error) {
		if serial == "R5CT30ABCDE" {
			return nil, errors.New("another connect on this machine already offers this phone")
		}
		return func() {}, nil
	}
	if err := connect.Run(context.Background(), cfg); err != nil {
		t.Fatalf("run: %v", err)
	}
	for _, body := range [][]byte{stub.lastRegisterBody.Load().([]byte), stub.lastHeartbeat.Load().([]byte)} {
		if strings.Contains(string(body), "R5CT30ABCDE") {
			t.Fatalf("a phone another connect holds was sent to the farm:\n%s", body)
		}
		if !strings.Contains(string(body), "R5CT31FGHIJ") {
			t.Fatalf("the phone this connect holds is still sent:\n%s", body)
		}
	}
	if said := strings.Count(out.String(), "another connect on this machine already offers this phone"); said != 1 {
		t.Fatalf("it is said once, got %d times:\n%s", said, out.String())
	}
}

// THE CLAIM ON A PHONE IS KEPT WHILE NOBODY SAYS THE PHONE IS GONE: a platform that does not answer has said nothing about it. It is given back when the
// platform answers without the phone. The other platform's phones are judged by their own answer.
func TestAPlatformThatDoesNotAnswerKeepsItsPhonesClaimed(t *testing.T) {
	const phone, iPhone = "R5CT30ABCDE", "00008030-HEALTHY"
	silent := func(platform inventory.Platform) inventory.Outcome {
		return inventory.CouldNotAsk(platform, "it took too long", "try again")
	}
	here := func(platform inventory.Platform, id string) inventory.Outcome {
		return inventory.Answered(platform, []inventory.Offerable{{ID: id}}, nil)
	}
	gone := func(platform inventory.Platform) inventory.Outcome { return inventory.Answered(platform, nil, nil) }
	looks := []struct {
		answer []inventory.Outcome
		held   string // the phones claimed after this look
	}{
		{[]inventory.Outcome{here(inventory.Android, phone), here(inventory.IOS, iPhone)}, "both"},
		{[]inventory.Outcome{silent(inventory.Android), here(inventory.IOS, iPhone)}, "both"},
		{[]inventory.Outcome{here(inventory.Android, phone), silent(inventory.IOS)}, "both"},
		{[]inventory.Outcome{silent(inventory.Android), silent(inventory.IOS)}, "both"},
		{[]inventory.Outcome{silent(inventory.Android), gone(inventory.IOS)}, phone},
		{[]inventory.Outcome{gone(inventory.Android), gone(inventory.IOS)}, ""},
		{[]inventory.Outcome{here(inventory.Android, phone), gone(inventory.IOS)}, phone},
	}
	_, server := newStubFarm(t)
	var out strings.Builder
	cfg := config(server, &out, len(looks))
	held, taken, looked := map[string]bool{}, 0, 0
	say := func() string {
		if len(held) == 2 {
			return "both"
		}
		for id := range held {
			return id
		}
		return ""
	}
	cfg.HoldPhone = func(serial string) (func(), error) {
		if held[serial] {
			t.Errorf("%s is claimed twice", serial)
		}
		held[serial] = true
		taken++
		return func() { delete(held, serial) }, nil
	}
	cfg.Probes = func(context.Context) []inventory.Outcome {
		if looked > 0 && looked <= len(looks) && say() != looks[looked-1].held {
			t.Errorf("after look %d what is claimed is %q, want %q", looked, say(), looks[looked-1].held)
		}
		looked++
		return looks[min(looked, len(looks))-1].answer
	}
	if err := connect.Run(context.Background(), cfg); err != nil {
		t.Fatalf("run: %v", err)
	}
	if looked < len(looks) || taken != 3 {
		t.Errorf("the phones were looked at %d times and claimed %d times", looked, taken)
	}
	if len(held) != 0 {
		t.Errorf("connect has ended and still holds %v", held)
	}
}
