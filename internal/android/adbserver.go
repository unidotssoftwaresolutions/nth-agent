package android

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/netcap"
)

// ── adb's SERVER IS THIS ACCOUNT'S, OR adb IS NOT ASKED (A_MACHINE_THAT_STAYS_THE_CUSTOMERS) ───────────────────
//
// Every adb command goes to adb's background server, on 127.0.0.1:5037 unless the environment says otherwise, and the
// server is what answers: which phones are attached, what each one is, what a capture's proxy is set to. Another account
// on this machine that holds that port while this account's server is not running would answer all of it — invent phones
// for this machine to offer, or hide the real ones.
//
// SO, AROUND EVERY adb COMMAND, the server's port is asked who holds it, of the kernel's own table of listeners — on
// every address adb's client may reach: the one it is told, and for localhost ::1 as well as 127.0.0.1
// (ANOTHER_ACCOUNT_AND_LIMITS):
//   - nothing listening anywhere adb may reach: adb starts its own server, as this account — the ordinary first run;
//   - this account, or root on Linux and Windows (adb started with sudo on Linux runs as root): used — and the connection
//     the agent makes to it is asked too (internal/localconn); a listener that does not take that connection is not
//     "nothing listening", it is refused;
//   - another account, or an account the kernel would not name: adb is not run, and the reason says so.
// It is asked again AFTER the command, because the server that answered is the one listening then: an answer adb gave,
// with no server of this account's listening once it has, came from a program that has gone, and is not used.
//
// A SERVER THE ENVIRONMENT PUTS ELSEWHERE — another host, or a Unix socket — cannot be asked that question, so it is not
// used. The variable is named; its value is not repeated.

// adbServerDefaultPort is adb's own.
const adbServerDefaultPort = 5037

// serverCheckTimeout bounds the one connection the check makes. It never starts a server.
const serverCheckTimeout = 700 * time.Millisecond

// ServerAddress is where adb's server is for this process, read the way adb reads it: ADB_SERVER_SOCKET first
// ("tcp:PORT" or "tcp:HOST:PORT"), else ANDROID_ADB_SERVER_ADDRESS and ANDROID_ADB_SERVER_PORT. It is always this
// machine's 127.0.0.1 — anything else comes back as refusal, a sentence naming the variable.
func ServerAddress(getenv func(string) string) (address, refusal string) {
	address, _, refusal = serverAddress(getenv)
	return address, refusal
}

// serverAddress is ServerAddress, and whether adb's client is told "localhost", which it reaches on ::1 as well.
func serverAddress(getenv func(string) string) (address string, localhost bool, refusal string) {
	host, port := "localhost", strconv.Itoa(adbServerDefaultPort)
	if socket := strings.TrimSpace(getenv("ADB_SERVER_SOCKET")); socket != "" {
		rest, isTCP := strings.CutPrefix(socket, "tcp:")
		if !isTCP {
			return "", false, elsewhere("ADB_SERVER_SOCKET")
		}
		if h, p, err := net.SplitHostPort(rest); err == nil {
			host, port = h, p
		} else {
			port = rest
		}
		if !loopbackHost(host) {
			return "", false, elsewhere("ADB_SERVER_SOCKET")
		}
	} else {
		if h := strings.TrimSpace(getenv("ANDROID_ADB_SERVER_ADDRESS")); h != "" {
			if !loopbackHost(h) {
				return "", false, elsewhere("ANDROID_ADB_SERVER_ADDRESS")
			}
			host = h
		}
		if p := strings.TrimSpace(getenv("ANDROID_ADB_SERVER_PORT")); p != "" {
			port = p
		}
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return "", false, "adb's server port in the environment is not a port number, so adb was not asked"
	}
	// THE ADDRESS adb DIALS: the IPv4 loopback address it is told, or 127.0.0.1 for localhost (and ::1 after it).
	if strings.EqualFold(host, "localhost") {
		return net.JoinHostPort("127.0.0.1", strconv.FormatUint(number, 10)), true, ""
	}
	return net.JoinHostPort(net.ParseIP(host).String(), strconv.FormatUint(number, 10)), false, ""
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.To4() != nil && ip.IsLoopback()
}

