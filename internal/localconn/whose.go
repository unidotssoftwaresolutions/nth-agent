package localconn

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ── WHAT A PERSON DOES ABOUT A PROGRAM THAT IS NOT THEIRS (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS) ─────────────
//
// A computer is often shared, by people or by one person's own service accounts, and "stop the one that is not yours" is
// advice that can end somebody else's work. So every remedy about a program the agent will not use says the same things in
// the same order: a way round it where there is one; which account it is, with the command that tells; stop it yourself if it
// is yours; ask if it is not; and stopping it from here last, with what that costs said before the command.

// WhoseCommand is this system's command that names the account behind port. uid is that account where the kernel named it: a
// look-up then needs no administrator. Without it, on every system, only an administrator is told about other accounts.
func WhoseCommand(system string, uid int, known bool, port int) string {
	switch {
	case system == "windows":
		return fmt.Sprintf(`powershell -Command "Get-Process -IncludeUserName -Id (Get-NetTCPConnection -State Listen -LocalPort %d).OwningProcess"`, port)
	case known && uid != 0 && system == "linux":
		return fmt.Sprintf("getent passwd %d", uid)
	case known && uid != 0:
		return fmt.Sprintf("id -un %d", uid)
	}
	return "sudo " + HoldsCommand(system, port)
}

// WhoseNeeds is what WhoseCommand needs that a person would not expect, or "".
func WhoseNeeds(system string) string {
	if system == "windows" {
		return "in a terminal opened as administrator"
	}
	return ""
}

// HoldsCommand is this system's command that names what holds each port.
func HoldsCommand(system string, ports ...int) string {
	words := make([]string, len(ports))
	for i, port := range ports {
		words[i] = strconv.Itoa(port)
	}
	if system == "windows" {
		if len(words) > 1 {
			return `netstat -ano -p tcp | findstr ":` + strings.Join(words, " :") + `"`
		}
		return "netstat -ano -p tcp | findstr :" + words[0]
	}
	return "lsof -nP -iTCP:" + strings.Join(words, ",") + " -sTCP:LISTEN"
}

// YoursOrTheirs is the order for a program that holds something this agent needs, once it is known whose it is.
const YoursOrTheirs = "If it is yours, close it. If it is somebody else's, ask them first: stopping it ends what they are running"

// PortOf is the port of an address, 0 when it has none.
func PortOf(address string) int {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		u, parseErr := url.Parse(strings.TrimSpace(address))
		if parseErr != nil {
			return 0
		}
		port = u.Port()
	}
	number, _ := strconv.Atoi(port)
	return number
}

// OtherAppiumURL is where the agent suggests an Appium of the person's own when what is at taken is not theirs: never the
// port that is taken.
func OtherAppiumURL(taken string) string {
	port := 4725
	if PortOf(taken) == port {
		port = 4727
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// OwnAppiumCommand starts an Appium at address, on this computer alone.
func OwnAppiumCommand(address string) string {
	return fmt.Sprintf("appium --address 127.0.0.1 --port %d --log-level info", PortOf(address))
}

// WhoseAppium says in one sentence why the Appium at address is not used, when err is about whose it is; "" otherwise.
func WhoseAppium(address string, err error) string {
	var notOurs *NotThisAccount
	if !errors.As(err, &notOurs) {
		return ""
	}
	if notOurs.Found && notOurs.UID != 0 {
		return fmt.Sprintf("Another account on this computer runs the program on port %d, and the agent sends runs only to an Appium you run.", PortOf(address))
	}
	return fmt.Sprintf("The agent cannot tell whose program is on port %d, and it sends runs only to an Appium you run.", PortOf(address))
}
