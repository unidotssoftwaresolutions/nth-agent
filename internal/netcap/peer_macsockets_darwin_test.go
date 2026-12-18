package netcap

import "testing"

func assertHeld(t *testing.T, port int) {
	t.Helper()
	for _, mine := range []bool{true, false} {
		sockets, ok := socketsHeld(mine)
		found := false
		for _, s := range sockets {
			found = found || (s.listening && s.localPort == port && s.local.Equal(macLoopback))
		}
		if !ok || !found {
			t.Errorf("proc_info (only this process: %v) does not name this process's listener on port %d among %d sockets (answered %v)", mine, port, len(sockets), ok)
		}
	}
}
