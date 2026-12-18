package netcap

import (
	"encoding/binary"
	"net"
	"runtime"
	"testing"
)

// A Mac that shows a program only its own sockets (peer_macsockets.go), by the rules and not by the kernel: every system
// runs these.

type cutMac struct {
	list    []byte
	own     []macSocket // this process's
	account []macSocket // every process of this account's, this one's included
	taken   map[string]bool
	looks   int
	late    []macSocket // what the account holds from the second look on
}

func (m *cutMac) kernel() macKernel {
	return macKernel{
		list: func() ([]byte, bool) { return m.list, true },
		held: func(mine bool) ([]macSocket, bool) {
			if mine {
				return m.own, true
			}
			m.looks++
			if m.looks > 1 && m.late != nil {
				return m.late, true
			}
			return m.account, true
		},
		answers: func(ip net.IP, _ int) (net.Conn, bool) { return nil, m.taken[ip.String()] },
		wait:    func() {},
	}
}

var (
	macLoopback = net.IPv4(127, 0, 0, 1)
	macDialled  = &net.TCPAddr{IP: macLoopback, Port: 4723}
	macOurs     = &net.TCPAddr{IP: macLoopback, Port: 50111}
	macNowhere  = &net.TCPAddr{IP: net.IPv4zero, Port: 0}
)

func macListener(ip net.IP, port int) macSocket {
	return macSocket{local: ip, remote: net.IPv4zero, localPort: port, listening: true}
}

// macAccepted is the socket a listener on macDialled holds for the connection from macOurs.
var macAccepted = macSocket{local: macLoopback, remote: macLoopback, localPort: 4723, remotePort: 50111}

// theOwnRow is a list that shows this process's connection and nothing else: a cut one.
func theOwnRow() *cutMac {
	return &cutMac{
		list: pcbList(pcbRecord(macOurs, macDialled, 501, 4, true)),
		own:  []macSocket{{local: macLoopback, remote: macLoopback, localPort: 50111, remotePort: 4723}},
	}
}

func TestACutMacListNamesThisAccountsProgramsAndNobodyElses(t *testing.T) {
	m := theOwnRow()
	if uid, found := m.kernel().peerUID(macDialled, macOurs, 501); found {
		t.Errorf("a program no process of this account holds was named as uid %d", uid)
	}
	if m.looks != heldTries {
		t.Errorf("looked %d times for a connection a listener may not have accepted yet, want %d", m.looks, heldTries)
	}

	m = theOwnRow()
	m.account = []macSocket{macListener(macLoopback, 4723), macAccepted}
	if uid, found := m.kernel().peerUID(macDialled, macOurs, 501); !found || uid != 501 {
		t.Errorf("this account's program read as uid %d, found %v", uid, found)
	}

	m = theOwnRow()
	m.late = []macSocket{macAccepted}
	if uid, found := m.kernel().peerUID(macDialled, macOurs, 501); !found || uid != 501 {
		t.Errorf("a connection accepted a moment later read as uid %d, found %v", uid, found)
	}
}

// A listener of ours on every address can stand behind another account's on 127.0.0.1 itself, which takes the connection.
func TestACutMacListNeverVouchesForAWildcardListener(t *testing.T) {
	m := theOwnRow()
	m.account = []macSocket{macListener(net.IPv4zero, 4723)}
	if uid, found := m.kernel().listenerUID(macDialled, 501); found {
		t.Errorf("a wildcard listener vouched for 127.0.0.1 as uid %d", uid)
	}
	m.account = []macSocket{macListener(macLoopback, 4723)}
	if uid, found := m.kernel().listenerUID(macDialled, 501); !found || uid != 501 {
		t.Errorf("this account's own listener read as uid %d, found %v", uid, found)
	}
}

// WAS the fault that mattered most: "no row for the port" read as "nobody is there".
func TestACutMacListNeverCallsATakenPortFree(t *testing.T) {
	m := theOwnRow()
	m.taken = map[string]bool{"127.0.0.1": true}
	got, read := m.kernel().listenerOwners(5037, 501)
	if !read || len(got) != 1 || got[0].Known || !got[0].IP.Equal(macLoopback) {
		t.Errorf("a port somebody holds read as %+v (read %v), want one listener of unknown owner", got, read)
	}

	m = theOwnRow()
	if got, read := m.kernel().listenerOwners(5037, 501); !read || len(got) != 0 {
		t.Errorf("a port that refuses read as %+v (read %v), want free", got, read)
	}

	m = theOwnRow()
	m.account = []macSocket{macListener(macLoopback, 5037), macListener(macLoopback, 5037)}
	if got, read := m.kernel().listenerOwners(5037, 501); !read || len(got) != 1 || !got[0].Known || got[0].UID != 501 {
		t.Errorf("one listener two processes hold read as %+v (read %v)", got, read)
	}
}

