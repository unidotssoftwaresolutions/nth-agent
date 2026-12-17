package connect

import (
	"context"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// ── A PHONE IN A RUN'S HANDS IS NEVER JUDGED (A_PHONE_LOCKED_BEHIND_ITS_CODE) ─────────────────────────────────────────────
//
// A phone locked behind its code is not offered (internal/android/screenlock.go) — unless a run has it: a run may lock a phone
// on purpose, and it owns the phone until its lease ends. So before the probes judge a phone, they are told which phones are
// in a run's hands, and this book is where the loop keeps that. Two sources, because neither is enough alone:
//
//  1. THE FARM'S OWN LIST. Every heartbeat's answer names this node's leased devices by the local ids this agent published
//     (leasedDeviceIds) — the farm's registry, the same list the farm's rack node reads for the same purpose. It is as old as
//     the answer: a lease granted after the farm answered is not in it until the next one.
//  2. THE TUNNEL. A run reaches a phone on this machine only through the drive tunnel, and its first act is to start a
//     session, which the tunnel sees at once. A phone with a session open now, or one that started since the mark taken just
//     before the heartbeat whose answer is held, is treated as leased.
//
// WHY THE TWO TOGETHER ARE SAFE. A run can lock a phone only from inside a session. A lease the farm's answer named is covered
// by (1); a lease granted after the heartbeat was sent can lock the phone only through a session that starts after the mark,
// which (2) covers — however short-lived the session, and until an answer that covers the lease replaces the mark. What is
// left is a phone leased and not yet in any session, which no run has touched yet: if somebody locked it behind its code, the
// run could not have used it either, and taking it off offer is what keeps that from failing. A farm that does not send the
// list (an older one) names nothing, and (2) still holds; before the first answer the mark is the start, so every session
// this agent has seen counts.
//
// A heartbeat the farm did not answer leaves the book as it was: the last list stays, and so does its mark, so nothing seen
// since is forgotten.

// PhoneSessions is what the drive tunnel saw of runs on this machine's phones (tunnel.Tunnel's SessionMark and UsedSince).
type PhoneSessions interface {
	SessionMark() uint64
	UsedSince(phone string, mark uint64) bool
}

// leaseBook is which phones are in a run's hands, as the loop knows it. Read and written on the loop's own goroutine only.
type leaseBook struct {
	sessions PhoneSessions
	named    map[string]bool // the farm's last answered list
	since    uint64          // the tunnel's mark taken before the heartbeat that list answered
}

// asking is probes asked with this book, so the Android probe judges no phone a run holds (android.Leased).
func (b *leaseBook) asking(probes func(ctx context.Context) []inventory.Outcome) func(ctx context.Context) []inventory.Outcome {
	if probes == nil {
		return nil
	}
	return func(ctx context.Context) []inventory.Outcome { return probes(android.Leased(ctx, b.holds)) }
}

// mark is the tunnel's mark now, taken before a heartbeat is sent. 0 with no tunnel.
func (b *leaseBook) mark() uint64 {
	if b.sessions == nil {
		return 0
	}
	return b.sessions.SessionMark()
}

// heard replaces the book with an answered heartbeat's list, and the mark taken before that heartbeat was sent.
func (b *leaseBook) heard(leased []string, mark uint64) {
	named := make(map[string]bool, len(leased))
	for _, id := range leased {
		named[id] = true
	}
	b.named, b.since = named, mark
}

// holds says whether a run has this phone: the farm named it, or the tunnel saw a session on it since the mark.
func (b *leaseBook) holds(serial string) bool {
	if b.named[serial] {
		return true
	}
	return b.sessions != nil && b.sessions.UsedSince(serial, b.since)
}

// said is one device note as it was said, and on which platform: what sayNotes needs to tell when it stops being true.
type said struct {
	platform inventory.Platform
	note     inventory.DeviceNote
}

// sayNotes says each device note a probe made (inventory.DeviceNote) ONCE, while it stays true — not on every tick — and again
// only if it stops being true and later comes back. A phone that was not offered because of a note, and is offered again, is
// said to be. It runs before narrateOutcomes' unchanged-state return, so a note that appears on a quiet tick is still said.
func (n *narrator) sayNotes(outcomes []inventory.Outcome) {
	now := map[string]said{}
	offered := map[string]inventory.Offerable{}
	for _, o := range outcomes {
		for _, d := range o.Offerable() {
			offered[string(o.Platform())+" "+d.ID] = d
		}
		for _, note := range o.Notes() {
			key := string(o.Platform()) + " " + note.Device.ID + " " + note.What
			now[key] = said{platform: o.Platform(), note: note}
			if _, before := n.notesSaid[key]; before {
				continue
			}
			if !note.Withheld() {
				n.say("%s", note.What)
				continue
			}
			n.problem(ui.Problem{Level: ui.LevelLook, What: note.What, Why: note.Why, Do: note.Do})
		}
	}
	for key, was := range n.notesSaid {
		if _, still := now[key]; still || !was.note.Withheld() {
			continue
		}
		if d, ok := offered[string(was.platform)+" "+was.note.Device.ID]; ok {
			n.good("%s is offered again", d.Name())
		}
	}
	n.notesSaid = now
}
