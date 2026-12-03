// Design: docs/architecture/api/process-protocol.md -- whole-tree pre-Stage-1 runner inertness guards
// Related: all_test.go -- composition-root registration invariants
// Related: ../../../pkg/plugin/sdk/sdk.go -- 5-stage startup protocol (Stage 1 declare-registration)

package all

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	pluginimports "github.com/ze-software/ze/internal/le/plugin/imports"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// delegationDepthBound bounds same-package RunEngine delegation chains
	// (for example runRouteReflector -> serveRouteReflector).
	delegationDepthBound = 4

	// helperDepthBound bounds same-package helper descent before p.Run
	// (for example runOSPFEngine -> wireV4Engine -> newEngine -> newEngineWithCodecAF -> initSPF).
	helperDepthBound = 4

	// stage1RunnerDeadline bounds how long a single runner may take to exit
	// after Stage 1 is rejected.
	stage1RunnerDeadline = 5 * time.Second

	// stage1GoroutineWait bounds how long the runtime guard waits for pipe
	// teardown goroutines to unwind after a runner returns.
	stage1GoroutineWait = 500 * time.Millisecond

	// stage1GoroutinePoll is the poll interval while waiting for goroutines
	// to unwind after a runner returns.
	stage1GoroutinePoll = 5 * time.Millisecond

	registryImportPath = "github.com/ze-software/ze/internal/component/plugin/registry"

	callMethodStart        = "Start"
	callMethodStartLower   = "start"
	callMethodStop         = "Stop"
	callMethodStopLower    = "stop"
	callMethodStore        = "Store"
	callMethodSwap         = "Swap"
	callMethodCAS          = "CompareAndSwap"
	callMethodCloseBackend = "CloseBackend"
	callMethodSubscribe    = "Subscribe"
	callMethodRun          = "Run"
	callMethodGo           = "Go"
	identNil               = "nil"
)

// inertnessViolation records one static pre-Stage-1 side effect or unguarded
// global teardown found in a product RunEngine body.
type inertnessViolation struct {
	plugin string
	pos    string
	reason string
}

// runnerPkg holds parsed non-test Go files for one package directory so the
// AST checker can resolve delegation chains, build-tagged helper variants, and
// package-level global variables.
type runnerPkg struct {
	dir     string
	fset    *token.FileSet
	files   []*ast.File
	funcs   map[string][]*ast.FuncDecl
	methods map[string][]*ast.FuncDecl
	pkgVars map[string]bool
	consts  map[string]string
}

// discoveredRunner is one product registry.Registration with a RunEngine field.
type discoveredRunner struct {
	plugin string
	pkg    *runnerPkg
	expr   ast.Expr
	pos    token.Position
}

// stage1ProbeResult reports what the server side of net.Pipe observed before
// rejecting Stage 1.
type stage1ProbeResult struct {
	sawStage1 bool
	method    string
	err       error
}

// TestNoRunnerHasPreStage1SideEffectsAST statically audits every product
// RunEngine registration in the repository to verify no side effects or
// unguarded global/host teardowns execute before (*sdk.Plugin).Run Stage 1.
//
// VALIDATES: AC-3 -- every compiled-in product plugin runner is statically
// inert before (*sdk.Plugin).Run sends Stage 1 declare-registration, with zero
// hardcoded plugin lists.
// PREVENTS: Introducing pre-Stage-1 goroutine launches, EventBus/rate-tracker
// subscriptions, locrib.Default() singleton allocations, kernel/host calls, or
// unconditional global-clearing defers in any existing or future plugin runner.
func TestNoRunnerHasPreStage1SideEffectsAST(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find checkout root: %v", err)
	}

	runners, err := discoverProductRunners(root)
	if err != nil {
		t.Fatalf("discover product runners: %v", err)
	}

	minExpected := len(registry.All())
	if len(runners) < minExpected {
		t.Fatalf("discovered %d product runners, fewer than linked registry count %d; check search roots",
			len(runners), minExpected)
	}

	var violations []inertnessViolation
	for _, r := range runners {
		violations = append(violations, checkDiscoveredRunner(r)...)
	}

	for _, v := range violations {
		t.Errorf("plugin %q (%s): %s", v.plugin, v.pos, v.reason)
	}
}