// A whole list is believed as before, and the second way is never asked.
func TestAWholeMacListIsTheAnswer(t *testing.T) {
	m := theOwnRow()
	m.list = pcbList(
		pcbRecord(macOurs, macDialled, 501, 4, true),
		pcbRecord(macDialled, macOurs, 1002, 4, true),
		pcbRecord(macDialled, macNowhere, 1002, tcpsListen, true),
	)
	if uid, found := m.kernel().peerUID(macDialled, macOurs, 501); !found || uid != 1002 {
		t.Errorf("another account's program read as uid %d, found %v", uid, found)
	}
	if uid, found := m.kernel().listenerUID(macDialled, 501); !found || uid != 1002 {
		t.Errorf("another account's listener read as uid %d, found %v", uid, found)
	}
	if got, read := m.kernel().listenerOwners(4723, 501); !read || len(got) != 1 || got[0].UID != 1002 {
		t.Errorf("another account's listener read as %+v (read %v)", got, read)
	}
	if m.looks != 0 {
		t.Errorf("a whole list still asked %d times what this account's processes hold", m.looks)
	}
}

func TestASocketInfoIsReadAtItsMeasuredOffsets(t *testing.T) {
	info := make([]byte, socketInfoLength)
	binary.LittleEndian.PutUint32(info[socketInfoKind:], socketKindTCP)
	binary.BigEndian.PutUint16(info[socketInfoLport:], 4723)
	binary.BigEndian.PutUint16(info[socketInfoFport:], 50111)
	info[socketInfoVflag] = inpIPv4
	copy(info[socketInfoLaddr+12:], macLoopback.To4())
	copy(info[socketInfoFaddr+12:], macLoopback.To4())
	binary.LittleEndian.PutUint32(info[socketInfoState:], 4)
	s, ok := macSocketIn(info)
	if !ok || s.localPort != 4723 || s.remotePort != 50111 || !s.local.Equal(macLoopback) || !s.remote.Equal(macLoopback) || s.listening {
		t.Errorf("read %+v (%v)", s, ok)
	}
	if _, ok := macSocketIn(info[:socketInfoMinimum-1]); ok {
		t.Error("a short answer was read")
	}
	binary.LittleEndian.PutUint32(info[socketInfoKind:], 1)
	if _, ok := macSocketIn(info); ok {
		t.Error("a socket that is not TCP was read")
	}
}

// This Mac's own kernel: whatever it shows this process, the process's own sockets are named, and both ways agree.
func TestThisMacNamesTheSocketsThisProcessHolds(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only: the rules above run everywhere")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	owners, read := ListenerOwnersOn(port)
	if !read || len(owners) != 1 || !owners[0].Known || owners[0].UID != ThisAccount() {
		t.Errorf("this process's own listener read as %+v (read %v)", owners, read)
	}
	assertHeld(t, port)
}

// A CONNECTION JUST CLOSED IS STILL IN THE LIST, WITH NO DESCRIPTOR BEHIND IT, and so is one not accepted yet. Read as
// another program's, either made a cut list look whole, and a busy Mac's agent now and then could not name its own farm.
func TestALeftoverOfThisProcessDoesNotMakeACutListWhole(t *testing.T) {
	for _, state := range []uint32{3, 4, 5, 6, 7, 8, 9} { // SYN_RECEIVED to FIN_WAIT_2: every state but a listener's
		m := theOwnRow()
		leftover := &net.TCPAddr{IP: macLoopback, Port: 50999}
		m.list = pcbList(pcbRecord(macOurs, macDialled, 501, 4, true), pcbRecord(leftover, macDialled, 501, state, true))
		m.late = []macSocket{macAccepted}
		if uid, found := m.kernel().peerUID(macDialled, macOurs, 501); !found || uid != 501 {
			t.Errorf("state %d: this account's program read as uid %d, found %v", state, uid, found)
		}
	}
}

// A list that only seemed whole still never calls a taken port free.
func TestAListThatSeemsWholeIsCheckedBeforeAPortIsCalledFree(t *testing.T) {
	m := theOwnRow()
	m.list = pcbList(pcbRecord(&net.TCPAddr{IP: macLoopback, Port: 40000}, macNowhere, 501, tcpsListen, true))
	m.taken = map[string]bool{"127.0.0.1": true}
	if got, read := m.kernel().listenerOwners(5037, 501); !read || len(got) != 1 || got[0].Known {
		t.Errorf("a port somebody holds read as %+v (read %v), want one listener of unknown owner", got, read)
	}
}