func elsewhere(variable string) string {
	return variable + " points adb at a server that is not on this machine's 127.0.0.1, and the agent uses adb only " +
		"through a server it can tell you run, so adb was not asked"
}

// CheckServer says whether adb's server may be used before a command: nil when nothing listens yet or this account (or
// root, on Linux and Windows) runs it; an error with the reason otherwise. owner nil = the kernel's answer
// (ServerGuard.Before).
func CheckServer(ctx context.Context, getenv func(string) string, owner localconn.Owner) error {
	return ServerGuard{Owner: owner}.Before(ctx, getenv)
}

// ── WHAT TO DO ABOUT A SERVER THE AGENT WILL NOT USE (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS) ──────────────────
//
// AMENDED. WAS: one sentence for every refusal, that began "Stop the adb server that is not yours (`adb kill-server` …)". A
// person who followed it on a shared computer ended every test another account was running there, and nothing had said so.
//
// A SECOND adb SERVER IS NOT A WAY ROUND IT, so none is offered. A phone on the cable answers one server at a time on every
// system: adb opens its USB interface for itself alone (USBInterfaceOpen on a Mac, USBDEVFS_CLAIMINTERFACE on Linux,
// WinUsb_Initialize on Windows), and a second server skips a phone the first one holds, and takes one the first lets go.
// An emulator is reached over TCP, so a second server could list it; but Appium's Android driver asks the server on 5037
// unless a session names another port, and this agent names none, so a run would still go to the first one.

// AnotherAccountHasThePhones is that refusal in a title's words.
const AnotherAccountHasThePhones = "Another account on this computer is using its Android phones"

// StopTheirServer stops the server that is listening, whoever runs it: adb asks the server to end, and the server does not
// ask who wants it to. WhatThatEnds is said before it, every time.
const (
	StopTheirServer = "adb kill-server"
	WhatThatEnds    = "it ends whatever that account is running on its phones"
)

// ServerTrouble is a refusal of CheckServer's or of ServerAddress's, for ServerRemedy.
type ServerTrouble struct {
	UID   int  // the account that runs the server,
	Known bool // …when the kernel named one
	Port  int
	// Address is where it listens, "" when a check asked only by port.
	Address string
	// Pointed: an environment variable points adb away from this computer's own server.
	Pointed bool
}

// WhoseServer reads err as a program on adb's port that is not this account's, or that it cannot be told.
func WhoseServer(err error) (ServerTrouble, bool) {
	var notOurs *localconn.NotThisAccount
	if !errors.As(err, &notOurs) {
		return ServerTrouble{}, false
	}
	return ServerTrouble{UID: notOurs.UID, Known: notOurs.Found && notOurs.UID != 0, Port: localconn.PortOf(notOurs.Address), Address: notOurs.Address}, true
}

// Remedy is what a person does about it on system, in one paragraph, in the order that costs nobody anything they did not
// expect (localconn/whose.go).
func (t ServerTrouble) Remedy(system string) string {
	if t.Pointed {
		return "Unset that variable in the terminal you start the agent from, and start it again: adb then uses its own server on this computer."
	}
	needs := ""
	if n := localconn.WhoseNeeds(system); n != "" {
		needs = ", " + n
	}
	return fmt.Sprintf("First see which account it is (`%s`%s). If it is yours, or a tool you run under that account, stop it there. "+
		"If it is somebody else's, ask them to let the phones go. Stop it from here only as a last step, because %s: `%s`.",
		localconn.WhoseCommand(system, t.UID, t.Known, t.Port), needs, WhatThatEnds, StopTheirServer)
}

