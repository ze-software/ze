// VALIDATES: spec-ospf-ext-14 AC-22, A-7, R-6 -- the read-only opaque (IPv4) and OSPFv3
// (IPv6) database web views dispatch the right read-only `show` command and render JSON; NO
// OSPF web route, and no ospfHandlers method, dispatches or names an inject command
// (injection is CLI + authz only).
// PREVENTS: a remote LSDB-write path via the web, or a database view that dispatches the
// wrong command.
package web

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestOSPFOpaqueWebView(t *testing.T) {
	var got string
	h := &ospfHandlers{Dispatch: fakeOSPFDispatch(`{"areas":[],"as-external":[]}`, &got)}
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/ospf/database/opaque?format=json", http.NoBody)
	rec := httptest.NewRecorder()
	h.handleOSPFOpaqueDatabase()(rec, req)

	if got != "show ospf database | limit type opaque-area" {
		t.Errorf("dispatched %q, want 'show ospf database | limit type opaque-area'", got)
	}
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestOSPFv3DatabaseWebView(t *testing.T) {
	var got string
	h := &ospfHandlers{Dispatch: fakeOSPFDispatch(`[{"address-family":"ipv6-unicast","lsas":[]}]`, &got)}
	req := httptest.NewRequestWithContext(t.Context(), "GET", "/ospfv3/database?format=json", http.NoBody)
	rec := httptest.NewRecorder()
	h.handleOSPFv3Database()(rec, req)

	if got != "show ospf ipv6 database" {
		t.Errorf("dispatched %q, want 'show ospf ipv6 database'", got)
	}
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

// TestNoInjectWebRoute / TestNoV3InjectWebRoute: no OSPF web route is an inject/origination
// route. The handlers are unexported, so reflection cannot enumerate them; the assertion reads
// the two producers directly instead. The package source (go/ast) yields EVERY method declared
// on ospfHandlers, exported or not, and every WebRoute literal whose Build calls one of its
// route builders. The route registry (RegisteredWebRoutes, which the hub serves) yields every
// registered OSPF route, each of which is built and driven. A future inject handler, method or
// route is caught automatically -- there is no hand-maintained allow-list a new one could slip
// past.
func TestNoInjectWebRoute(t *testing.T) {
	assertNoInjectDispatch(t)
}

func TestNoV3InjectWebRoute(t *testing.T) {
	assertNoInjectDispatch(t)
}

// ospfHandlersType is the receiver type whose methods build the OSPF web handlers.
const ospfHandlersType = "ospfHandlers"

// assertNoInjectDispatch asserts, from the package source, that (1) no ospfHandlers method NAME
// looks like an inject/origination route, (2) every route builder (zero args, returns
// http.HandlerFunc) is wired by at least one WebRoute Build and is referenced nowhere else, so
// the registry is the only path to the web; then, from the registry, that every OSPF route
// (one the source wires to a builder, or one whose path names ospf) is a GET read route behind
// WrapAuth, names no inject/origination, and when built and driven dispatches a read-only
// `show` command. A pre-canceled request context makes the SSE stream handlers push their
// single initial snapshot and then return instead of streaming forever.
func assertNoInjectDispatch(t *testing.T) {
	t.Helper()
	src := parsePackageSource(t)
	builders := ospfRouteBuilders(t, src)
	sourcePatterns := ospfBuilderPatterns(t, src, builders)

	var got string
	deps := RouteDeps{Dispatch: fakeOSPFDispatch(`[]`, &got)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	driven := make(map[string]bool)
	for _, route := range RegisteredWebRoutes() {
		method, path, hasMethod := strings.Cut(route.Pattern, " ")
		if !hasMethod {
			path = route.Pattern
		}
		if !sourcePatterns[route.Pattern] && !strings.Contains(strings.ToLower(path), "ospf") {
			continue
		}
		if namesInjection(route.Pattern) {
			t.Errorf("web route %q names inject/origination -- it must never be a web route", route.Pattern)
		}
		if method != http.MethodGet {
			t.Errorf("OSPF web route %q is not a GET route -- only read-only views are served", route.Pattern)
		}
		if route.Wrap != WrapAuth {
			t.Errorf("OSPF web route %q is not wrapped as a read route (WrapAuth)", route.Pattern)
		}

		handler := route.Build(deps)
		if handler == nil {
			t.Errorf("OSPF web route %q built a nil handler", route.Pattern)
			continue
		}
		got = ""
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path+"?format=json", http.NoBody)
		handler.ServeHTTP(httptest.NewRecorder(), req)
		if strings.Contains(got, "inject") {
			t.Errorf("web route %q dispatched an inject command: %q", route.Pattern, got)
		}
		if !strings.HasPrefix(got, "show ") {
			t.Errorf("web route %q dispatched %q, want a read-only `show` command", route.Pattern, got)
		}
		driven[route.Pattern] = true
	}

	for pattern := range sourcePatterns {
		if !driven[pattern] {
			t.Errorf("WebRoute %q wires an ospfHandlers builder in the source but is not in the registry", pattern)
		}
	}
	// Guard against the walk silently matching nothing (e.g. the routes are renamed or
	// unregistered): at least the known read-only views must be driven.
	if len(driven) == 0 {
		t.Fatal("no OSPF web route was driven; the registry walk matched nothing")
	}
}

// packageSource is the parsed non-test Go source of this package.
type packageSource struct {
	fset  *token.FileSet
	files []*ast.File
}

// parsePackageSource parses every non-test .go file of the package under test. go test runs
// with the package directory as its working directory.
func parsePackageSource(t *testing.T) packageSource {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	src := packageSource{fset: token.NewFileSet()}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(src.fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		src.files = append(src.files, file)
	}
	return src
}

// ospfRouteBuilders returns the route-builder methods of ospfHandlers (zero args, returns
// http.HandlerFunc). It fails when ANY ospfHandlers method, of any shape and exported or not,
// is named like an inject/origination route, and when no route builder is found at all.
func ospfRouteBuilders(t *testing.T, src packageSource) map[string]bool {
	t.Helper()
	methods := 0
	builders := make(map[string]bool)
	for _, file := range src.files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if !isOSPFHandlersMethod(fn) {
				continue
			}
			methods++
			// Durability: injection/origination must never be exposed as a web handler, whether
			// or not it is driveable below.
			if namesInjection(fn.Name.Name) {
				t.Errorf("%s: ospfHandlers declares method %q -- inject/origination must never be a web route",
					src.fset.Position(fn.Pos()), fn.Name.Name)
			}
			if isHandlerFuncBuilder(fn) {
				builders[fn.Name.Name] = true
			}
		}
	}
	// Guard against the source walk silently matching nothing (e.g. the type is renamed or its
	// builders change signature).
	if methods == 0 {
		t.Fatalf("no %s methods were found in the package source", ospfHandlersType)
	}
	if len(builders) == 0 {
		t.Fatalf("no %s route-builder methods (func() http.HandlerFunc) were found in the package source", ospfHandlersType)
	}
	return builders
}

