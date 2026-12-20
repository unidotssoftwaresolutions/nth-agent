package account

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
)

// ── SEVERAL AGENTS, ONE LINK ─────────────────────────────────────────────────────────────────────────────────────────
//
// Each AI tool on a computer starts an agent of its own, and they share the file. A refresh token works once and a second use ends the link, so
// two that renew at the same moment must still end with one link that works.

func TestAgentsThatRenewAtOnceKeepTheLink(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	const agents, hours = 8, 5
	for hour := range hours {
		s.Expire()
		var all sync.WaitGroup
		for i := range agents {
			one := a.another()
			all.Go(func() {
				if got, failed := one.save(aTest(fmt.Sprint("hour ", hour, " agent ", i)), ""); failed || !strings.Contains(got, standin.Page) {
					t.Errorf("%s", got)
				}
			})
		}
		all.Wait()
	}
	// One question linked the computer, and one each hour renewed the link for everyone.
	if n := len(s.Requests("/oauth/token")); n != 1+hours || s.Live() != 1 || s.Tests() != agents*hours {
		t.Errorf("%d questions for tokens, %d connections, %d tests", n, s.Live(), s.Tests())
	}
}

// to is a way to server for an agent that only knows its own constant address.
func to(server *httptest.Server) *http.Transport { return toAddress(server.Listener.Addr().String()) }
func toAddress(address string) *http.Transport {
	return &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // the stand-in's certificate is its own
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", address)
		}}
}

// The same with programs of their own, over real connections: this test's own program is each agent.
const asAnAgent = "NTH_AGENT_TEST_SAVES_AS_AN_AGENT"

func TestProgramsThatRenewAtOnceKeepTheLink(t *testing.T) {
	if said := os.Getenv(asAnAgent); said != "" {
		address, folder, _ := strings.Cut(said, "|")
		one := &Account{Folder: folder, Version: "9.9.9", Through: toAddress(address)}
		fmt.Println("ready")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // all of them begin at once
		words, failed := one.Save(context.Background(), aTest(fmt.Sprint("by ", os.Getpid())), "")
		fmt.Printf("\nsaved=%v %s\n", !failed && strings.Contains(words, standin.Page), words)
		return
	}
	s := standin.New()
	server := httptest.NewTLSServer(s)
	defer server.Close()
	a := newAgent(t, s)
	a.link()
	s.Expire()

	const agents = 6
	begin := make(chan struct{})
	var ready, all sync.WaitGroup
	for range agents {
		child := exec.Command(os.Args[0], "-test.run=^TestProgramsThatRenewAtOnceKeepTheLink$", "-test.timeout=60s")
		child.Env = append(os.Environ(), asAnAgent+"="+server.Listener.Addr().String()+"|"+a.Folder)
		child.Stderr = os.Stderr
		in, err := child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := child.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		ready.Add(1)
		all.Go(func() {
			said, isReady := "", sync.OnceFunc(ready.Done)
			for lines := bufio.NewScanner(out); lines.Scan(); {
				if said += lines.Text() + "\n"; lines.Text() == "ready" {
					isReady()
					<-begin
					_, _ = in.Write([]byte("\n"))
				}
			}
			isReady()
			if err := child.Wait(); err != nil || !strings.Contains(said, "saved=true") {
				t.Errorf("%v: %s", err, a.clean(said))
			}
		})
	}
	ready.Wait()
	close(begin)
	all.Wait()
	if n := len(s.Requests("/oauth/token")); n != 2 || s.Live() != 1 || s.Tests() != agents {
		t.Errorf("%d questions for tokens, %d connections, %d tests", n, s.Live(), s.Tests())
	}
}

// ── OVER REAL CONNECTIONS ────────────────────────────────────────────────────────────────────────────────────────────

// Never reached and never answered are told apart by whether there was a connection, and none stays open after a call.
func TestOverRealConnections(t *testing.T) {
	s := standin.New()
	var lose, elsewhere atomic.Bool
	var open atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lose.Swap(false) {
			s.ServeHTTP(httptest.NewRecorder(), r)
			panic(http.ErrAbortHandler)
		}
		if r.URL.Path == "/elsewhere" {
			t.Error("a redirect was followed")
		}
		if elsewhere.Swap(false) {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		s.ServeHTTP(w, r)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed:
			open.Add(-1)
		}
	}
	server.StartTLS()
	a := newAgent(t, s)
	a.Through = to(server)
	a.link()
	if got, failed := a.save(aTest("x"), ""); failed {
		t.Errorf("%s", got)
	}
	lose.Store(true)
	a.refuses(aTest("y"), "NthCase did not answer, so it is not known whether the test was saved. Ask again in a minute: it will not be saved twice.")
	if got, failed := a.save(aTest("y"), ""); failed || s.Tests() != 2 {
		t.Errorf("%s, %d tests", got, s.Tests())
	}
	elsewhere.Store(true)
	if got, failed := a.save(aTest("z"), ""); !failed || elsewhere.Load() {
		t.Errorf("sent elsewhere: %s", got)
	}
	server.Close() // which waits for every connection to end
	if n := open.Load(); n != 0 {
		t.Errorf("%d connections are open", n)
	}
	a.refuses(aTest("z"), offline)
	if _, err := a.ask(t.Context(), http.MethodGet, "/", "", "", nil, quick); !errors.Is(err, errUnreached) {
		t.Errorf("%v", err)
	}
}
