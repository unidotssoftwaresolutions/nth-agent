package drive

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The files of this package are of two kinds: android.go and android_*.go are the driver for Android, and every other is for all platforms. The
// driver for iOS simulators is a package of its own (simulator/), which imports this one, so nothing here can use it.

// SHARED CODE KNOWS NO PLATFORM. It neither names one nor one of its programs, and uses nothing that is declared in a driver's files: what it
// needs of a phone it asks through Driver and Device. The list of tools and Instructions are excepted. They are read by an AI tool
// before there is a phone, so they say which platforms there are.
func TestSharedCodeNamesNoPlatform(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	shared, drivers := map[string]*ast.File{}, map[string]bool{} // what the driver's files declare
	set := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if path != "android.go" && !strings.HasPrefix(path, "android_") {
			shared[path] = file
			continue
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					drivers[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						drivers[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, name := range s.Names {
							drivers[name.Name] = true
						}
					}
				}
			}
		}
	}
	if len(shared) < 8 || !drivers["Android"] || !drivers["droid"] || !drivers["photographed"] {
		t.Fatalf("this test no longer finds the two kinds of files: %d shared, %d names of a driver's", len(shared), len(drivers))
	}
	platform := regexp.MustCompile(`(?i)android|(^|[^a-z])adb([^a-z]|$)|uiautomator|dumpsys|logcat|screencap|keyevent|\.apk|package name|usb debugging|` +
		`(^|[^a-z])ios([^a-z]|$)|iphone|ipad|simulator|simctl|xcode|springboard|webdriveragent|xcui|bundle id`)
	excepted := 0
	for path, file := range shared {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if path == "tools.go" && n.Recv == nil && n.Name.Name == "tools" {
					excepted++
					return false
				}
			case *ast.ValueSpec:
				if path == "tools.go" && n.Names[0].Name == "Instructions" {
					excepted++
					return false
				}
			case *ast.SelectorExpr: // a field or a method of something, which may have any name but a platform's
				if platform.MatchString(n.Sel.Name) {
					t.Errorf("%s uses %s", set.Position(n.Pos()), n.Sel.Name)
				}
				ast.Inspect(n.X, func(x ast.Node) bool {
					if id, ok := x.(*ast.Ident); ok && drivers[id.Name] {
						t.Errorf("%s uses %s, which is a driver's", set.Position(id.Pos()), id.Name)
					}
					return true
				})
				return false
			case *ast.Ident:
				if platform.MatchString(n.Name) || drivers[n.Name] {
					t.Errorf("%s uses %s, which is a driver's", set.Position(n.Pos()), n.Name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && platform.MatchString(n.Value) {
					t.Errorf("%s says %s", set.Position(n.Pos()), n.Value)
				}
			}
			return true
		})
	}
	if excepted != 2 {
		t.Errorf("%d exceptions were found, want the list of tools and Instructions", excepted)
	}
}

// THE STAND-IN PLATFORM IS IN NO PROGRAM: only tests import it. (cmd/nth-agent's tests ask the same of what is linked into the program, for
// every stand-in there is.)
func TestOnlyTestsHoldAStandInPlatform(t *testing.T) {
	const standin = `/internal/drive/standin"`
	tests := 0
	err := filepath.WalkDir("../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "testdata") {
			return fs.SkipDir
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, in := range file.Imports {
			if !strings.HasSuffix(in.Path.Value, standin) {
				continue
			}
			if tests++; !strings.HasSuffix(path, "_test.go") {
				t.Errorf("%s imports the stand-in platform", path)
			}
		}
		return nil
	})
	if err != nil || tests == 0 {
		t.Fatalf("%v, and %d files import it", err, tests)
	}
}