// ospfBuilderPatterns returns the Pattern of every WebRoute literal whose Build references an
// ospfHandlers route builder. It fails when a builder is wired by no WebRoute, when a builder
// is referenced outside a WebRoute Build (a web path the registry walk would not drive), and
// when a wiring WebRoute's Pattern is not a string literal.
func ospfBuilderPatterns(t *testing.T, src packageSource, builders map[string]bool) map[string]bool {
	t.Helper()
	patterns := make(map[string]bool)
	wired := make(map[*ast.SelectorExpr]bool)
	wiredBuilders := make(map[string]bool)
	for _, file := range src.files {
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if !isWebRouteLiteral(lit) {
				return true
			}
			pattern, build := webRouteFields(lit)
			if build == nil {
				return true
			}
			ast.Inspect(build, func(inner ast.Node) bool {
				sel, ok := inner.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if !builders[sel.Sel.Name] {
					return true
				}
				if pattern == "" {
					t.Errorf("%s: WebRoute wires %s.%s but its Pattern is not a string literal",
						src.fset.Position(lit.Pos()), ospfHandlersType, sel.Sel.Name)
				}
				wired[sel] = true
				wiredBuilders[sel.Sel.Name] = true
				patterns[pattern] = true
				return true
			})
			return true
		})
	}
	for _, file := range src.files {
		ast.Inspect(file, func(node ast.Node) bool {
			sel, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if !builders[sel.Sel.Name] {
				return true
			}
			if !wired[sel] {
				t.Errorf("%s: %s.%s is referenced outside a WebRoute Build, a web path the registry walk does not drive",
					src.fset.Position(sel.Pos()), ospfHandlersType, sel.Sel.Name)
			}
			return true
		})
	}
	for name := range builders {
		if !wiredBuilders[name] {
			t.Errorf("%s.%s is wired by no WebRoute Build, so no route drives it", ospfHandlersType, name)
		}
	}
	return patterns
}

// isOSPFHandlersMethod reports whether fn is a method on ospfHandlers or *ospfHandlers.
func isOSPFHandlersMethod(fn *ast.FuncDecl) bool {
	if fn.Recv.NumFields() != 1 {
		return false
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	ident, ok := recv.(*ast.Ident)
	return ok && ident.Name == ospfHandlersType
}

// isHandlerFuncBuilder reports whether fn takes no arguments and returns one http.HandlerFunc.
func isHandlerFuncBuilder(fn *ast.FuncDecl) bool {
	if fn.Type.Params.NumFields() != 0 {
		return false
	}
	if fn.Type.Results.NumFields() != 1 {
		return false
	}
	sel, ok := fn.Type.Results.List[0].Type.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "http" && sel.Sel.Name == "HandlerFunc"
}

// isWebRouteLiteral reports whether lit is a WebRoute composite literal.
func isWebRouteLiteral(lit *ast.CompositeLit) bool {
	ident, ok := lit.Type.(*ast.Ident)
	return ok && ident.Name == "WebRoute"
}

// webRouteFields returns the Pattern string literal (empty when it is not a string literal)
// and the Build expression (nil when absent) of a WebRoute literal.
func webRouteFields(lit *ast.CompositeLit) (pattern string, build ast.Expr) {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Pattern":
			basic, ok := kv.Value.(*ast.BasicLit)
			if !ok {
				continue
			}
			if basic.Kind != token.STRING {
				continue
			}
			unquoted, err := strconv.Unquote(basic.Value)
			if err != nil {
				continue
			}
			pattern = unquoted
		case "Build":
			build = kv.Value
		}
	}
	return pattern, build
}

// namesInjection reports whether name reads as an inject/origination route or handler.
func namesInjection(name string) bool {
	lname := strings.ToLower(name)
	return strings.Contains(lname, "inject") || strings.Contains(lname, "originate")
}
