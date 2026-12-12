// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

// The architectural invariant of the whole product, enforced by CI rather than
// by good intentions.
//
// Hoplock Enterprise imports this module; this module never imports Hoplock
// Enterprise (PLAN M15). That sentence is easy to agree with and easy to break
// by accident — one convenient type, one shared helper — and by the time it is
// noticed the two repositories are one product that cannot be built separately.
// So it is a test, it walks the whole import graph, and it fails loudly.
//
// It lives at the module root, beside the other invariants that are cheap to
// check and expensive to notice late (see protocol_test.go).
package control_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hoplock/control/ext"
)

// enterpriseModule is the module this repository may never import. The prefix
// is matched on a path boundary, so a hypothetical unrelated module whose name
// merely starts with the same letters is not a false positive.
const enterpriseModule = "github.com/hoplock/enterprise"

// modulePath is this module, used to recognise its own internal packages.
const modulePath = "github.com/hoplock/control"

// importViolation is one forbidden import, located well enough to fix.
type importViolation struct {
	File   string
	Import string
}

// scanImports walks every Go source file under root — tests included, because
// a test that imports Enterprise makes this module depend on it just as surely
// as production code does — and reports the imports for which forbidden
// returns true.
func scanImports(t *testing.T, root string, forbidden func(path string) bool) []importViolation {
	t.Helper()
	var found []importViolation
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			// A file that does not parse is a build failure elsewhere;
			// this guard reports what it can rather than masking it.
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		for _, spec := range f.Imports {
			p, uerr := strconv.Unquote(spec.Path.Value)
			if uerr != nil {
				continue
			}
			if forbidden(p) {
				found = append(found, importViolation{File: rel, Import: p})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].File != found[j].File {
			return found[i].File < found[j].File
		}
		return found[i].Import < found[j].Import
	})
	return found
}

// underModule reports whether importPath is module itself or a package inside
// it.
func underModule(importPath, module string) bool {
	return importPath == module || strings.HasPrefix(importPath, module+"/")
}

func TestNoPackageImportsHoplockEnterprise(t *testing.T) {
	violations := scanImports(t, ".", func(p string) bool {
		return underModule(p, enterpriseModule)
	})
	for _, v := range violations {
		t.Errorf("%s imports %s: the dependency runs one way — Hoplock Enterprise imports this module, "+
			"never the reverse (PLAN M15). If a phase seems to need something from Enterprise, it needs "+
			"an extension point in ext/ and a real default here instead.", v.File, v.Import)
	}
}

