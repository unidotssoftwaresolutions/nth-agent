package tunnel

import "testing"

// A_PHONE_LOCKED_BEHIND_ITS_CODE — what the tunnel tells the connect loop about runs on this machine's phones, so a phone in
// a run's hands is never judged locked: a session open on it now, or one started on it since a mark the loop took before its
// last heartbeat. Driven on the record the tunnel keeps as sessions really start and end (mirrors.go).
func TestThePhoneARunIsUsingIsSeenFromItsSessionUntilTheMarkMovesPastIt(t *testing.T) {
	tun := &Tunnel{}
	const phone, other = "R5INARUN01", "R5IDLE0001"

	before := tun.SessionMark()
	if tun.UsedSince(phone, before) || tun.UsedSince(other, before) {
		t.Fatal("no session has started: no phone is in a run's hands")
	}

	// A run's session starts on the phone, after the mark: seen at once, open or not.
	tun.mirrors.sessionStarted("session-1", []string{phone})
	if !tun.UsedSince(phone, before) {
		t.Fatal("a session open on the phone: it is in a run's hands")
	}
	if tun.UsedSince(other, before) {
		t.Fatal("a session on one phone says nothing about another")
	}

	// The session ends (its DELETE, or the release). Still seen against the mark taken before it started — the farm's answer
	// to that heartbeat could not have known of the lease…
	tun.mirrors.sessionEnded("session-1")
	if !tun.UsedSince(phone, before) {
		t.Fatal("a session that started since the mark counts after it ends: the lease may still be the run's")
	}
	// …and no longer against a mark taken after it started: the farm's answer to the next heartbeat names the lease if it
	// is still held.
	after := tun.SessionMark()
	if tun.UsedSince(phone, after) {
		t.Fatal("a session that ended before the mark, and is not open, is the farm's list to answer for")
	}

	// A session still open is seen whatever the mark.
	tun.mirrors.sessionStarted("session-2", []string{phone})
	later := tun.SessionMark()
	if !tun.UsedSince(phone, later) {
		t.Fatal("an open session is seen against any mark")
	}
	tun.mirrors.sessionEnded("session-2")
	if tun.UsedSince(phone, later) {
		t.Fatal("instrument guard: once ended and older than the mark, the phone is free")
	}
}