// restartOwnServer restarts this account's own server, which costs this account's own runs.
const restartOwnServer = "`adb kill-server`, then `adb start-server` (this ends whatever you are running on your Android phones now)"

// serverRefusal is a refusal as the Android probe says it: the plain words first, then the facts.
func serverRefusal(err error, system string) (reason, remedy string) {
	var gone *serverGone
	var pointed *serverPointed
	var taken *serverPortTaken
	trouble, whose := WhoseServer(err)
	switch {
	case whose && trouble.Known:
		return fmt.Sprintf("%s (adb's server on %s runs as uid %d)", lowerFirst(AnotherAccountHasThePhones), trouble.Address, trouble.UID), trouble.Remedy(system)
	case whose:
		return fmt.Sprintf("adb could not be asked: %s", err), trouble.Remedy(system)
	case errors.As(err, &pointed):
		return fmt.Sprintf("adb could not be asked: %s", err), ServerTrouble{Pointed: true}.Remedy(system)
	case errors.As(err, &taken):
		return fmt.Sprintf("adb could not start: %s", err), fmt.Sprintf("Try again in a moment: two programs that start adb together do this, and it passes. "+
			"If it stays, see what holds port %d: `%s`. %s.", taken.port, localconn.HoldsCommand(system, taken.port), localconn.YoursOrTheirs)
	case errors.As(err, &gone):
		return fmt.Sprintf("adb could not be asked: %s", err), "Nothing needs stopping. Run `adb start-server` as yourself; the agent asks again by itself."
	}
	return fmt.Sprintf("adb could not be asked: %s", err), "Restart your own adb: " + restartOwnServer + "."
}

func lowerFirst(text string) string { return strings.ToLower(text[:1]) + text[1:] }

// serverPointed is a variable that points adb at a server the agent cannot tell is this account's.
type serverPointed struct{ refusal string }

func (e *serverPointed) Error() string { return e.refusal }

func runAdbAsThisAccount(ctx context.Context, owner localconn.Owner, args ...string) (string, error) {
	return runAdbGuarded(ctx, ServerGuard{Owner: owner}, execAdb, args...)
}

// ServerGuard is the question asked around every adb command. Owner names the account behind a connection, Listeners
// every listener on a port and who made it; nil = the kernel's answer for each. A TEST SEAM: no flag or variable
// reaches it.
type ServerGuard struct {
	Owner     localconn.Owner
	Listeners func(port int) ([]netcap.Listener, bool)
}

// Before is asked before adb runs.
func (g ServerGuard) Before(ctx context.Context, getenv func(string) string) error {
	return g.check(ctx, getenv, false)
}

// After is asked once adb has run; answered says adb ran and exited 0, so a server answered it, and one of this
// account's must be listening now.
func (g ServerGuard) After(ctx context.Context, getenv func(string) string, answered bool) error {
	return g.check(ctx, getenv, answered)
}

func (g ServerGuard) check(ctx context.Context, getenv func(string) string, answered bool) error {
	address, localhost, refusal := serverAddress(getenv)
	if refusal != "" {
		return &serverPointed{refusal}
	}
	host, portText, _ := net.SplitHostPort(address)
	port, _ := strconv.Atoi(portText)
	dialled := net.ParseIP(host)
	listeners := g.Listeners
	if listeners == nil {
		listeners = netcap.ListenerOwnersOn
	}
	all, read := listeners(port)
	if !read {
		return &localconn.NotThisAccount{What: "adb's server", Address: address}
	}
	takesDialled := false
	held := 0
	for _, l := range all {
		if !l.Takes(dialled) && !(localhost && l.Takes(net.IPv6loopback)) {
			continue
		}
		held++
		at := net.JoinHostPort(l.IP.String(), portText)
		if !l.Known {
			return &localconn.NotThisAccount{What: "adb's server", Address: at}
		}
		if !netcap.MayServeThisAccount(l.UID) {
			return &localconn.NotThisAccount{What: "adb's server", Address: at, UID: l.UID, Found: true}
		}
		takesDialled = takesDialled || l.Takes(dialled)
	}
	switch {
	case held == 0 && answered:
		return &serverGone{address: address}
	case held == 0:
		return nil // nothing is listening: adb will start its own server, as this account
	case !takesDialled || answered:
		return nil
	}
	// Something this account runs listens where adb dials. The connection adb makes is asked too, as before.
	dialer := localconn.Dialer{What: "adb's server", Timeout: serverCheckTimeout, Owner: g.Owner}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	var notOurs *localconn.NotThisAccount
	switch {
	case errors.As(err, &notOurs):
		return notOurs
	case err != nil:
		return fmt.Errorf("something is listening on %s and did not take the agent's connection (%v), so the agent could not ask who runs it and did not use it as adb's server", address, err)
	}
	_ = conn.Close()
	return nil
}