// TestASTInertnessDetectorCatchesSeededViolations verifies the AST analyzer
// catches each prohibited pre-Stage-1 pattern and accepts clean runners.
//
// VALIDATES: AC-3 -- the static guard is non-vacuous and discriminates between
// clean runners (pure setup, OnConfigure/OnStarted callbacks, guarded defers,
// inline stubs) and seeded pre-Stage-1 violations.
// PREVENTS: A silent AST matcher regression that passes everything.
func TestASTInertnessDetectorCatchesSeededViolations(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantMatch string
	}{
		{
			name: "clean runner with callbacks and guarded defer",
			src: `package sample
import (
	"context"
	"net"
	"sync/atomic"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
var activeStore atomic.Pointer[int]
func init() { _ = registry.Register(registry.Registration{Name: "clean-sample", RunEngine: runClean}) }
func runClean(conn net.Conn) int {
	p := sdk.NewWithConn("clean-sample", conn)
	defer func() { _ = p.Close() }()
	var mine *int
	initialized := false
	defer func() {
		if !initialized {
			return
		}
		if mine != nil {
			activeStore.CompareAndSwap(mine, nil)
		}
	}()
	p.OnConfigure(func(_ []sdk.ConfigSection) error {
		initialized = true
		v := 1
		mine = &v
		activeStore.Store(mine)
		return nil
	})
	p.OnStarted(func(context.Context) error {
		go func() {}()
		return nil
	})
	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{}); err != nil {
		return 1
	}
	return 0
}
`,
		},
		{
			name: "clean inline stub returning 0",
			src: `package sample
import (
	"net"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)
func init() { _ = registry.Register(registry.Registration{Name: "stub-sample", RunEngine: func(_ net.Conn) int { return 0 }}) }
`,
		},
		{
			name: "seeded goroutine launch before Run",
			src: `package sample
import (
	"context"
	"net"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
func init() { _ = registry.Register(registry.Registration{Name: "bad-go", RunEngine: runBad}) }
func runBad(conn net.Conn) int {
	p := sdk.NewWithConn("bad-go", conn)
	go func() {}()
	_ = p.Run(context.Background(), &sdk.Registration{})
	return 0
}
`,
			wantMatch: "goroutine launch",
		},
		{
			name: "seeded locrib.Default before Run",
			src: `package sample
import (
	"context"
	"net"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
func init() { _ = registry.Register(registry.Registration{Name: "bad-locrib", RunEngine: runBad}) }
func runBad(conn net.Conn) int {
	p := sdk.NewWithConn("bad-locrib", conn)
	_ = locrib.Default()
	_ = p.Run(context.Background(), &sdk.Registration{})
	return 0
}
`,
			wantMatch: "locrib.Default",
		},
		{
			name: "seeded EventBus Subscribe before Run",
			src: `package sample
import (
	"context"
	"net"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
func init() { _ = registry.Register(registry.Registration{Name: "bad-sub", RunEngine: runBad}) }
func runBad(conn net.Conn) int {
	p := sdk.NewWithConn("bad-sub", conn)
	unsub := bus.Subscribe("ns", "ev", func(any) {})
	defer unsub()
	_ = p.Run(context.Background(), &sdk.Registration{})
	return 0
}
`,
			wantMatch: "Subscribe",
		},
		{
			name: "seeded unconditional defer Store(nil)",
			src: `package sample
import (
	"context"
	"net"
	"sync/atomic"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
var activeStore atomic.Pointer[int]
func init() { _ = registry.Register(registry.Registration{Name: "bad-defer", RunEngine: runBad}) }
func runBad(conn net.Conn) int {
	p := sdk.NewWithConn("bad-defer", conn)
	defer activeStore.Store(nil)
	_ = p.Run(context.Background(), &sdk.Registration{})
	return 0
}
`,
			wantMatch: "activeStore.Store(nil)",
		},
		{
			name: "seeded helper indirect netlink.NewHandle",
			src: `package sample
import (
	"context"
	"net"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)
func init() { _ = registry.Register(registry.Registration{Name: "bad-helper", RunEngine: runBad}) }
func newBackend() any { return netlink.NewHandle() }
func runBad(conn net.Conn) int {
	p := sdk.NewWithConn("bad-helper", conn)
	_ = newBackend()
	_ = p.Run(context.Background(), &sdk.Registration{})
	return 0
}
`,
			wantMatch: "netlink.NewHandle",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			violations := checkInMemoryPackage(t, tc.src)
			if tc.wantMatch == "" {
				for _, v := range violations {
					t.Errorf("unexpected violation on clean case: %s (%s)", v.reason, v.pos)
				}
				return
			}
			if len(violations) == 0 {
				t.Fatalf("expected violation matching %q, got none", tc.wantMatch)
			}
			matched := false
			for _, v := range violations {
				if strings.Contains(v.reason, tc.wantMatch) {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("expected violation matching %q, got %v", tc.wantMatch, violations)
			}
		})
	}
}

// TestAllRunnersInertOnStage1Abort drives every compiled-in plugin's RunEngine
// to an immediate Stage 1 RPC rejection over a bridged net.Pipe and verifies
// clean exit and zero leaked goroutines.
//
// Note on locrib.Default(): internal/core/rib/locrib/default.go exposes no
// non-allocating observer (calling locrib.Default() allocates the singleton on
// first call), so pre-Stage-1 locrib.Default() usage is enforced statically by
// TestNoRunnerHasPreStage1SideEffectsAST and per-package unit tests rather than
// probing locrib.Default() here.
//
// VALIDATES: AC-1, AC-3 -- every registered plugin runner in registry.All()
// exits cleanly with exit code 1 (or 0/1 when exiting before Stage 1) and
// returns runtime.NumGoroutine() to baseline when Stage 1 is rejected.
// PREVENTS: Stage 1 startup aborts leaking background goroutines or hanging
// across any compiled-in plugin.
func TestAllRunnersInertOnStage1Abort(t *testing.T) {
	// Warm up Go's once-per-process os/signal.loop goroutine before measuring
	// per-runner goroutine baselines so the first runner calling sdk.SignalContext
	// does not appear to leak the runtime's permanent signal multiplexer.
	_, cancelWarmup := sdk.SignalContext()
	cancelWarmup()

	regs := registry.All()
	if len(regs) == 0 {
		t.Fatal("registry.All() returned no plugins; composition root is empty")
	}
	slices.SortFunc(regs, func(a, b *registry.Registration) int {
		return strings.Compare(a.Name, b.Name)
	})

	for _, reg := range regs {
		if reg.RunEngine == nil {
			continue
		}
		t.Run(reg.Name, func(t *testing.T) {
			verifyRunnerStage1Abort(t, reg)
		})
	}
}

// verifyRunnerStage1Abort runs one plugin's RunEngine over a bridged net.Pipe,
// rejects its Stage 1 declare-registration request, and checks exit code and
// goroutine count.
func verifyRunnerStage1Abort(t *testing.T, reg *registry.Registration) {
	t.Helper()

	baseline := runtime.NumGoroutine()
	serverConn, clientConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridged := rpc.NewBridgedConn(clientConn, bridge)

	defer func() {
		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // best-effort test cleanup
		_ = clientConn.Close() //nolint:errcheck // best-effort test cleanup
	}()

	stage1Ch := make(chan stage1ProbeResult, 1)
	var serverWG sync.WaitGroup
	serverWG.Go(func() {
		stage1Ch <- rejectStage1Request(serverConn, stage1RunnerDeadline)
	})

	exitCh := make(chan int, 1)
	var runnerWG sync.WaitGroup
	runnerWG.Go(func() {
		exitCh <- reg.RunEngine(bridged)
	})

	timer := time.NewTimer(stage1RunnerDeadline)
	defer timer.Stop()

	var exitCode int
	select {
	case exitCode = <-exitCh:
	case <-timer.C:
		bridge.CloseCallbacks()
		_ = serverConn.Close() //nolint:errcheck // force unblock timed-out runner
		_ = clientConn.Close() //nolint:errcheck // force unblock timed-out runner
		t.Fatalf("plugin %q: RunEngine did not exit within %v after Stage 1 abort", reg.Name, stage1RunnerDeadline)
	}

	// Ensure inline stubs that return without touching conn still unblock the
	// server reader goroutine promptly before measuring goroutines.
	bridge.CloseCallbacks()
	_ = serverConn.Close() //nolint:errcheck // unblock server reader on early exit
	_ = clientConn.Close() //nolint:errcheck // close client side after runner exit
	serverWG.Wait()
	runnerWG.Wait()

	probe := <-stage1Ch
	if probe.err != nil {
		t.Errorf("plugin %q: Stage 1 wire read/write failed: %v", reg.Name, probe.err)
	}
	if probe.sawStage1 {
		if exitCode != 1 {
			t.Errorf("plugin %q: exit code = %d after Stage 1 rejection, want 1", reg.Name, exitCode)
		}
	} else {
		if probe.method != "" {
			t.Errorf("plugin %q: first RPC method = %q, want %q", reg.Name, probe.method, rpc.MethodDeclareRegistration)
		}
		if exitCode != 0 && exitCode != 1 {
			t.Errorf("plugin %q: early-exit code = %d before Stage 1, want 0 or 1", reg.Name, exitCode)
		}
	}

	if leaked := waitForGoroutineBaseline(baseline, stage1GoroutineWait); leaked > 0 {
		t.Errorf("plugin %q: Stage 1 abort leaked %d goroutine(s) (baseline=%d, after=%d)",
			reg.Name, leaked, baseline, baseline+leaked)
	}
}

