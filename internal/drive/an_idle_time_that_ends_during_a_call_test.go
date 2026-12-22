package drive

import (
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// A PHONE'S IDLE TIME THAT ENDS WHILE A CALL HOLDS THE DESK. An install the phone asks about holds the Desk for AnswerWithin, and another phone's
// idle time can end in the middle of it. That phone's timer once waited for the Desk, and a goroutine that waits on a lock is one a test's clock
// cannot count as asleep: the clock stood still and the test hung (CI, 30a2783, on Windows). It waits for nothing now: the install answers in its
// time, and the other phone is given back as soon as the Desk is free.

const second = "R5CT20FGHIJ"

func TestAnIdleTimeThatEndsDuringACallWaitsForNothing(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		p.Be(func() { p.Second = true })
		d.LetGoAfter = AnswerWithin / 3                           // it ends while the install waits
		works(t, d, "elements", map[string]any{"device": second}) // which begins the second phone's idle time
		began := time.Now()
		if said := refuses(t, d, "install", map[string]any{"device": fakephone.Serial, "path": apkFile(t, "app.apk")}); said != asksFirst {
			t.Fatal(said)
		}
		if took := time.Since(began); took < AnswerWithin || took > AnswerWithin+stillThereWithin {
			t.Fatalf("the install answered after %s", took)
		}
		held := func(serial string) bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.phones[theAndroid(d).IDOf(serial)] != nil
		}
		time.Sleep(busyAgain + time.Millisecond)
		if held(second) {
			t.Fatal("the second phone was not given back once the Desk was free")
		}
		if !held(fakephone.Serial) {
			t.Fatal("the phone of the install was given back with it")
		}
		time.Sleep(d.LetGoAfter) // its own idle time began as the install's call ended
		if held(fakephone.Serial) {
			t.Fatal("the phone of the install was not given back after its idle time")
		}
		taps(p)
	})
}

// A call that used the phone begins its idle time again: an idle time that ended during it gives nothing back.
func TestAnIdleTimeThatEndsDuringACallOnThatPhoneGivesNothingBack(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, _ := asking(t)
		d.LetGoAfter = time.Minute
		works(t, d, "elements", nil)
		d.mu.Lock() // a call holds the Desk when the idle time ends, and uses the phone
		time.Sleep(d.LetGoAfter + 10*time.Second)
		p := d.phones[phoneID]
		p.idle.Stop()
		d.keep(p)
		d.mu.Unlock()
		time.Sleep(d.LetGoAfter - time.Second)
		d.mu.Lock()
		held := len(d.phones)
		d.mu.Unlock()
		if held != 1 {
			t.Fatal("the phone was given back during its new idle time")
		}
	})
}
