//go:build darwin

package netcap

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// thisMac asks this Mac's kernel (peer_macsockets.go says which question is believed when).
var thisMac = macKernel{
	list:    askPCBList,
	held:    socketsHeld,
	answers: takesAConnection,
	wait:    func() { time.Sleep(macSocketWait) },
}

// askPCBList asks for the list of peer_pcblist.go. It can grow between the sysctl's size question and its answer, which it
// says with ENOMEM; it is asked again, a bounded number of times.
func askPCBList() ([]byte, bool) {
	for attempt := 0; attempt < 3; attempt++ {
		list, err := syscall.Sysctl("net.inet.tcp.pcblist64")
		if errors.Is(err, syscall.ENOMEM) {
			continue
		}
		// syscall.Sysctl drops one trailing NUL byte, which can only be the closing xinpgen's last: the reader stops
		// before it.
		return []byte(list), err == nil
	}
	return nil, false
}

func peerUID(peer, us *net.TCPAddr) (int, bool) { return thisMac.peerUID(peer, us, os.Geteuid()) }

func listenerUID(at *net.TCPAddr) (int, bool) { return thisMac.listenerUID(at, os.Geteuid()) }

func listenAddresses(port int) ([]net.IP, bool) {
	listeners, ok := listenerOwners(port)
	return addressesOf(listeners), ok
}

func listenerOwners(port int) ([]Listener, bool) { return thisMac.listenerOwners(port, os.Geteuid()) }

// takesAConnection connects to ip:port and sends nothing. Only a refusal says that nobody listens.
func takesAConnection(ip net.IP, port int) (net.Conn, bool) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)), time.Second)
	if err != nil {
		return nil, !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, syscall.EADDRNOTAVAIL)
	}
	return conn, true
}

// The proc_info system call, as libproc's proc_listpids, proc_pidinfo and proc_pidfdinfo make it.
const (
	sysProcInfo = 336

	procInfoListPids  = 1 // PROC_INFO_CALL_LISTPIDS
	procInfoPidInfo   = 2 // PROC_INFO_CALL_PIDINFO
	procInfoPidFdInfo = 3 // PROC_INFO_CALL_PIDFDINFO

	procUIDOnly       = 4 // PROC_UID_ONLY: the processes whose effective account is the one named
	procPidListFds    = 1 // PROC_PIDLISTFDS
	procPidFdSockInfo = 3 // PROC_PIDFDSOCKETINFO
	procFdSocket      = 2 // PROX_FDTYPE_SOCKET
	procFdInfoLength  = 8 // sizeof(struct proc_fdinfo): the number, then the kind
)

func procInfo(call, pid, flavor, arg int, into []byte) (int, bool) {
	n, _, errno := syscall.Syscall6(sysProcInfo, uintptr(call), uintptr(pid), uintptr(flavor), uintptr(arg),
		uintptr(unsafe.Pointer(&into[0])), uintptr(len(into)))
	return int(n), errno == 0
}

// procInfoWhole asks for a list, with more room until the answer leaves some over: a full buffer may be a cut answer.
func procInfoWhole(call, pid, flavor, size int) ([]byte, bool) {
	for ; size <= 1<<22; size *= 4 {
		into := make([]byte, size)
		n, ok := procInfo(call, pid, flavor, 0, into)
		if !ok {
			return nil, false
		}
		if n < size {
			return into[:n], true
		}
	}
	return nil, false
}

// socketsHeld is the TCP sockets this account's processes hold, or only this process's own. A process that ended, or that
// the system keeps to itself, is passed over: its sockets are then nobody's we can name.
func socketsHeld(mine bool) ([]macSocket, bool) {
	pids := []int{os.Getpid()}
	if !mine {
		list, ok := procInfoWhole(procInfoListPids, procUIDOnly, os.Geteuid(), 1<<14)
		if !ok {
			return nil, false
		}
		pids = pids[:0]
		for at := 0; at+4 <= len(list); at += 4 {
			if pid := int(binary.LittleEndian.Uint32(list[at:])); pid > 0 {
				pids = append(pids, pid)
			}
		}
	}
	var sockets []macSocket
	info := make([]byte, socketInfoLength)
	for _, pid := range pids {
		fds, ok := procInfoWhole(procInfoPidInfo, pid, procPidListFds, 1<<12)
		if !ok {
			if mine {
				return nil, false
			}
			continue
		}
		for at := 0; at+procFdInfoLength <= len(fds); at += procFdInfoLength {
			if binary.LittleEndian.Uint32(fds[at+4:]) != procFdSocket {
				continue
			}
			n, ok := procInfo(procInfoPidFdInfo, pid, procPidFdSockInfo, int(binary.LittleEndian.Uint32(fds[at:])), info)
			if !ok || n < socketInfoMinimum {
				continue
			}
			if s, isTCP := macSocketIn(info[:n]); isTCP {
				sockets = append(sockets, s)
			}
		}
	}
	return sockets, true
}