// rejectStage1Request reads the first newline-framed RPC request on conn and
// replies with a Stage 1 RPC error before closing conn. If the runner exits
// before sending a frame, it returns sawStage1=false with a nil error.
func rejectStage1Request(conn net.Conn, timeout time.Duration) stage1ProbeResult {
	_ = conn.SetDeadline(time.Now().Add(timeout)) //nolint:errcheck // net.Pipe supports deadlines; read/write reports failures
	line, err := rpc.NewFrameReader(conn).Read()
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
			return stage1ProbeResult{}
		}
		return stage1ProbeResult{err: err}
	}

	id, method, _, err := rpc.ParseLine(line)
	if err != nil {
		_ = conn.Close() //nolint:errcheck // teardown after malformed wire frame
		return stage1ProbeResult{err: fmt.Errorf("parse Stage 1 line: %w", err)}
	}

	errPayload := json.RawMessage(`{"code":"stage1-aborted","message":"stage 1 rejected by inertness test"}`)
	frame := rpc.FormatError(id, errPayload)
	writeErr := rpc.NewFrameWriter(conn).Write(frame)
	_ = conn.Close() //nolint:errcheck // teardown after Stage 1 rejection
	if writeErr != nil {
		if !errors.Is(writeErr, net.ErrClosed) && !errors.Is(writeErr, io.ErrClosedPipe) {
			return stage1ProbeResult{
				sawStage1: method == rpc.MethodDeclareRegistration,
				method:    method,
				err:       writeErr,
			}
		}
	}

	return stage1ProbeResult{
		sawStage1: method == rpc.MethodDeclareRegistration,
		method:    method,
	}
}

// waitForGoroutineBaseline polls runtime.NumGoroutine until it drops to or
// below baseline or wait expires, returning the remaining excess count (0 if
// clean).
func waitForGoroutineBaseline(baseline int, wait time.Duration) int {
	if runtime.NumGoroutine() <= baseline {
		return 0
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(stage1GoroutinePoll)
	defer ticker.Stop()
	for {
		runtime.Gosched()
		if cur := runtime.NumGoroutine(); cur <= baseline {
			return 0
		}
		select {
		case <-deadline.C:
			cur := runtime.NumGoroutine()
			if cur <= baseline {
				return 0
			}
			return cur - baseline
		case <-ticker.C:
		}
	}
}

// discoverProductRunners scans every directory under pluginimports.PluginSearchRoots()
// and internal/component for non-test Go files declaring registry.Registration
// literals with a RunEngine field.
func discoverProductRunners(root string) ([]discoveredRunner, error) {
	roots := append(pluginimports.PluginSearchRoots(), "internal/component")
	dirs := make(map[string]bool)
	for _, rel := range roots {
		abs := filepath.Join(root, rel)
		info, err := os.Stat(abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("stat search root %s: %w", rel, err)
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == "testdata" || name == "vendor" || name == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			if strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			dirs[filepath.Dir(path)] = true
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk %s: %w", rel, err)
		}
	}

	sortedDirs := make([]string, 0, len(dirs))
	for dir := range dirs {
		sortedDirs = append(sortedDirs, dir)
	}
	slices.Sort(sortedDirs)

	var runners []discoveredRunner
	for _, dir := range sortedDirs {
		pkg, ok, err := parseRunnerPkg(dir)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		runners = append(runners, findRunnersInPkg(pkg)...)
	}
	return runners, nil
}

// parseRunnerPkg parses all non-test Go files in dir when at least one file
// imports the plugin registry package. Returns ok=false for directories that
// do not import the plugin registry.
func parseRunnerPkg(dir string) (*runnerPkg, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, fmt.Errorf("read dir %s: %w", dir, err)
	}
	var goFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		goFiles = append(goFiles, filepath.Join(dir, name))
	}
	if len(goFiles) == 0 {
		return nil, false, nil
	}

	fset := token.NewFileSet()
	importsRegistry := false
	parsed := make([]*ast.File, 0, len(goFiles))
	for _, path := range goFiles {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil, false, fmt.Errorf("parse %s: %w", path, err)
		}
		parsed = append(parsed, f)
		if registryAlias(f) != "" {
			importsRegistry = true
		}
	}
	if !importsRegistry {
		return nil, false, nil
	}

	return indexRunnerPkg(dir, fset, parsed), true, nil
}

// checkInMemoryPackage parses src as a single-file package and runs the AST
// inertness checker over any RunEngine registrations it declares.
func checkInMemoryPackage(t *testing.T, src string) []inertnessViolation {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse seeded source: %v", err)
	}
	pkg := indexRunnerPkg("sample", fset, []*ast.File{f})
	runners := findRunnersInPkg(pkg)
	if len(runners) == 0 {
		t.Fatal("seeded source declared no RunEngine registration")
	}
	var violations []inertnessViolation
	for _, r := range runners {
		violations = append(violations, checkDiscoveredRunner(r)...)
	}
	return violations
}