// serverGone is an answer adb gave when, once it had, no server of this account's was listening where adb dials.
type serverGone struct{ address string }

func (e *serverGone) Error() string {
	return "adb answered, and then no adb server this account runs was listening on " + e.address +
		" — the program that answered has gone, so its answer was not used"
}

// runAdbGuarded is one adb command, behind the guard. A PORT THAT WAS TAKEN AS adb STARTED IS ASKED ABOUT AGAIN: two programs
// that start adb at the same moment race for its port, and the one that loses says "Address already in use". Who holds the port
// then decides. Another account: the guard says so. Nobody, or this account's own server by now: the command never reached a
// phone, so it is asked once more after a moment. WAS: the general advice, which ends in restarting adb.
func runAdbGuarded(ctx context.Context, guard ServerGuard, run func(context.Context, ...string) (string, error), args ...string) (string, error) {
	out, err := askAdbOnce(ctx, guard, run, args...)
	if !portWasTaken(err) {
		return out, err
	}
	select {
	case <-ctx.Done():
		return out, err
	case <-time.After(portTakenWait):
	}
	if out, err = askAdbOnce(ctx, guard, run, args...); portWasTaken(err) {
		address, _, _ := serverAddress(os.Getenv)
		return "", &serverRefused{&serverPortTaken{localconn.PortOf(address)}}
	}
	return out, err
}

// portTakenWait is long enough for a server that is starting to be listening, or for one that failed to be gone.
const portTakenWait = 700 * time.Millisecond

// portWasTaken says whether adb could not start its server because its port was in use: adb's own name for that port, and the
// system's word for it. Windows says it in the computer's language, and always with its number, 10048.
func portWasTaken(err error) bool {
	if err == nil || isServerRefused(err) {
		return false
	}
	said := err.Error()
	return strings.Contains(said, "*smartsocket*") && (strings.Contains(said, "Address already in use") || strings.Contains(said, "10048"))
}

// serverPortTaken is adb's port in use both times adb tried to start its server.
type serverPortTaken struct{ port int }

func (e *serverPortTaken) Error() string {
	return fmt.Sprintf("its port (%d) was in use as it started, and again a moment later", e.port)
}

func askAdbOnce(ctx context.Context, guard ServerGuard, run func(context.Context, ...string) (string, error), args ...string) (string, error) {
	if err := guard.Before(ctx, os.Getenv); err != nil {
		return "", &serverRefused{err}
	}
	out, err := run(ctx, args...)
	if checkErr := guard.After(ctx, os.Getenv, err == nil); checkErr != nil {
		return "", &serverRefused{checkErr}
	}
	return out, err
}

// serverRefused marks an adb command that was not run, or whose answer was not used, because of who runs adb's server.
type serverRefused struct{ err error }

func (e *serverRefused) Error() string { return e.err.Error() }
func (e *serverRefused) Unwrap() error { return e.err }

// isServerRefused reports whether err is such a refusal.
func isServerRefused(err error) bool {
	var refused *serverRefused
	return errors.As(err, &refused)
}