// TestTheImportGuardActuallyCatchesOne proves the guard rather than asserting
// it. The prompt for this seam asked for the import-graph test to be proven by
// temporarily adding an offending import; doing that in the tree would break
// the build, so the same scanner is pointed at a throwaway tree that contains
// one. A guard that has never been shown to fire is a guard nobody has tested.
func TestTheImportGuardActuallyCatchesOne(t *testing.T) {
	dir := t.TempDir()
	offending := filepath.Join(dir, "offender", "offender.go")
	if err := os.MkdirAll(filepath.Dir(offending), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	source := "package offender\n\nimport (\n\t_ \"" + enterpriseModule + "/licence\"\n\t_ \"strings\"\n)\n"
	if err := os.WriteFile(offending, []byte(source), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	// A module whose path merely starts with the same letters is not a
	// violation; the prefix is matched on a path boundary.
	innocent := filepath.Join(dir, "innocent", "innocent.go")
	if err := os.MkdirAll(filepath.Dir(innocent), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(innocent, []byte("package innocent\n\nimport _ \""+enterpriseModule+"-tools\"\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	got := scanImports(t, dir, func(p string) bool { return underModule(p, enterpriseModule) })
	if len(got) != 1 {
		t.Fatalf("the guard found %v, want exactly the one offending import", got)
	}
	if !strings.Contains(got[0].File, "offender") || got[0].Import != enterpriseModule+"/licence" {
		t.Errorf("the guard found %v, want the offending import in offender.go", got[0])
	}
}

// TestExtImportsNothingInternal keeps the public seam cheap to import. ext is
// what Hoplock Enterprise builds against; an internal import there would drag
// this module's implementation — its database driver, its HTTP stack — into
// every consumer that only wanted the interfaces.
//
// Its own tests are exempt from nothing here: they are scanned too, because an
// external test package in ext/ is still code in this directory that a reader
// will copy from.
func TestExtImportsNothingInternal(t *testing.T) {
	violations := scanImports(t, "ext", func(p string) bool {
		return underModule(p, modulePath+"/internal")
	})
	for _, v := range violations {
		t.Errorf("ext/%s imports %s: ext is interface-only, so that importing it costs a consumer "+
			"nothing but the interfaces (PLAN M15). Control's own implementations behind the seam "+
			"belong in internal/extdefault.", v.File, v.Import)
	}
}

// The south-bound listener and the revocation broker do not import the grant
// service (0016). The workflow poller learns a tenant when one of its proxies
// opens its event subscription, and that report is wired in internal/daemon by
// wrapping the stream the listener is handed: the authorize path gains nothing
// (M5), and the two packages a proxy talks to stay ignorant of grants. Tests are
// scanned too — a test that needs the grant service there is a test of wiring
// that lives somewhere else.
func grantServiceImportsFromTheSouth(t *testing.T, root string) []importViolation {
	t.Helper()
	var found []importViolation
	for _, dir := range []string{"internal/httpapi/south", "internal/revoke"} {
		path := filepath.Join(root, filepath.FromSlash(dir))
		if _, err := os.Stat(path); err != nil {
			continue
		}
		for _, v := range scanImports(t, path, func(p string) bool {
			return underModule(p, modulePath+"/internal/access")
		}) {
			v.File = dir + "/" + filepath.ToSlash(v.File)
			found = append(found, v)
		}
	}
	return found
}

func TestTheSouthBoundSideDoesNotImportTheGrantService(t *testing.T) {
	for _, v := range grantServiceImportsFromTheSouth(t, ".") {
		t.Errorf("%s imports %s: the poller learns a proxy's tenant through the event stream "+
			"internal/daemon wraps, so neither the south-bound listener nor the broker needs the "+
			"grant service (0016, M5).", v.File, v.Import)
	}
}

func TestTheGrantServiceGuardActuallyCatchesOne(t *testing.T) {
	dir := t.TempDir()
	for rel, pkg := range map[string]string{
		"internal/httpapi/south/x.go": "south",
		"internal/revoke/y_test.go":   "revoke_test",
	} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		source := "package " + pkg + "\n\nimport _ \"" + modulePath + "/internal/access\"\n"
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if got := grantServiceImportsFromTheSouth(t, dir); len(got) != 2 {
		t.Fatalf("the guard found %+v, want both planted imports", got)
	}
}

// phaseNumber matches a four-digit phase number as PLAN §10 and the prompt
// filenames spell one.
var phaseNumber = regexp.MustCompile(`\b0\d{3}\b`)

// TestEveryPhasePromisedByTheSeamIsARealPhase ties the extension catalogue to
// the delivery plan. Most points say Control's behaviour when nothing is
// registered is core code, and name the phase that builds it; a phase number
// that does not exist in PLAN §10 is a promise nobody is going to keep.
func TestEveryPhasePromisedByTheSeamIsARealPhase(t *testing.T) {
	plan := readFile(t, planPath)
	delivery := section(t, plan, "10.")

	known := make(map[string]bool)
	for _, row := range tableRows(delivery) {
		if len(row) == 0 {
			continue
		}
		if phaseNumber.MatchString(row[0]) {
			known[phaseNumber.FindString(row[0])] = true
		}
	}
	if len(known) == 0 {
		t.Fatal("no phase numbers found in PLAN §10; this guard is reading the wrong section")
	}

	for _, info := range ext.Points() {
		for _, n := range phaseNumber.FindAllString(info.ControlShips, -1) {
			if !known[n] {
				t.Errorf("%s says Control supplies it in phase %s, which is not in PLAN §10",
					info.Interface, n)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// server: one start-up path (0015)
// ---------------------------------------------------------------------------

// serverPackage is the public package a host binary starts Control with.
const serverPackage = modulePath + "/server"

// commandDir is hoplock-control's own directory: the one caller of server in
// this module.
const commandDir = "cmd/hoplock-control"

// serverImportsOutside reports every import of server under root that is not
// in hoplock-control's command or in server itself. The dependency runs host →
// server → internal, and never back: an internal package that imported server
// would be Control depending on its own façade.
func serverImportsOutside(t *testing.T, root string) []importViolation {
	t.Helper()
	var found []importViolation
	for _, v := range scanImports(t, root, func(p string) bool { return underModule(p, serverPackage) }) {
		file := filepath.ToSlash(v.File)
		if strings.HasPrefix(file, commandDir+"/") || strings.HasPrefix(file, "server/") {
			continue
		}
		found = append(found, v)
	}
	return found
}

// commandImportsBesideServer reports every import in hoplock-control's
// non-test files that is neither server nor the standard library. That is the
// test that there is one start-up path: a main that reached into internal/
// would be a second wiring, and the two would drift.
func commandImportsBesideServer(t *testing.T, root string) []importViolation {
	t.Helper()
	var found []importViolation
	for _, v := range scanImports(t, filepath.Join(root, commandDir), func(p string) bool {
		return p != serverPackage && !isStandardLibrary(p)
	}) {
		if !strings.HasSuffix(v.File, "_test.go") {
			found = append(found, v)
		}
	}
	return found
}

// isStandardLibrary reports whether an import path is the standard library's:
// its first element has no dot, which no module path may lack.
func isStandardLibrary(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return !strings.Contains(first, ".")
}

func TestServerIsImportedOnlyByTheCommand(t *testing.T) {
	for _, v := range serverImportsOutside(t, ".") {
		t.Errorf("%s imports %s: server is the façade a HOST starts Control with, and nothing in this "+
			"module but %s depends on it (PLAN M15). Code behind it belongs in internal/daemon.",
			v.File, v.Import, commandDir)
	}
}

func TestExtImportsNothingFromServer(t *testing.T) {
	violations := scanImports(t, "ext", func(p string) bool { return underModule(p, serverPackage) })
	for _, v := range violations {
		t.Errorf("ext/%s imports %s: ext is interface-only and cheap to import (PLAN M15); a host that "+
			"only implements an extension must not pull in the server.", v.File, v.Import)
	}
}

func TestTheCommandImportsServerAndTheStandardLibraryOnly(t *testing.T) {
	for _, v := range commandImportsBesideServer(t, ".") {
		t.Errorf("%s/%s imports %s: hoplock-control is one call to server.Main, so that it and a host "+
			"binary start Control the same way. Wiring added here is wiring a host does not get.",
			commandDir, v.File, v.Import)
	}
}

// The three guards above, proven against a throwaway tree, in the style of
// TestTheImportGuardActuallyCatchesOne: a guard that has never been shown to
// fire is a guard nobody has tested.
func TestTheServerGuardsActuallyCatchOne(t *testing.T) {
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
	imports := func(pkg string, paths ...string) string {
		s := "package " + pkg + "\n\nimport (\n"
		for _, p := range paths {
			s += "\t_ \"" + p + "\"\n"
		}
		return s + ")\n"
	}

	write("internal/daemon/back.go", imports("daemon", serverPackage))
	write("ext/host.go", imports("ext", serverPackage+"/sub"))
	write(commandDir+"/main.go", imports("main", serverPackage, "os", modulePath+"/internal/daemon", "golang.org/x/sys/unix"))
	write(commandDir+"/main_test.go", imports("main", modulePath+"/internal/store"))
	write("server/server_test.go", imports("server_test", serverPackage))

	got := serverImportsOutside(t, dir)
	var files []string
	for _, v := range got {
		files = append(files, filepath.ToSlash(v.File))
	}
	sort.Strings(files)
	if want := []string{"ext/host.go", "internal/daemon/back.go"}; !slices.Equal(files, want) {
		t.Errorf("the server-import guard found %v, want %v: the command and server's own tests are allowed", files, want)
	}

	if got := scanImports(t, filepath.Join(dir, "ext"), func(p string) bool { return underModule(p, serverPackage) }); len(got) != 1 {
		t.Errorf("the ext guard found %v, want the one import of server", got)
	}

	var beside []string
	for _, v := range commandImportsBesideServer(t, dir) {
		beside = append(beside, v.Import)
	}
	if want := []string{"github.com/hoplock/control/internal/daemon", "golang.org/x/sys/unix"}; !slices.Equal(beside, want) {
		t.Errorf("the command guard found %v, want %v: server, the standard library and test files are allowed", beside, want)
	}
}

// THE SET A CROSS-TENANT READ COVERS IS RESOLVED IN ONE PLACE (M24).
//
// `identity.Principal.TenantsWith` is the one question about a principal's
// scope whose answer is a set of tenants. A handler that could ask it would be
// a handler that chose what an aggregate covers, which is the missing filter
// M18 exists to rule out — so it has exactly one caller, the north-bound
// middleware, and this is the same kind of check as the south-bound one that
// fails if a third function can build a 401. Its own package's tests are the
// only other place allowed to name it.

// tenantSetResolver is the one file that may resolve a cross-tenant set.
const tenantSetResolver = "internal/httpapi/north/middleware.go"

// referencesTo walks every Go file under root and returns each place a
// selector names a method or field called name, as "file:line" with the file
// relative to root. A method value is a reference as much as a call is. The
// test files directly in exemptTests (relative to root) are skipped.
func referencesTo(t *testing.T, root, name, exemptTests string) []string {
	t.Helper()
	var found []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, "_test.go") && filepath.ToSlash(filepath.Dir(rel)) == exemptTests {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == name {
				found = append(found, rel+":"+strconv.Itoa(fset.Position(sel.Pos()).Line))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(found)
	return found
}

func TestOnlyTheMiddlewareResolvesACrossTenantSet(t *testing.T) {
	refs := referencesTo(t, ".", "TenantsWith", "internal/identity")
	if len(refs) != 1 || !strings.HasPrefix(refs[0], tenantSetResolver+":") {
		t.Fatalf("TenantsWith is referenced at %v, want exactly once, in %s.\n\n"+
			"The set a cross-tenant read covers is resolved by the middleware and handed to the "+
			"handler, which never chooses it (M24, M18). A handler that needs the set reads "+
			"north.TenantsFrom, or server.Caller.Tenants for a host.",
			refs, tenantSetResolver)
	}
}

func TestTheTenantSetGuardActuallyCatchesOne(t *testing.T) {
	dir := t.TempDir()
	for rel, pkg := range map[string]string{
		tenantSetResolver:                     "north",
		"internal/httpapi/north/report.go":    "north",
		"internal/identity/principal_test.go": "identity_test",
		"internal/identity/principal.go":      "identity",
	} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		source := "package " + pkg + "\n\nfunc f(p interface{ TenantsWith(string) []string }) { _ = p.TenantsWith(\"audit:read\") }\n"
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	got := referencesTo(t, dir, "TenantsWith", "internal/identity")
	want := []string{
		"internal/httpapi/north/middleware.go:3",
		"internal/httpapi/north/report.go:3",
		"internal/identity/principal.go:3",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the guard found %v, want %v: only the identity package's tests are exempt", got, want)
	}
}

// ---------------------------------------------------------------------------
// the fleet's size reaches a host projected, never whole (0076)
// ---------------------------------------------------------------------------
//
// The enrolled count is every tenant's. A host is handed it through
// server.ReadFleetSize, projected onto the tenants its request covers (M18,
// M24), and whole only on the context the daemon hands Options.Started, which
// no request reaches. Three names carry that, and each has the callers it may
// have and no others:
//
//   - store's EnrolledProxiesByTenant, the one read of tenant-owned rows that
//     names no tenant, is read by internal/instance alone, which caches it;
//   - instance's CountEnrolled, the whole count, is asked by north's
//     projection alone, so neither north's handlers nor server can hand a
//     handler the count unprojected;
//   - north's WithDeploymentFleetSize, the whole count's reader, is built by
//     the daemon alone, on Started's context.

// fleetSizeGuards are those three: the name, where it may be referenced, and
// the directory whose tests are exempt.
var fleetSizeGuards = []struct {
	name        string
	allowed     func(file string) bool
	exemptTests string
	why         string
}{
	{
		name: "EnrolledProxiesByTenant",
		allowed: func(f string) bool {
			return strings.HasPrefix(f, "internal/instance/") && !strings.HasSuffix(f, "_test.go")
		},
		exemptTests: "internal/store",
		why:         "it reads every tenant's rows; internal/instance caches it and nothing else reads it (M12, M18)",
	},
	{
		name:        "CountEnrolled",
		allowed:     func(f string) bool { return f == "internal/httpapi/north/fleetsize.go" },
		exemptTests: "internal/instance",
		why:         "it is every tenant's count; north's projection is the only way a host reaches it (M18, M24)",
	},
	{
		name:        "WithDeploymentFleetSize",
		allowed:     func(f string) bool { return f == "internal/daemon/serve.go" },
		exemptTests: "internal/httpapi/north",
		why:         "it hands out every tenant's count; only the daemon's hand-over to Options.Started may carry it",
	},
}

func checkFleetSizeGuards(t *testing.T, root string) []string {
	t.Helper()
	var bad []string
	for _, g := range fleetSizeGuards {
		for _, ref := range referencesTo(t, root, g.name, g.exemptTests) {
			file, _, _ := strings.Cut(ref, ":")
			if !g.allowed(file) {
				bad = append(bad, g.name+" at "+ref+": "+g.why)
			}
		}
	}
	sort.Strings(bad)
	return bad
}

func TestTheFleetsSizeReachesAHostProjectedOnly(t *testing.T) {
	if bad := checkFleetSizeGuards(t, "."); len(bad) > 0 {
		t.Fatalf("the enrolled count is reached where it may not be:\n  %s", strings.Join(bad, "\n  "))
	}
	// And each guard is guarding something: every name has its caller.
	for _, g := range fleetSizeGuards {
		if refs := referencesTo(t, ".", g.name, g.exemptTests); len(refs) == 0 {
			t.Errorf("%s is referenced nowhere, so its guard holds nothing", g.name)
		}
	}
}

func TestTheFleetSizeGuardsActuallyCatchOne(t *testing.T) {
	dir := t.TempDir()
	for rel, src := range map[string]string{
		// Allowed.
		"internal/instance/enrolled.go":       "package instance\n\nfunc f(s interface{ EnrolledProxiesByTenant() }) { s.EnrolledProxiesByTenant() }\n",
		"internal/store/enrolled_test.go":     "package store_test\n\nfunc f(s interface{ EnrolledProxiesByTenant() }) { s.EnrolledProxiesByTenant() }\n",
		"internal/httpapi/north/fleetsize.go": "package north\n\nfunc f(c interface{ CountEnrolled() }) { c.CountEnrolled() }\n",
		"internal/daemon/serve.go":            "package daemon\n\nimport \"x/north\"\n\nfunc f() { north.WithDeploymentFleetSize() }\n",
		// Each one a handler could be handed the whole count through.
		"internal/httpapi/north/instance.go": "package north\n\nfunc f(c interface{ CountEnrolled() }) { c.CountEnrolled() }\n",
		"server/fleet.go":                    "package server\n\nimport \"x/north\"\n\nfunc f() { north.WithDeploymentFleetSize() }\n",
		"internal/fleet/summary.go":          "package fleet\n\nfunc f(s interface{ EnrolledProxiesByTenant() }) { s.EnrolledProxiesByTenant() }\n",
		"internal/instance/enrolled_test.go": "package instance\n\nfunc f(s interface{ EnrolledProxiesByTenant() }) { s.EnrolledProxiesByTenant() }\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	var got []string
	for _, b := range checkFleetSizeGuards(t, dir) {
		name, rest, _ := strings.Cut(b, " at ")
		file, _, _ := strings.Cut(rest, ":")
		got = append(got, name+" "+file)
	}
	want := []string{
		"CountEnrolled internal/httpapi/north/instance.go",
		"EnrolledProxiesByTenant internal/fleet/summary.go",
		"EnrolledProxiesByTenant internal/instance/enrolled_test.go",
		"WithDeploymentFleetSize server/fleet.go",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the guards found %v, want %v", got, want)
	}
}