// indexRunnerPkg builds the function, method, var, and const indexes for a
// parsed package directory.
func indexRunnerPkg(dir string, fset *token.FileSet, files []*ast.File) *runnerPkg {
	pkg := &runnerPkg{
		dir:     dir,
		fset:    fset,
		files:   files,
		funcs:   make(map[string][]*ast.FuncDecl),
		methods: make(map[string][]*ast.FuncDecl),
		pkgVars: make(map[string]bool),
		consts:  make(map[string]string),
	}
	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					pkg.funcs[d.Name.Name] = append(pkg.funcs[d.Name.Name], d)
				} else {
					pkg.methods[d.Name.Name] = append(pkg.methods[d.Name.Name], d)
				}
			case *ast.GenDecl:
				indexGenDecl(pkg, d)
			}
		}
	}
	return pkg
}

func indexGenDecl(pkg *runnerPkg, d *ast.GenDecl) {
	// Only var and const declarations introduce package globals or string constants.
	//exhaustive:ignore
	switch d.Tok {
	case token.VAR:
		for _, spec := range d.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range vs.Names {
				if name.Name != "_" {
					pkg.pkgVars[name.Name] = true
				}
			}
		}
	case token.CONST:
		for _, spec := range d.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				if lit.Kind != token.STRING {
					continue
				}
				if unquoted, err := strconv.Unquote(lit.Value); err == nil {
					pkg.consts[name.Name] = unquoted
				}
			}
		}
	case token.IMPORT, token.TYPE:
	default:
	}
}

func registryAlias(f *ast.File) string {
	for _, imp := range f.Imports {
		unquoted, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if unquoted != registryImportPath {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		return "registry"
	}
	return ""
}

func findRunnersInPkg(pkg *runnerPkg) []discoveredRunner {
	var out []discoveredRunner
	for _, f := range pkg.files {
		alias := registryAlias(f)
		if alias == "" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if !isRegistrationType(cl.Type, alias) {
				return true
			}
			var runExpr ast.Expr
			var nameExpr ast.Expr
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				switch key.Name {
				case "RunEngine":
					runExpr = kv.Value
				case "Name":
					nameExpr = kv.Value
				}
			}
			if runExpr == nil {
				return true
			}
			pluginName := resolvePluginName(pkg, nameExpr)
			out = append(out, discoveredRunner{
				plugin: pluginName,
				pkg:    pkg,
				expr:   runExpr,
				pos:    pkg.fset.Position(cl.Pos()),
			})
			return true
		})
	}
	return out
}

func isRegistrationType(expr ast.Expr, alias string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return pkgIdent.Name == alias && sel.Sel.Name == "Registration"
}

func resolvePluginName(pkg *runnerPkg, expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil {
				return s
			}
		}
	case *ast.Ident:
		if s, ok := pkg.consts[v.Name]; ok {
			return s
		}
	}
	return filepath.Base(pkg.dir)
}

func checkDiscoveredRunner(r discoveredRunner) []inertnessViolation {
	checker := &runnerASTChecker{
		plugin: r.plugin,
		pkg:    r.pkg,
	}
	switch fn := r.expr.(type) {
	case *ast.FuncLit:
		checker.checkRunnerBody(nil, fn.Type, fn.Body, 0, make(map[string]bool))
	case *ast.Ident:
		decls := r.pkg.funcs[fn.Name]
		if len(decls) == 0 {
			checker.add(fn.Pos(), fmt.Sprintf("could not resolve RunEngine symbol %q in package", fn.Name))
			return checker.violations
		}
		for _, d := range decls {
			visited := map[string]bool{d.Name.Name: true}
			checker.checkRunnerBody(d.Recv, d.Type, d.Body, 0, visited)
		}
	default:
		checker.add(r.expr.Pos(), "unsupported RunEngine expression shape")
	}
	return checker.violations
}

// runnerASTChecker inspects statements executed before (*sdk.Plugin).Run and
// defers registered before (*sdk.Plugin).Run for one discovered plugin runner.
type runnerASTChecker struct {
	plugin     string
	pkg        *runnerPkg
	violations []inertnessViolation
}

func (c *runnerASTChecker) add(pos token.Pos, reason string) {
	p := c.pkg.fset.Position(pos)
	c.violations = append(c.violations, inertnessViolation{
		plugin: c.plugin,
		pos:    fmt.Sprintf("%s:%d", filepath.Base(p.Filename), p.Line),
		reason: reason,
	})
}

// checkRunnerBody inspects body up to the statement calling *.Run(ctx, reg),
// following same-package delegation helpers up to delegationDepthBound.
func (c *runnerASTChecker) checkRunnerBody(recv *ast.FieldList, ft *ast.FuncType, body *ast.BlockStmt, depth int, visited map[string]bool) {
	if body == nil {
		return
	}
	localVars, localClosures := collectLocals(recv, ft, body)

	// Pass 1: if this body directly calls *.Run(ctx, reg), inspect statements
	// strictly before it, its arguments, and any unguarded global clear in its
	// error branch.
	if idx, runCall := findDirectSDKRunStmt(body.List); idx >= 0 {
		for _, stmt := range body.List[:idx] {
			c.inspectPreRunStmt(stmt, localVars, localClosures, 0, make(map[string]bool))
		}
		for _, arg := range runCall.Args {
			c.inspectPreRunExpr(arg, localVars, localClosures, 0, make(map[string]bool))
		}
		if ifStmt, ok := body.List[idx].(*ast.IfStmt); ok {
			c.inspectDeferBlock(ifStmt.Body, localVars, localClosures, false)
		}
		return
	}

	// Pass 2: if this body delegates to a same-package function/method that
	// reaches *.Run(ctx, reg), inspect everything before the delegating call,
	// inspect the delegating call's arguments, and recurse into the delegate.
	// Bounded by delegationDepthBound to prevent cycles.
	if depth < delegationDepthBound {
		for i, stmt := range body.List {
			delegateCall, targets := c.findDelegateToSDKRun(stmt, visited)
			if len(targets) == 0 {
				continue
			}
			for _, prior := range body.List[:i] {
				c.inspectPreRunStmt(prior, localVars, localClosures, 0, make(map[string]bool))
			}
			for _, arg := range delegateCall.Args {
				c.inspectPreRunExpr(arg, localVars, localClosures, 0, make(map[string]bool))
			}
			for _, target := range targets {
				nextVisited := cloneVisited(visited)
				nextVisited[target.Name.Name] = true
				c.checkRunnerBody(target.Recv, target.Type, target.Body, depth+1, nextVisited)
			}
			return
		}
	}

	// Pass 3: no *.Run call reachable (e.g. inline no-op stub returning 0);
	// inspect every statement in the body to confirm it is genuinely pure.
	for _, stmt := range body.List {
		c.inspectPreRunStmt(stmt, localVars, localClosures, 0, make(map[string]bool))
	}
}

