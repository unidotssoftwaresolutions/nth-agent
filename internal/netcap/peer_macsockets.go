package netcap

import (
	"encoding/binary"
	"net"
	"time"
)

// ── A MAC THAT SHOWS A PROGRAM ONLY ITS OWN SOCKETS ─────────────────────────────────────────────────────────────────
//
// MEASURED on macOS 27.2: the kernel's list of every TCP socket (peer_pcblist.go) is cut to the asking process's OWN
// sockets when a program that carries no developer's signature stands anywhere above it among the programs that started it
// — a Node.js from Homebrew, for one, so every agent npx starts there. A program started from a Terminal, or by the
// Node.js of nodejs.org, is shown the whole list. Nothing in the answer says it was cut.
//
// A CUT LIST READ AS A WHOLE ONE IS WRONG TWICE: the account behind every program on this machine is "not found", and a
// port another account holds looks free. So the list is believed only once it holds a LISTENER of some OTHER process, and
// a Mac whose list is cut is asked a second way: which sockets do the processes of THIS account hold (proc_info, what
// lsof reads). That names this account's own programs and nobody else's, and it is used for exactly that:
//   - a socket one of them holds is this account's;
//   - any other socket's owner is NOT FOUND, which every caller already refuses;
//   - a port none of them holds is tried with a connection that sends nothing: refused means free, and anything else
//     means somebody's, with the owner unknown.

// macSocket is one TCP socket as either answer describes it.
type macSocket struct {
	local, remote         net.IP
	localPort, remotePort int
	listening             bool
}

// macKernel is the two questions. Built on every system so the rules below are tested everywhere; peer_darwin.go asks.
type macKernel struct {
	// list is the pcblist64 answer; ok is false when the kernel would not answer.
	list func() (list []byte, ok bool)
	// held is the TCP sockets this account's processes hold — only this process's own when mine is true.
	held func(mine bool) (sockets []macSocket, ok bool)
	// answers says whether something takes a connection on ip:port, and returns that connection.
	answers func(ip net.IP, port int) (conn net.Conn, taken bool)
	// wait is the pause before a socket not found is looked for again.
	wait func()
}

// wholeList is the list, and whether it shows more than this process's own sockets.
func (k macKernel) wholeList() (list []byte, whole, ok bool) {
	// Asked on both sides of the list, because this process opens and closes sockets of its own meanwhile.
	before, okBefore := k.held(true)
	list, ok = k.list()
	if !ok {
		return nil, false, false
	}
	after, okAfter := k.held(true)
	if !okBefore || !okAfter {
		return list, true, true // the second way does not work here, so the list is all there is, as it always was
	}
	return list, listShowsOthers(list, append(before, after...)), true
}

// listShowsOthers says whether the list holds a listener that is not one of own.
//
// ONLY A LISTENER SAYS SO. A connection this process has just closed stays in the list for a moment with no descriptor
// behind it, and so does one its listener has not accepted yet: read as "somebody else's", either made a cut list look
// whole, and about one start in a hundred on a busy Mac then could not name its own farm. A listener always has its
// descriptor, and every Mac has one of some other program's.
func listShowsOthers(list []byte, own []macSocket) bool {
	mine := map[int]bool{}
	for _, s := range own {
		if s.listening {
			mine[s.localPort] = true
		}
	}
	others := false
	eachInPCBList(list, func(record []byte) {
		if binary.LittleEndian.Uint32(record[pcbState:]) == tcpsListen && !mine[int(binary.BigEndian.Uint16(record[pcbLport:]))] {
			others = true
		}
	})
	return others
}

// eachInPCBList hands each record that still has a TCP socket to f.
func eachInPCBList(list []byte, f func(record []byte)) {
	if len(list) < xinpgenLength {
		return
	}
	at := int(binary.LittleEndian.Uint32(list[0:4]))
	for at+4 <= len(list) {
		length := int(binary.LittleEndian.Uint32(list[at : at+4]))
		if length <= xinpgenLength || at+length > len(list) || length < pcbMinimum {
			return
		}
		record := list[at : at+length]
		at += length
		if binary.LittleEndian.Uint32(record[pcbSockLen:]) != 0 && binary.LittleEndian.Uint32(record[pcbProtocol:]) == ipprotoTCP {
			f(record)
		}
	}
}

// heldTries is how many times a connection's other end is looked for among this account's processes: a listener that has
// not yet accepted the connection holds no socket for it, and accepts within a few milliseconds.
const heldTries = 6

// peerUID is the account behind the socket whose local end is peer and whose remote end is us.
func (k macKernel) peerUID(peer, us *net.TCPAddr, account int) (int, bool) {
	list, whole, ok := k.wholeList()
	if !ok {
		return 0, false
	}
	if uid, found := uidInPCBList(list, peer, us); found {
		return uid, true
	}
	tries := heldTries
	if whole {
		tries = 1 // a whole list that does not name it: one look, in case the list only seemed whole
	}
	for try := 0; try < tries; try++ {
		if try > 0 {
			k.wait()
		}
		sockets, ok := k.held(false)
		if !ok {
			return 0, false
		}
		for _, s := range sockets {
			if !s.listening && s.localPort == peer.Port && s.remotePort == us.Port && s.local.Equal(peer.IP) && s.remote.Equal(us.IP) {
				return account, true
			}
		}
	}
	return 0, false
}

