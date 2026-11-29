// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package control_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// NO HELPER HANDS OUT A PORT IT HAS ALREADY RELEASED.
//
// A test that starts Control writes two loopback addresses into its
// `listeners` block, and the config loader refuses two equal ones
// ("listeners.north: must differ from listeners.south"). The obvious way to
// pick one — listen on port 0, read the address, close the listener, return
// the address — hands back a port the kernel may give out again at once, so
// two calls in a row can return the same port, and the test fails for a reason
// that has nothing to do with what it tests.
//
// That helper has been written twice. server/'s freeAddr (phase 0015) failed
// control#117 and control#121, and control#122 replaced it. internal/daemon's
// freeAddr (phase 0063) was written afresh 18 days later with the same
// pattern, because the fix lived in a _test.go file no other package could
// import, and it failed control#193. A fix that deletes one copy does not stop
// the next, so this test does.
//
// internal/config/listentest is the one place that may pick an address this
// way. It holds both listeners open until both ports are known, and picks them
// below the kernel's ephemeral range, so that no other package's tests are
// handed one before Control binds it. Every other function in the tree, tests
// included, is refused if it:
//
//   - returns something (an address, a port, anything a caller then binds);
//   - calls net.Listen with a literal address ending in ":0"; and
//   - calls a Close method in its own body, a deferred one included.
//
// A Close inside a function literal belongs to that literal, so a helper that
// keeps its listener for the test's life and closes it in t.Cleanup is not
// refused, and nor is a test that closes a port-0 listener on purpose to get an
// address nobody answers on (it returns nothing). A listen through
// net.ListenConfig, or on an address that is not a literal, is not seen; the
// shape that has actually been written twice is.
func TestNoHelperHandsOutAReleasedPort(t *testing.T) {
	for _, v := range releasedPorts(t, ".") {
		t.Errorf("%s: %s listens on a port-0 address and closes the listener before it returns, so it "+
			"hands out a port the kernel may give out again at once: two calls in a row can return the same "+
			"port, and the config loader refuses two equal listeners. Use listentest.Pair "+
			"(internal/config/listentest), which holds both listeners open until both ports are known.",
			v.Pos, v.Func)
	}
}

// TestTheReleasedPortGuardCatchesEachShape proves the guard against a
// throwaway tree, in the style of TestTheImportGuardActuallyCatchesOne: a guard
// that has never been shown to fire is a guard nobody has tested.
func TestTheReleasedPortGuardCatchesEachShape(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, source string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	// internal/daemon's freeAddr, as phase 0063 wrote it.
	write("daemon/wire_test.go", `package daemon

import (
	"net"
	"testing"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}
`)
	// The same mistake as a function literal, with net imported under another
	// name, a host-less address, a deferred Close and a port for a result.
	write("other/port_test.go", `package other

import (
	stdnet "net"
	"testing"
)

func TestSomething(t *testing.T) {
	pick := func() int {
		ln, _ := stdnet.Listen("tcp", ":0")
		defer ln.Close()
		return ln.Addr().(*stdnet.TCPAddr).Port
	}
	_ = pick
}
`)
	// What the guard must leave alone.
	write("innocent/innocent_test.go", `package innocent

import (
	"net"
	"testing"
)

// A test that closes a port-0 listener on purpose, for an address nobody
// answers on, and returns nothing (internal/daemon/supervision_test.go).
func TestAnUnreachableSupervisor(t *testing.T) {
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	_ = "http://" + closed.Addr().String()
	_ = closed.Close()
}

// A helper that keeps its listener for the test's life.
func serve(t *testing.T) net.Listener {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// A fixed port is not port 0.
func fixed() string {
	ln, _ := net.Listen("tcp", "127.0.0.1:8080")
	_ = ln.Close()
	return "127.0.0.1:8080"
}
`)
	// The one place that may.
	write("internal/config/listentest/listentest.go", `package listentest

import "net"

func Pair() (south, north string) {
	a, _ := net.Listen("tcp", "127.0.0.1:0")
	b, _ := net.Listen("tcp", "127.0.0.1:0")
	south, north = a.Addr().String(), b.Addr().String()
	_ = a.Close()
	_ = b.Close()
	return south, north
}
`)

	got := releasedPorts(t, dir)
	want := []releasedPort{
		{Pos: "daemon/wire_test.go:8", Func: "freeAddr"},
		{Pos: "other/port_test.go:9", Func: "a function literal"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("the guard found %v, want %v", got, want)
	}
}

// releasedPort is one function that hands out a released port, located well
// enough to fix.
type releasedPort struct {
	Pos  string // file:line of the function, relative to the root scanned
	Func string // its name, or "a function literal"
}

// listentestDir is the one directory allowed to pick a port this way.
const listentestDir = "internal/config/listentest"

// releasedPorts walks every Go file under root, tests included, and reports
// each function that returns something, listens on a literal port-0 address
// and calls Close in its own body.
func releasedPorts(t *testing.T, root string) []releasedPort {
	t.Helper()
	var found []releasedPort
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case d.Name() == ".git", d.Name() == "testdata", d.Name() == "node_modules", rel == listentestDir:
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			// A file that does not parse is a build failure elsewhere; this
			// guard reports what it can rather than masking it.
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		netName := importedAs(f, "net")
		if netName == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			var name string
			var typ *ast.FuncType
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncDecl:
				name, typ, body = fn.Name.Name, fn.Type, fn.Body
			case *ast.FuncLit:
				name, typ, body = "a function literal", fn.Type, fn.Body
			default:
				return true
			}
			if body != nil && typ.Results != nil && typ.Results.NumFields() > 0 && releasesAPort(body, netName) {
				found = append(found, releasedPort{
					Pos:  fmt.Sprintf("%s:%d", rel, fset.Position(n.Pos()).Line),
					Func: name,
				})
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Pos < found[j].Pos })
	return found
}

// importedAs is the name a file refers to an imported package by: its alias,
// or the last element of its path; "" when the file does not import it.
func importedAs(f *ast.File, importPath string) string {
	for _, spec := range f.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil || p != importPath {
			continue
		}
		if spec.Name != nil {
			return spec.Name.Name
		}
		return importPath[strings.LastIndex(importPath, "/")+1:]
	}
	return ""
}

// releasesAPort reports whether body, not counting the function literals
// inside it, both listens on a literal port-0 address and calls a Close method.
func releasesAPort(body *ast.BlockStmt, netName string) bool {
	var listens, closes bool
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch {
		case sel.Sel.Name == "Close" && len(call.Args) == 0:
			closes = true
		case sel.Sel.Name == "Listen" && len(call.Args) == 2 && isIdent(sel.X, netName):
			if lit, ok := call.Args[1].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if addr, err := strconv.Unquote(lit.Value); err == nil && strings.HasSuffix(addr, ":0") {
					listens = true
				}
			}
		}
		return true
	})
	return listens && closes
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}