func cloneVisited(src map[string]bool) map[string]bool {
	dst := make(map[string]bool, len(src)+1)
	maps.Copy(dst, src)
	return dst
}

// collectLocals records receiver, parameter, and local variable names plus
// local closure literals assigned within a function body.
func collectLocals(recv *ast.FieldList, ft *ast.FuncType, body *ast.BlockStmt) (map[string]bool, map[string]*ast.FuncLit) {
	locals := make(map[string]bool)
	closures := make(map[string]*ast.FuncLit)

	recordFieldNames(recv, locals)
	if ft != nil {
		recordFieldNames(ft.Params, locals)
		recordFieldNames(ft.Results, locals)
	}

	var walkStmts func(stmts []ast.Stmt)
	walkStmts = func(stmts []ast.Stmt) {
		for _, s := range stmts {
			switch st := s.(type) {
			case *ast.AssignStmt:
				recordAssignLocals(st, locals, closures)
			case *ast.DeclStmt:
				recordDeclLocals(st, locals, closures)
			case *ast.IfStmt:
				if st.Init != nil {
					walkStmts([]ast.Stmt{st.Init})
				}
				if st.Body != nil {
					walkStmts(st.Body.List)
				}
				if st.Else != nil {
					walkStmts([]ast.Stmt{st.Else})
				}
			case *ast.ForStmt:
				if st.Init != nil {
					walkStmts([]ast.Stmt{st.Init})
				}
				if st.Body != nil {
					walkStmts(st.Body.List)
				}
			case *ast.RangeStmt:
				if id, ok := st.Key.(*ast.Ident); ok && id.Name != "_" {
					locals[id.Name] = true
				}
				if id, ok := st.Value.(*ast.Ident); ok && id.Name != "_" {
					locals[id.Name] = true
				}
				if st.Body != nil {
					walkStmts(st.Body.List)
				}
			case *ast.BlockStmt:
				walkStmts(st.List)
			}
		}
	}
	if body != nil {
		walkStmts(body.List)
	}
	return locals, closures
}

func recordFieldNames(fields *ast.FieldList, locals map[string]bool) {
	if fields == nil {
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			locals[name.Name] = true
		}
	}
}

func recordAssignLocals(st *ast.AssignStmt, locals map[string]bool, closures map[string]*ast.FuncLit) {
	for i, lhs := range st.Lhs {
		id, ok := lhs.(*ast.Ident)
		if !ok {
			continue
		}
		if id.Name == "_" {
			continue
		}
		if st.Tok == token.DEFINE {
			locals[id.Name] = true
		}
		if i < len(st.Rhs) {
			if fl, ok := st.Rhs[i].(*ast.FuncLit); ok {
				closures[id.Name] = fl
			}
		}
	}
}

func recordDeclLocals(st *ast.DeclStmt, locals map[string]bool, closures map[string]*ast.FuncLit) {
	gd, ok := st.Decl.(*ast.GenDecl)
	if !ok {
		return
	}
	if gd.Tok != token.VAR {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if name.Name == "_" {
				continue
			}
			locals[name.Name] = true
			if i < len(vs.Values) {
				if fl, ok := vs.Values[i].(*ast.FuncLit); ok {
					closures[name.Name] = fl
				}
			}
		}
	}
}

// findDirectSDKRunStmt returns the index and CallExpr of the first top-level
// statement invoking *.Run(ctx, reg) (a 2-argument Run method call).
func findDirectSDKRunStmt(stmts []ast.Stmt) (int, *ast.CallExpr) {
	for i, stmt := range stmts {
		if call := findSDKRunCallInStmt(stmt); call != nil {
			return i, call
		}
	}
	return -1, nil
}

func findSDKRunCallInStmt(stmt ast.Stmt) *ast.CallExpr {
	switch s := stmt.(type) {
	case *ast.IfStmt:
		if s.Init != nil {
			if call := findSDKRunCallInStmt(s.Init); call != nil {
				return call
			}
		}
		return findSDKRunCallInExpr(s.Cond)
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			if call := findSDKRunCallInExpr(rhs); call != nil {
				return call
			}
		}
	case *ast.ExprStmt:
		return findSDKRunCallInExpr(s.X)
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			if call := findSDKRunCallInExpr(res); call != nil {
				return call
			}
		}
	}
	return nil
}

func findSDKRunCallInExpr(expr ast.Expr) *ast.CallExpr {
	if expr == nil {
		return nil
	}
	var found *ast.CallExpr
	ast.Inspect(expr, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if isSDKRunCall(call) {
			found = call
			return false
		}
		return true
	})
	return found
}

func isSDKRunCall(call *ast.CallExpr) bool {
	if len(call.Args) != 2 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return sel.Sel.Name == callMethodRun
}

// findDelegateToSDKRun checks whether stmt invokes a same-package function or
// method that reaches *.Run(ctx, reg) within delegationDepthBound.
func (c *runnerASTChecker) findDelegateToSDKRun(stmt ast.Stmt, visited map[string]bool) (*ast.CallExpr, []*ast.FuncDecl) {
	var foundCall *ast.CallExpr
	var foundTargets []*ast.FuncDecl
	ast.Inspect(stmt, func(n ast.Node) bool {
		if foundCall != nil {
			return false
		}
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		targets := c.resolveSamePkgCall(call)
		if len(targets) == 0 {
			return true
		}
		var matching []*ast.FuncDecl
		for _, target := range targets {
			if visited[target.Name.Name] {
				continue
			}
			if c.funcReachesSDKRun(target, 0, cloneVisited(visited)) {
				matching = append(matching, target)
			}
		}
		if len(matching) > 0 {
			foundCall = call
			foundTargets = matching
			return false
		}
		return true
	})
	return foundCall, foundTargets
}