// listenerUID is the account that holds the listening socket at at. From a cut list, only a listener bound to at's OWN
// address is an answer: one on the wildcard may stand behind another account's, bound to this very address, which would
// be the one that takes the connection.
func (k macKernel) listenerUID(at *net.TCPAddr, account int) (int, bool) {
	list, whole, ok := k.wholeList()
	if !ok {
		return 0, false
	}
	if whole {
		if uid, found := listenerUIDInPCBList(list, at); found {
			return uid, true
		}
	}
	sockets, ok := k.held(false)
	if !ok {
		return 0, false
	}
	for _, s := range sockets {
		if s.listening && s.localPort == at.Port && s.local.Equal(at.IP) {
			return account, true
		}
	}
	return 0, false
}

// listenerOwners is every listener on port. From a cut list: this account's own, and one of unknown owner on each
// loopback address where something else takes the connection.
func (k macKernel) listenerOwners(port, account int) ([]Listener, bool) {
	list, whole, ok := k.wholeList()
	if !ok {
		return nil, false
	}
	if whole {
		// A whole list that shows nobody there is checked below: "free" is what lets adb start a server on the port.
		if listeners, ok := listenersInPCBList(list, port); !ok || len(listeners) > 0 {
			return listeners, ok
		}
	}
	sockets, ok := k.held(false)
	if !ok {
		return nil, false
	}
	var listeners []Listener
	seen := map[string]bool{}
	for _, s := range sockets {
		// One socket held by two processes (a parent and its child) is one listener.
		if s.listening && s.localPort == port && !seen[s.local.String()] {
			seen[s.local.String()] = true
			listeners = append(listeners, Listener{IP: s.local, UID: account, Known: true})
		}
	}
	for _, ip := range []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback} {
		if seen[ip.String()] {
			continue
		}
		conn, taken := k.answers(ip, port)
		if !taken {
			continue
		}
		ours := false
		if conn != nil {
			remote, isRemote := conn.RemoteAddr().(*net.TCPAddr)
			local, isLocal := conn.LocalAddr().(*net.TCPAddr)
			if isRemote && isLocal {
				_, ours = k.peerUID(remote, local, account)
			}
			_ = conn.Close()
		}
		if !ours {
			listeners = append(listeners, Listener{IP: ip})
		}
	}
	return listeners, true
}

// ── proc_info's struct socket_fdinfo, from the SDK's public <sys/proc_info.h>. The offsets were MEASURED with the SDK's
// own compiler (offsetof, the same on arm64 and x86_64), and TestThisMacNamesTheSocketsThisProcessHolds proves them
// against the kernel wherever the tests run on a Mac. ─────────────────────────────────────────────────────────────────
const (
	socketInfoLength  = 792 // sizeof(struct socket_fdinfo)
	socketInfoKind    = 256 // psi.soi_kind
	socketInfoFport   = 264 // …pri_tcp.tcpsi_ini.insi_fport, network order
	socketInfoLport   = 268 // …insi_lport, network order
	socketInfoVflag   = 288 // …insi_vflag
	socketInfoFaddr   = 296 // …insi_faddr: the same union as a PCB's, an IPv4 address after three words of padding
	socketInfoLaddr   = 312 // …insi_laddr
	socketInfoState   = 344 // …tcpsi_state
	socketInfoMinimum = socketInfoState + 4

	socketKindTCP = 2 // SOCKINFO_TCP
)

// macSocketIn reads one struct socket_fdinfo; ok is false when it is not a TCP socket that is still of use.
func macSocketIn(info []byte) (macSocket, bool) {
	if len(info) < socketInfoMinimum || binary.LittleEndian.Uint32(info[socketInfoKind:]) != socketKindTCP {
		return macSocket{}, false
	}
	address := func(at int) net.IP {
		if info[socketInfoVflag]&inpIPv4 != 0 {
			return net.IP(append([]byte(nil), info[at+12:at+16]...))
		}
		return net.IP(append([]byte(nil), info[at:at+16]...))
	}
	state := binary.LittleEndian.Uint32(info[socketInfoState:])
	s := macSocket{
		local:      address(socketInfoLaddr),
		remote:     address(socketInfoFaddr),
		localPort:  int(binary.BigEndian.Uint16(info[socketInfoLport:])),
		remotePort: int(binary.BigEndian.Uint16(info[socketInfoFport:])),
		listening:  state == tcpsListen,
	}
	if s.listening && info[socketInfoVflag]&inpIPv6 != 0 && s.local.IsUnspecified() {
		s.local = net.IPv6unspecified // a dual-stack listener, named as peer_pcblist.go names it
	}
	return s, s.localPort != 0 && state != tcpsTimeWait
}

// macSocketWait is the pause between two looks: heldTries of them are the most a stranger's connection costs.
const macSocketWait = 10 * time.Millisecond
