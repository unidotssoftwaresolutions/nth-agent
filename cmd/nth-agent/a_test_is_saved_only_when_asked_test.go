package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// counted is a listener that counts who connects, closes each at once, and is the proxy for everything in the environment it gives. Go sends
// every https request through HTTPS_PROXY, so nothing this program asks for leaves the computer while it stands, and all of it is counted.
func counted(t *testing.T, env []string) (connections *atomic.Int32, port string, with []string) {
	t.Helper()
	connections = &atomic.Int32{}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			_ = c.Close()
		}
	}()
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		env = append(env, name+"=http://"+listener.Addr().String(), strings.ToLower(name)+"=http://"+listener.Addr().String())
	}
	return connections, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port), append(env, "NO_PROXY=", "no_proxy=")
}

// accountFiles is every file under home that has to do with the link.
func accountFiles(t *testing.T, home string) (found []string) {
	t.Helper()
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasPrefix(entry.Name(), "account") {
			found = append(found, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Whatever test_steps is asked, the program makes no connection at all: not even to adb's port on this computer.
func TestTheStepsOpenNoConnection(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	connections, port, env := counted(t, environment(t, home, adbDir))
	a := startAIToolIn(t, agent, home, append(env, "ANDROID_ADB_SERVER_PORT="+port))
	a.begin()
	for _, args := range []map[string]any{nil, {"from": 1}, {"to": 1}, {"from": 3, "to": 1}, {"from": "https://example.com"}, {"url": "https://example.com"}} {
		a.call("test_steps", args)
	}
	a.leaves()
	if n := connections.Load(); n != 0 {
		t.Fatalf("%d connections", n)
	}
}

// A WHOLE SESSION WITHOUT save_test OPENS NO CONNECTION off this computer, and writes nothing about an account. (adb's own port on this
// computer is asked before every action, as it always was: here it is another listener, which is not counted.) The same
// session then calls save_test, and the same listener hears it: the count of nought above is not a listener nobody could reach.
func TestASessionWithoutSaveTestOpensNoConnection(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	connections, _, env := counted(t, environment(t, home, adbDir))
	a := startAIToolIn(t, agent, home, env)
	a.begin()
	a.ask("tools/list", nil)
	a.call("devices", nil)
	a.call("open_app", map[string]any{"app": fakephone.Shop})
	list, failed := a.call("elements", nil)
	if failed {
		t.Fatal(list)
	}
	for _, line := range strings.Split(list, "\n") {
		if id, _, _ := strings.Cut(line, " "); strings.Contains(line, "Email") && !strings.HasPrefix(line, `"`) {
			a.call("type", map[string]any{"id": id, "text": "ada@example.com"})
			break
		}
	}
	for _, tool := range []string{"screen", "apps"} {
		a.call(tool, nil)
	}
	a.call("scroll", map[string]any{"direction": "down"})
	a.call("press", map[string]any{"key": "back"})
	a.call("logs", map[string]any{"app": fakephone.Shop})
	a.call("test_steps", nil)
	if n, files := connections.Load(), accountFiles(t, home); n != 0 || len(files) != 0 {
		t.Fatalf("%d connections, %v", n, files)
	}

	said, failed := a.call("save_test", map[string]any{"name": "Email", "from": 1, "to": 4})
	if !failed || said != "NthCase could not be reached, so nothing was saved. Check the internet connection, then ask again." {
		t.Errorf("failed=%v %s", failed, said)
	}
	if connections.Load() == 0 {
		t.Error("the listener heard nothing of save_test either, so it proves nothing")
	}
	a.leaves()
}

func TestAPersonUnlinksTheComputer(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	connections, _, env := counted(t, environment(t, home, adbDir))
	unlink := func() string {
		t.Helper()
		cmd := exec.Command(agent, "mcp", "unlink")
		var out, errOut bytes.Buffer
		cmd.Env, cmd.Stdout, cmd.Stderr = env, &out, &errOut
		if err := cmd.Run(); err != nil || errOut.Len() != 0 {
			t.Fatalf("%v: %s", err, &errOut)
		}
		return out.String()
	}
	if got := unlink(); got != "This computer is not linked to NthCase.\n" || connections.Load() != 0 {
		t.Errorf("never linked: %s%d connections", got, connections.Load())
	}

	// Where the program itself keeps the file: the folder a session leaves its log in.
	a := startAIToolIn(t, agent, home, env)
	a.begin()
	a.call("open_app", map[string]any{"app": fakephone.Shop})
	a.leaves()
	var folder string
	_ = filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() && entry.Name() == "mcp-sessions" {
			folder = filepath.Dir(path)
		}
		return nil
	})
	if folder == "" {
		t.Fatal("no session was kept")
	}
	file := filepath.Join(folder, account.FileName)
	if err := os.WriteFile(file, []byte(`{"version":1,"id":"x","workspace":"Acme","accessToken":"PLANTED-access","refreshToken":"PLANTED-refresh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const untold = "NthCase could not be told, so it may still list this computer. To remove it there, open Settings > Connected apps on nthcase.com.\n"
	if got := unlink(); got != "This computer is no longer linked to Acme.\n"+untold || connections.Load() == 0 {
		t.Errorf("without a network: %s%d connections", got, connections.Load())
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", account.FileName, err)
	}

	for done, want := range map[account.Unlinked]string{
		{Was: true, Told: true, Workspace: "Acme"}: "This computer is no longer linked to Acme.\n",
		{Was: true, Told: true}:                    "This computer is no longer linked to NthCase.\n",
	} {
		if got := unlinkedText(done); got != want {
			t.Errorf("%+v: %s", done, got)
		}
	}
}

// WHERE A TOKEN GOES CANNOT BE CHANGED IN WHAT IS RELEASED. The address and the client's name are constants, which neither a flag, a variable, a
// file nor the linker (-X sets variables only) can move. The one seam, account.Account's Through, is set by no file that is built; nothing in
// the package reads the environment; and the stand-in server is in no program.
func TestNothingMovesWhereATokenGoes(t *testing.T) {
	constants := map[string]string{}
	err := filepath.WalkDir("../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "testdata") {
			if err == nil {
				err = fs.SkipDir
			}
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		in := filepath.ToSlash(filepath.Dir(path))
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Through" {
					t.Errorf("%s sets Through", path)
				}
			case *ast.AssignStmt:
				for _, left := range n.Lhs {
					if set, ok := left.(*ast.SelectorExpr); ok && set.Sel.Name == "Through" {
						t.Errorf("%s sets Through", path)
					}
				}
			case *ast.GenDecl:
				for _, spec := range n.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok || n.Tok != token.CONST || in != "../../internal/account" {
						continue
					}
					for i, name := range v.Names {
						if i < len(v.Values) {
							if value, ok := v.Values[i].(*ast.BasicLit); ok {
								constants[name.Name] = value.Value
							}
						}
					}
				}
			case *ast.SelectorExpr:
				if from, ok := n.X.(*ast.Ident); ok && in == "../../internal/account" && from.Name == "os" && regexp.MustCompile(`Env|Args`).MatchString(n.Sel.Name) {
					t.Errorf("%s reads os.%s", path, n.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if constants["address"] != `"https://api.nthcase.com"` || constants["clientID"] != `"gpc_nthcase_agent"` || constants["website"] != `"https://nthcase.com/"` {
		t.Errorf("the constants are %v", constants)
	}
	in, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, in)
	}
	if !strings.Contains(string(in), "internal/account\n") || strings.Contains(string(in), "standin") {
		t.Error("the stand-in NthCase is in the program, or the account is not")
	}
}