// funcReachesSDKRun reports whether decl calls *.Run(ctx, reg) directly or
// through a same-package delegation chain bounded by delegationDepthBound.
func (c *runnerASTChecker) funcReachesSDKRun(decl *ast.FuncDecl, depth int, visited map[string]bool) bool {
	if decl == nil {
		return false
	}
	if decl.Body == nil {
		return false
	}
	if idx, _ := findDirectSDKRunStmt(decl.Body.List); idx >= 0 {
		return true
	}
	if depth >= delegationDepthBound {
		return false
	}
	visited[decl.Name.Name] = true
	reached := false
	for _, stmt := range decl.Body.List {
		ast.Inspect(stmt, func(n ast.Node) bool {
			if reached {
				return false
			}
			if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, target := range c.resolveSamePkgCall(call) {
				if visited[target.Name.Name] {
					continue
				}
				if c.funcReachesSDKRun(target, depth+1, visited) {
					reached = true
					return false
				}
			}
			return true
		})
		if reached {
			return true
		}
	}
	return false
}

func (c *runnerASTChecker) resolveSamePkgCall(call *ast.CallExpr) []*ast.FuncDecl {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return c.pkg.funcs[fun.Name]
	case *ast.SelectorExpr:
		if isExternalOrStdReceiver(fun.X) {
			return nil
		}
		return c.pkg.methods[fun.Sel.Name]
	}
	return nil
}

// isExternalOrStdReceiver filters out obvious package/SDK/logger receivers so
// method-name lookup within a package does not collide with stdlib or SDK
// methods of the same name.
func isExternalOrStdReceiver(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	switch id.Name {
	case "p", "log", "lg", "sdk", "rpc", "fmt", "os", "net", "context", "time",
		"strings", "slices", "json", "sync", "atomic", "metrics", "registry",
		"events", "diagnostic", "slog", "slogutil", "env", "configvalue",
		"textbuf", "tx", "errors", "issuequeue", "locrib", "netlink",
		"dataplane", "iface", "api", "report", "ribevents", "ribpolicy",
		"redistevents", "txevents", "mplsfib", "linkstateevents", "firewall",
		"transport", "clock":
		return true
	}
	return false
}

// inspectPreRunStmt walks a statement executed before *.Run(ctx, reg), never
// descending into uninvoked FuncLit callback bodies.
func (c *runnerASTChecker) inspectPreRunStmt(
	stmt ast.Stmt,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	helperDepth int,
	helperVisited map[string]bool,
) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.GoStmt:
		c.add(s.Pos(), "goroutine launch (go statement) before Stage 1")
	case *ast.DeferStmt:
		if helperDepth == 0 {
			c.inspectDeferStmt(s, localVars, localClosures)
		}
	case *ast.BlockStmt:
		for _, sub := range s.List {
			c.inspectPreRunStmt(sub, localVars, localClosures, helperDepth, helperVisited)
		}
	case *ast.ExprStmt:
		c.inspectPreRunExpr(s.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			c.inspectPreRunExpr(rhs, localVars, localClosures, helperDepth, helperVisited)
		}
	case *ast.DeclStmt:
		gd, ok := s.Decl.(*ast.GenDecl)
		if !ok {
			return
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, val := range vs.Values {
				c.inspectPreRunExpr(val, localVars, localClosures, helperDepth, helperVisited)
			}
		}
	case *ast.IfStmt:
		c.inspectPreRunStmt(s.Init, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(s.Cond, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Body, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Else, localVars, localClosures, helperDepth, helperVisited)
	case *ast.ForStmt:
		c.inspectPreRunStmt(s.Init, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(s.Cond, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Post, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Body, localVars, localClosures, helperDepth, helperVisited)
	case *ast.RangeStmt:
		c.inspectPreRunExpr(s.X, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Body, localVars, localClosures, helperDepth, helperVisited)
	case *ast.SwitchStmt:
		c.inspectPreRunStmt(s.Init, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(s.Tag, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunStmt(s.Body, localVars, localClosures, helperDepth, helperVisited)
	case *ast.CaseClause:
		for _, expr := range s.List {
			c.inspectPreRunExpr(expr, localVars, localClosures, helperDepth, helperVisited)
		}
		for _, sub := range s.Body {
			c.inspectPreRunStmt(sub, localVars, localClosures, helperDepth, helperVisited)
		}
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			c.inspectPreRunExpr(res, localVars, localClosures, helperDepth, helperVisited)
		}
	case *ast.LabeledStmt:
		c.inspectPreRunStmt(s.Stmt, localVars, localClosures, helperDepth, helperVisited)
	}
}

// inspectPreRunExpr inspects an expression evaluated before *.Run(ctx, reg).
// Uninvoked FuncLit values (such as callbacks passed to p.OnConfigure or
// p.OnStarted) are skipped; immediately invoked FuncLit calls are inspected.
func (c *runnerASTChecker) inspectPreRunExpr(
	expr ast.Expr,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	helperDepth int,
	helperVisited map[string]bool,
) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.FuncLit:
		// Uninvoked callback or closure definition; does not execute before Stage 1.
		return
	case *ast.CallExpr:
		// First inspect arguments (skipping uninvoked FuncLit args).
		for _, arg := range e.Args {
			c.inspectPreRunExpr(arg, localVars, localClosures, helperDepth, helperVisited)
		}
		// Immediately invoked closure: func() { ... }().
		if fl, ok := e.Fun.(*ast.FuncLit); ok {
			c.inspectPreRunStmt(fl.Body, localVars, localClosures, helperDepth, helperVisited)
			return
		}
		// Inspect receiver/base expression of selector call (e.g., foo().bar()).
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			c.inspectPreRunExpr(sel.X, localVars, localClosures, helperDepth, helperVisited)
		}
		c.checkPreRunCall(e, localVars, localClosures, helperDepth, helperVisited)
	case *ast.UnaryExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.BinaryExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.Y, localVars, localClosures, helperDepth, helperVisited)
	case *ast.ParenExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.SelectorExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.IndexExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.Index, localVars, localClosures, helperDepth, helperVisited)
	case *ast.SliceExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.Low, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.High, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.Max, localVars, localClosures, helperDepth, helperVisited)
	case *ast.StarExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.TypeAssertExpr:
		c.inspectPreRunExpr(e.X, localVars, localClosures, helperDepth, helperVisited)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			c.inspectPreRunExpr(elt, localVars, localClosures, helperDepth, helperVisited)
		}
	case *ast.KeyValueExpr:
		c.inspectPreRunExpr(e.Key, localVars, localClosures, helperDepth, helperVisited)
		c.inspectPreRunExpr(e.Value, localVars, localClosures, helperDepth, helperVisited)
	}
}

