package tunnel

import (
	"context"
	"errors"
	"sync"
)

// A PHONE'S MIRROR ENDS WITH ITS SESSION (WHAT_A_LEASE_CAN_ASK). The farm checks a live view's lease once, when the view
// opens, and a mirror pump here ended only on the farm's cancel, the phone going away, silence or the tunnel's end — so
// between two leases of the same phone, a viewer from the first could keep watching it into the second. Every mirror of a
// phone now ends when a session this agent started on that phone ends: by the client's own DELETE, or by the agent's
// release of a silent one. The next session's live view is opened for it afresh.

// errSessionEnded is why a pump's context ended when its phone's session ended.
var errSessionEnded = errors.New("the session on the phone ended")

// mirrorSet is which phones each session started on, and which mirror pumps run for each phone.
type mirrorSet struct {
	mu       sync.Mutex
	phonesOf map[string][]string
	pumps    map[string]map[*int]context.CancelCauseFunc
	// started counts the sessions that really started on this machine's phones, and startedAt is the count each phone's
	// latest one was given: what UsedSince reads (A_PHONE_LOCKED_BEHIND_ITS_CODE).
	started   uint64
	startedAt map[string]uint64
}

// sessionStarted records the phones a session that really started on this machine named.
func (m *mirrorSet) sessionStarted(id string, phones []string) {
	if len(phones) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.phonesOf == nil {
		m.phonesOf = map[string][]string{}
	}
	m.phonesOf[id] = phones
	if m.startedAt == nil {
		m.startedAt = map[string]uint64{}
	}
	m.started++
	for _, phone := range phones {
		m.startedAt[phone] = m.started
	}
}

// SessionMark is a point in the order sessions start on this machine's phones, for UsedSince. It counts; it is not a clock.
func (t *Tunnel) SessionMark() uint64 {
	t.mirrors.mu.Lock()
	defer t.mirrors.mu.Unlock()
	return t.mirrors.started
}

// UsedSince says whether a run is using phone through this tunnel as far as the tunnel can see: a session this agent started
// on it is open now, or one started on it after mark was taken. A PHONE IN A RUN'S HANDS IS NEVER JUDGED
// (A_PHONE_LOCKED_BEHIND_ITS_CODE): the farm names the leases on each heartbeat's answer, and a lease granted after an answer
// is seen here first, by the session its run starts — so the connect loop asks this with the mark it took before the
// heartbeat whose answer it holds.
func (t *Tunnel) UsedSince(phone string, mark uint64) bool {
	t.mirrors.mu.Lock()
	defer t.mirrors.mu.Unlock()
	if t.mirrors.startedAt[phone] > mark {
		return true
	}
	for _, phones := range t.mirrors.phonesOf {
		for _, p := range phones {
			if p == phone {
				return true
			}
		}
	}
	return false
}

// add counts one mirror pump for phone, until the function it gives back is called.
func (m *mirrorSet) add(phone string, cancel context.CancelCauseFunc) (done func()) {
	key := new(int)
	m.mu.Lock()
	if m.pumps == nil {
		m.pumps = map[string]map[*int]context.CancelCauseFunc{}
	}
	if m.pumps[phone] == nil {
		m.pumps[phone] = map[*int]context.CancelCauseFunc{}
	}
	m.pumps[phone][key] = cancel
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.pumps[phone], key)
		if len(m.pumps[phone]) == 0 {
			delete(m.pumps, phone)
		}
	}
}

// sessionEnded ends every mirror of the phones session id named, and forgets the session.
func (m *mirrorSet) sessionEnded(id string) {
	m.mu.Lock()
	var ends []context.CancelCauseFunc
	for _, phone := range m.phonesOf[id] {
		for _, cancel := range m.pumps[phone] {
			ends = append(ends, cancel)
		}
	}
	delete(m.phonesOf, id)
	m.mu.Unlock()
	for _, cancel := range ends {
		cancel(errSessionEnded)
	}
}

// sessionEnded is what a session's end takes with it, whoever ended it: the builds held for it (builds.go) and every
// mirror of its phone.
func (t *Tunnel) sessionEnded(id string) {
	t.dropBuilds(id)
	t.mirrors.sessionEnded(id)
}