func (c *runnerASTChecker) checkPreRunCall(
	call *ast.CallExpr,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	helperDepth int,
	helperVisited map[string]bool,
) {
	if reason := matchProhibitedPreRunCall(call, localVars, c.pkg.pkgVars); reason != "" {
		c.add(call.Pos(), reason)
		return
	}

	// Descend into local closures and same-package helper functions/methods up
	// to helperDepthBound to catch indirect goroutine launches, locrib.Default(),
	// netlink.NewHandle(), and global mutations (e.g. newEngine, newBackend,
	// wireV4Engine, newSelectedDispatch).
	if helperDepth >= helperDepthBound {
		return
	}
	if id, ok := call.Fun.(*ast.Ident); ok {
		if fl, ok := localClosures[id.Name]; ok && !helperVisited["local:"+id.Name] {
			next := cloneVisited(helperVisited)
			next["local:"+id.Name] = true
			c.inspectPreRunStmt(fl.Body, localVars, localClosures, helperDepth+1, next)
			return
		}
	}
	for _, decl := range c.resolveSamePkgCall(call) {
		key := declKey(decl)
		if helperVisited[key] {
			continue
		}
		next := cloneVisited(helperVisited)
		next[key] = true
		hLocals, hClosures := collectLocals(decl.Recv, decl.Type, decl.Body)
		c.inspectPreRunStmt(decl.Body, hLocals, hClosures, helperDepth+1, next)
	}
}

func declKey(d *ast.FuncDecl) string {
	if d.Recv == nil {
		return fmt.Sprintf("fn:%s:%d", d.Name.Name, d.Pos())
	}
	return fmt.Sprintf("meth:%s:%d", d.Name.Name, d.Pos())
}

// matchProhibitedPreRunCall classifies direct call expressions that mutate
// host or process state, subscribe on buses, launch workers, or allocate
// shared singletons before Stage 1.
func matchProhibitedPreRunCall(call *ast.CallExpr, localVars, pkgVars map[string]bool) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return matchProhibitedIdentCall(fun.Name)
	case *ast.SelectorExpr:
		return matchProhibitedSelectorCall(fun, localVars, pkgVars)
	}
	return ""
}

func matchProhibitedIdentCall(name string) string {
	switch name {
	case "SubscribeCollectNotify",
		"subscribeCoAHealth",
		"newSelectedDispatch",
		"newInstanceManager",
		"newV6EngineSet",
		"startTimeoutScanner",
		"startRecoveryRemovals",
		"startAddressWorker",
		"startMaxDurationWorker",
		"SetEventBus",
		"setRouteInstallClient",
		"setReplayCoordinator",
		"setAddressOwnerReconcileTrigger",
		"setRALearned",
		"setDeviceOwnerReconcileTrigger",
		"setActivePeers",
		"setIssueQueue",
		"RegisterGateDispatch",
		"RegisterBatchValidator",
		"RegisterRouteInjector",
		"RegisterFlowSpecLookup",
		"RegisterFlowSpecRedirectLookup",
		"PublishRecovery",
		"RegisterESPFormReaderStopped",
		"RegisterXFRMRollbackFailed",
		"RegisterNATKeepaliveSink",
		"registerTEConsumer",
		"registerRIConsumer",
		"registerExtConsumers",
		"registerGraceConsumer",
		"registerSRConsumer":
		return fmt.Sprintf("side-effecting call %s() before Stage 1", name)
	}
	return ""
}

func matchProhibitedSelectorCall(sel *ast.SelectorExpr, localVars, pkgVars map[string]bool) string {
	method := sel.Sel.Name

	if method == callMethodGo {
		return "goroutine launch (.Go) before Stage 1"
	}

	if pkgIdent, ok := sel.X.(*ast.Ident); ok {
		pkgName := pkgIdent.Name
		// Qualified package calls with known side effects.
		switch pkgName + "." + method {
		case "issuequeue.Start":
			return "issuequeue.Start() launches worker goroutine before Stage 1"
		case "sdk.NewUnion":
			return "sdk.NewUnion() launches sweepLoop goroutine before Stage 1"
		case "locrib.Default":
			return "locrib.Default() allocates process-wide Loc-RIB before Stage 1"
		case "netlink.NewHandle":
			return "netlink.NewHandle() opens kernel netlink socket before Stage 1"
		case "dataplane.Load":
			return "dataplane.Load() loads host dataplane backend before Stage 1"
		}

		// Package-level atomic global mutations (excluding shadowed locals).
		if pkgVars[pkgName] && !localVars[pkgName] {
			switch method {
			case callMethodStore, callMethodSwap, callMethodCAS:
				return fmt.Sprintf("mutates package global %s.%s() before Stage 1", pkgName, method)
			}
		}
	}

	switch method {
	case callMethodSubscribe,
		"SubscribeCollectNotify",
		"subscribeReplay",
		"subscribeEventBus",
		"sweep",
		callMethodStart,
		callMethodStartLower,
		"beginRun",
		"startTimeoutScanner",
		"startRecoveryRemovals",
		"handEngine",
		"SetEventBus",
		"RegisterGateDispatch",
		"RegisterBatchValidator",
		"RegisterRouteInjector",
		"RegisterFlowSpecLookup",
		"RegisterFlowSpecRedirectLookup",
		"PublishRecovery",
		"RegisterESPFormReaderStopped",
		"RegisterXFRMRollbackFailed",
		"RegisterNATKeepaliveSink":
		return fmt.Sprintf("side-effecting call .%s() before Stage 1", method)
	}

	return ""
}

// inspectDeferStmt checks a defer registered before *.Run(ctx, reg) for
// unconditional mutations or teardown of process-wide or host state that this
// run never acquired.
func (c *runnerASTChecker) inspectDeferStmt(
	ds *ast.DeferStmt,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
) {
	if fl, ok := ds.Call.Fun.(*ast.FuncLit); ok {
		c.inspectDeferBlock(fl.Body, localVars, localClosures, false)
		return
	}
	if id, ok := ds.Call.Fun.(*ast.Ident); ok {
		if fl, ok := localClosures[id.Name]; ok {
			c.inspectDeferBlock(fl.Body, localVars, localClosures, false)
			return
		}
	}
	if reason := matchUnguardedDeferCall(ds.Call, localVars, c.pkg.pkgVars); reason != "" {
		c.add(ds.Call.Pos(), reason)
	}
}

func (c *runnerASTChecker) inspectDeferBlock(
	block *ast.BlockStmt,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	guarded bool,
) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		if !guarded && isEarlyReturnLocalGuard(stmt, localVars, c.pkg.pkgVars) {
			guarded = true
			continue
		}
		c.inspectDeferStmtNode(stmt, localVars, localClosures, guarded)
	}
}

func (c *runnerASTChecker) inspectDeferStmtNode(
	stmt ast.Stmt,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	guarded bool,
) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		c.inspectDeferBlock(s, localVars, localClosures, guarded)
	case *ast.IfStmt:
		// Init and Cond execute under the outer guard state; only Body receives
		// the local ownership guard proven by Cond.
		c.inspectDeferStmtNode(s.Init, localVars, localClosures, guarded)
		c.inspectDeferExpr(s.Cond, localVars, localClosures, guarded)
		bodyGuarded := guarded || isLocalOwnershipCond(s.Cond, localVars, c.pkg.pkgVars)
		c.inspectDeferBlock(s.Body, localVars, localClosures, bodyGuarded)
		c.inspectDeferStmtNode(s.Else, localVars, localClosures, guarded)
	case *ast.ExprStmt:
		c.inspectDeferExpr(s.X, localVars, localClosures, guarded)
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			c.inspectDeferExpr(rhs, localVars, localClosures, guarded)
		}
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			c.inspectDeferExpr(res, localVars, localClosures, guarded)
		}
	case *ast.ForStmt:
		c.inspectDeferBlock(s.Body, localVars, localClosures, guarded)
	case *ast.RangeStmt:
		c.inspectDeferBlock(s.Body, localVars, localClosures, guarded)
	}
}

func (c *runnerASTChecker) inspectDeferExpr(
	expr ast.Expr,
	localVars map[string]bool,
	localClosures map[string]*ast.FuncLit,
	guarded bool,
) {
	if expr == nil {
		return
	}
	if guarded {
		return
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		if _, isFuncLit := n.(*ast.FuncLit); isFuncLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if reason := matchUnguardedDeferCall(call, localVars, c.pkg.pkgVars); reason != "" {
			c.add(call.Pos(), reason)
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok {
			if fl, ok := localClosures[id.Name]; ok {
				c.inspectDeferBlock(fl.Body, localVars, localClosures, guarded)
			}
		}
		return true
	})
}

// isEarlyReturnLocalGuard reports whether stmt has the form
// `if <local-ownership-cond> { return ... }`, which guards all following
// statements in the same defer block.
func isEarlyReturnLocalGuard(stmt ast.Stmt, localVars, pkgVars map[string]bool) bool {
	ifStmt, ok := stmt.(*ast.IfStmt)
	if !ok {
		return false
	}
	if ifStmt.Else != nil {
		return false
	}
	if ifStmt.Body == nil {
		return false
	}
	if len(ifStmt.Body.List) == 0 {
		return false
	}
	if !isLocalOwnershipCond(ifStmt.Cond, localVars, pkgVars) {
		return false
	}
	_, endsWithReturn := ifStmt.Body.List[len(ifStmt.Body.List)-1].(*ast.ReturnStmt)
	return endsWithReturn
}

// isLocalOwnershipCond reports whether cond references at least one local
// variable (and is not merely checking a package global such as
// `dynamicHandler != nil` or `err != nil` from an unconditional teardown call).
func isLocalOwnershipCond(cond ast.Expr, localVars, pkgVars map[string]bool) bool {
	if cond == nil {
		return false
	}
	hasLocal := false
	hasPkgGlobal := false
	ast.Inspect(cond, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if id.Name == identNil || id.Name == "true" || id.Name == "false" || id.Name == "err" {
			return true
		}
		if localVars[id.Name] {
			hasLocal = true
			return true
		}
		if pkgVars[id.Name] {
			hasPkgGlobal = true
		}
		return true
	})
	return hasLocal && !hasPkgGlobal
}

// matchUnguardedDeferCall flags defer calls that unconditionally clear or tear
// down process-wide globals or host state when Stage 1 aborts.
func matchUnguardedDeferCall(call *ast.CallExpr, localVars, pkgVars map[string]bool) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		switch fun.Name {
		case callMethodCloseBackend,
			"retireAuthClient",
			"closeCoAListener",
			"retireAccounting":
			return fmt.Sprintf("unconditional defer %s() mutates process/host state on Stage 1 abort", fun.Name)
		case "setIssueQueue":
			if allArgsNil(call.Args) {
				return "unconditional defer setIssueQueue(nil) clobbers process global on Stage 1 abort"
			}
		}
	case *ast.SelectorExpr:
		method := fun.Sel.Name
		if recvIdent, ok := fun.X.(*ast.Ident); ok {
			recv := recvIdent.Name
			if pkgVars[recv] && !localVars[recv] {
				if (method == callMethodStore || method == callMethodSwap) && allArgsNil(call.Args) {
					return fmt.Sprintf("unconditional defer %s.%s(nil) clobbers process global on Stage 1 abort", recv, method)
				}
				if method == callMethodStop || method == callMethodStopLower {
					return fmt.Sprintf("unconditional defer %s.%s() stops package global on Stage 1 abort", recv, method)
				}
			}
		}
		switch method {
		case callMethodCloseBackend,
			"ClearSource",
			"killRunning",
			"withdraw",
			"withdrawLocalPaths":
			return fmt.Sprintf("unconditional defer .%s() tears down unowned state on Stage 1 abort", method)
		case "SetService",
			"SetRawCaptureProvider",
			"SetOriginValidator",
			"RegisterFlowSpecLookup",
			"RegisterFlowSpecRedirectLookup",
			"RegisterESPFormReaderStopped",
			"RegisterXFRMRollbackFailed",
			"RegisterNATKeepaliveSink",
			"RegisterBatchValidator",
			"RegisterRouteInjector":
			if allArgsNil(call.Args) {
				return fmt.Sprintf("unconditional defer .%s(nil) clobbers process global on Stage 1 abort", method)
			}
		}
	}
	return ""
}

func allArgsNil(args []ast.Expr) bool {
	if len(args) == 0 {
		return false
	}
	for _, arg := range args {
		id, ok := arg.(*ast.Ident)
		if !ok {
			return false
		}
		if id.Name != identNil {
			return false
		}
	}
	return true
}
