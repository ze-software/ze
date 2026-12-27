// VALIDATES: native call-site checks return structured data and fail closed
// when the requested source population is absent.

package clidispatch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// surfaceOnce builds the command surface once per test binary. Building it
// walks internal/ and pkg/ and reads the linked registry, so a per-case build
// would repeat the most expensive thing this package does.
var (
	surfaceOnce   sync.Once
	sharedTree    string
	sharedSurf    Surface
	sharedSurfErr error
)

// surface answers the shared command surface over this checkout.
func surface(t *testing.T) (string, Surface) {
	t.Helper()
	surfaceOnce.Do(func() {
		sharedTree, sharedSurfErr = lepath.Root()
		if sharedSurfErr != nil {
			return
		}
		sharedSurf, sharedSurfErr = newSurface(sharedTree)
	})
	if sharedSurfErr != nil {
		t.Fatalf("build the command surface: %v", sharedSurfErr)
	}
	return sharedTree, sharedSurf
}

// VALIDATES: this checkout passes the check, and the walk found native
// emitters.
func TestTheRealCheckoutPassesAndWasRead(t *testing.T) {
	tree, loaded := surface(t)

	report, err := CheckWith(loaded, tree, emitterFloor)
	if err != nil {
		t.Fatalf("the check could not read this checkout: %v", err)
	}
	if !report.Valid() {
		t.Errorf("this checkout fails the dispatch check:\n%s", report.Text())
	}
	if report.CommandsKnown < surfaceFloor {
		t.Errorf("the surface carries %d commands, want at least %d", report.CommandsKnown, surfaceFloor)
	}
	if report.EmittersChecked == 0 {
		t.Error("the gate checked no emitter at all: a population it never walked")
	}
}

// VALIDATES: a tree holding no emitter is an error rather than a vacuous pass.
func TestATreeWithNoEmitterIsAnError(t *testing.T) {
	_, loaded := surface(t)

	dir := t.TempDir()
	for _, root := range scanRoots {
		if err := os.MkdirAll(filepath.Join(dir, root), 0o750); err != nil {
			t.Fatalf("create %s: %v", root, err)
		}
	}
	if _, err := CheckWith(loaded, dir, emitterFloor); err == nil {
		t.Error("a tree holding no emitter passed the floor")
	}

	// The surface itself refuses a tree it cannot walk, which is the earlier of
	// the two guards.
	if _, err := newSurface(t.TempDir()); err == nil {
		t.Error("the surface was built over a tree holding neither internal nor pkg")
	}
}

// interfaceMethodSource declares the emitter as an interface METHOD and then
// calls it. The declaration names its parameters, so the emitter pattern reads
// `command string` as the command argument. The call below it is the only line
// here that emits anything.
const interfaceMethodSource = `package bridgerun

// Dispatcher is the engine surface a Fleet needs.
type Dispatcher interface {
	DispatchCommand(ctx context.Context, command string) (string, error)
}

func run(ctx context.Context, engine Dispatcher) {
	engine.DispatchCommand(ctx, "show bgp")
}
`

// VALIDATES: an interface method declaration is a declaration, and the call
// under it is still read.
// PREVENTS: internal/plugins/exabgp/bridgerun/fleet.go:30 being reported
// unverifiable for a line that sends no command. It also prevents the opposite
// failure, a skip so wide that it swallows the call site.
func TestAnInterfaceMethodDeclarationIsNotAnEmitter(t *testing.T) {
	_, loaded := surface(t)

	findings, scanned, passthroughs := ScanFile(loaded, "dispatcher.go", interfaceMethodSource, goEmitters)
	if scanned != 1 {
		t.Errorf("the fixture read %d emitters, want 1: only the call emits a command", scanned)
	}
	if passthroughs != 0 {
		t.Errorf("the fixture counted %d pass-through variables, want 0", passthroughs)
	}
	if len(findings) != 0 {
		t.Fatalf("the fixture drew %d findings, want 0: %+v", len(findings), findings)
	}
}

// VALIDATES: the recogniser tells five shapes apart over one fixture.
// PREVENTS: a computed command silently becoming a pass, which is the shape
// every defect this gate exists for took.
func TestTheFixtureDrawsEachShape(t *testing.T) {
	_, loaded := surface(t)

	findings, scanned, passthroughs := ScanFile(loaded, "fixture.go", fixtureSource, goEmitters)
	if scanned != 6 {
		t.Errorf("the fixture read %d emitters, want 6", scanned)
	}
	if passthroughs != 1 {
		t.Errorf("the fixture counted %d pass-through variables, want 1", passthroughs)
	}
	if len(findings) != 3 {
		t.Fatalf("the fixture drew %d findings, want 3: %+v", len(findings), findings)
	}
	if findings[0].Kind != KindDead || findings[0].Command != "bgp health" {
		t.Errorf("finding 0 is %+v, want the dead literal", findings[0])
	}
	if findings[1].Kind != KindDead {
		t.Errorf("finding 1 is %+v, want the dead static prefix", findings[1])
	}
	if findings[2].Kind != KindUnverifiable {
		t.Errorf("finding 2 is %+v, want the prefix-less computed command", findings[2])
	}
	for _, finding := range findings {
		if finding.Detail == "" {
			t.Errorf("%+v carries no detail, so a reader is told nothing", finding)
		}
	}
}

// VALIDATES: the selftest table passes over this checkout and answers 0.
// PREVENTS: a selftest that cannot pass, which would be discovered only by the
// gate that runs it.
func TestTheSelftestPassesOverThisCheckout(t *testing.T) {
	_, loaded := surface(t)

	report := selftestWith(loaded)
	if failures := report.Failures(); len(failures) != 0 {
		t.Errorf("the selftest failed: %v", failures)
	}
	if code := report.Code(1); code != 0 {
		t.Errorf("a passing selftest answers %d, want 0", code)
	}
	if len(report.Results) != len(selftestCases) {
		t.Fatalf("the selftest answered %d rows for %d cases", len(report.Results), len(selftestCases))
	}
	for i, result := range report.Results {
		if result.Case != selftestCases[i].name {
			t.Errorf("row %d names %q, want %q", i, result.Case, selftestCases[i].name)
		}
	}
}

// VALIDATES: every fixture case FAILS over a fixture result that breaks the
// property it declares.
// PREVENTS: a case whose check can never fail, which is a selftest row that
// proves nothing and still counts as a pass.
func TestEveryFixtureCaseFailsOnABrokenResult(t *testing.T) {
	_, loaded := surface(t)

	// A result that breaks all four fixture cases at once: no findings and no
	// pass-through.
	broken := fixtureResult{}
	for _, testCase := range selftestCases {
		if !strings.HasPrefix(testCase.name, "fixture-") {
			continue
		}
		if detail := testCase.check(loaded, broken); detail == "" {
			t.Errorf("case %s passed over an empty fixture result", testCase.name)
		}
	}

	// The surface case fails over a surface carrying nothing.
	for _, testCase := range selftestCases {
		if testCase.name != "surface-loaded" {
			continue
		}
		if detail := testCase.check(Surface{}, broken); detail == "" {
			t.Error("the surface case passed over a surface holding no command")
		}
	}
}

// VALIDATES: the payload is structured data a JSON encoder can render.
func TestReportIsStructuredData(t *testing.T) {
	raw, err := json.Marshal(Report{
		SchemaVersion: 1, CommandsKnown: 425, EmittersChecked: 1075, PassThrough: 53,
		Findings: []Finding{{File: "a.go", Line: 3, Kind: KindDead, Emitter: "SendCommand", Command: "bgp health", Detail: "d"}},
	})
	if err != nil {
		t.Fatalf("the payload does not encode: %v", err)
	}
	for _, key := range []string{
		`"schema-version"`, `"commands-known"`, `"emitters-checked"`, `"pass-through"`,
		`"findings"`, `"file"`, `"line"`, `"kind"`, `"emitter"`, `"command"`, `"detail"`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("the payload has no %s key: %s", key, raw)
		}
	}
}

// VALIDATES: the page carries the three counts and verdict.
func TestThePageCarriesItsCountsAndItsVerdict(t *testing.T) {
	clean := Report{SchemaVersion: 1, CommandsKnown: 425, EmittersChecked: 1075, PassThrough: 53}.Text()
	for _, want := range []string{"Registered commands: 425", "Emitters checked:    1075", "Pass-through (var):  53", "ci-dispatch check: OK"} {
		if !strings.Contains(clean, want) {
			t.Errorf("the clean page has no %q:\n%s", want, clean)
		}
	}

	failed := Report{Findings: []Finding{
		{File: "a.go", Line: 3, Kind: KindDead, Emitter: "SendCommand", Command: "bgp health", Detail: "gone"},
		{File: "b.go", Line: 9, Kind: KindUnverifiable, Emitter: "SendCommand", Command: "build(x)", Detail: "opaque"},
	}}.Text()
	if strings.Contains(failed, "OK") {
		t.Errorf("a page holding findings still says OK:\n%s", failed)
	}
	if !strings.Contains(failed, "ci-dispatch check: FAIL (1 dead, 1 unverifiable)") {
		t.Errorf("the failing page does not carry its verdict:\n%s", failed)
	}
	if !strings.Contains(failed, `a.go:3: dead: SendCommand("bgp health")`) {
		t.Errorf("the failing page does not carry its site:\n%s", failed)
	}
}

// VALIDATES: the area dispatches its two native actions and refuses invalid
// invocations.
func TestTheAreaDispatchesItsActions(t *testing.T) {
	if _, code := Answer([]string{"nope"}); code != 2 {
		t.Errorf("an unknown action answers %d, want 2", code)
	}
	if _, code := Answer([]string{"check", "value"}); code != 2 {
		t.Errorf("a value after an action answers %d, want 2", code)
	}

	verbs := Actions()
	if len(verbs.Actions) != 2 {
		t.Fatalf("the area holds %d actions, want 2", len(verbs.Actions))
	}
	if verbs.Actions[0].Verb != "check" || verbs.Actions[1].Verb != "selftest" {
		t.Errorf("the verbs are %q and %q, want check and selftest", verbs.Actions[0].Verb, verbs.Actions[1].Verb)
	}
}

func TestRawStringLiteralsResolveCommandPrefixes(t *testing.T) {
	got, ok := literal("`show bgp summary`")
	if !ok {
		t.Fatal("raw string literal was not recognized as a literal")
	}
	if got != "show bgp summary" {
		t.Errorf("literal(raw) = %q, want %q", got, "show bgp summary")
	}

	prefix := leadingLiteral("`system command help name \"`+cmd+`\"`")
	if prefix != "system command help name" {
		t.Errorf("leadingLiteral(raw concat) = %q, want %q", prefix, "system command help name")
	}
}

func writeFixtureFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

// VALIDATES: CheckPluginSends detects undeclared engine operations and CLI
// command prefixes across literals, constants, textbuf chains, fmt.Sprintf,
// DispatchCommandArgs, DispatchDestinationCommand, DispatchCommandWithTimeout,
// same-package wrappers, and owned subpackages, while honoring word-boundary
// cli:<prefix> matching and excluding nested subpackages with their own
// registry.Register.
// PREVENTS: a compiled-in plugin shipping with an incomplete Registration.Sends
// or a false-positive prefix match across hyphenated tokens.
func TestCheckPluginSendsSyntheticFixtures(t *testing.T) {
	tree := t.TempDir()
	writeFixtureFile(t, tree, "go.mod", "module github.com/ze-software/ze\n")
	writeFixtureFile(t, tree, "internal/plugins/demo/register.go", `package demo

import "github.com/ze-software/ze/internal/component/plugin/registry"

const demoPluginName = "demo"

func init() {
	reg := registry.Registration{Name: demoPluginName}
	_ = registry.Register(reg)
}
`)
	writeFixtureFile(t, tree, "internal/plugins/demo/engine.go", `package demo

import (
	"context"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const cmdClearPeer = "clear bgp peer"

func run(ctx context.Context, p *sdk.Plugin, peer string) {
	_, _ = p.RouteInstall(ctx, nil)
	_, _ = p.RouteMetrics(ctx, rpc.DefaultRouteTableID, nil)
	_, _, _, _ = p.ResolveDNS(ctx, "example.com", 1)
	_ = p.InjectWireRoute(rpc.DefaultRouteTableID, "bmp", peer, nil)
	_, _ = p.BatchValidate(ctx, nil)
	_, _, _ = p.UpdateRoute(ctx, peer, "update text")
	_, _, _ = p.UpdateRouteRequest(ctx, rpc.UpdateRouteInput{PeerMarker: "borr", MarkerFamily: "ipv4/unicast"})
	_, _, _ = p.DispatchCommand(ctx, cmdClearPeer)
	_, _, _ = p.DispatchCommandArgs(ctx, "request bgp watchdog announce", nil, "")
	_, _, _ = p.DispatchDestinationCommand(ctx, rpc.DispatchCommandInput{Command: fmt.Sprintf("request peer %s flush", peer)})
	var tb textbuf.Buffer
	tb.Str("show bgp peer ").Str(peer).Str(" detail")
	_, _, _ = p.DispatchCommand(ctx, tb.String())
	dispatchHelper(ctx, p, "show bgp-ls topology")
}

func dispatchHelper(ctx context.Context, p *sdk.Plugin, command string) {
	_, _, _ = p.DispatchCommandWithTimeout(ctx, time.Second, command)
}
`)
	writeFixtureFile(t, tree, "internal/plugins/demo/helper/helper.go", `package helper

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func remove(ctx context.Context, p *sdk.Plugin) {
	_, _ = p.RouteRemove(ctx, nil)
}
`)
	writeFixtureFile(t, tree, "internal/plugins/demo/nested/register.go", `package nested

import (
	"context"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	_ = registry.Register(registry.Registration{Name: "demo-nested"})
}

func runNested(ctx context.Context, p *sdk.Plugin) {
	_, _, _ = p.DispatchCommand(ctx, "show nested status")
}
`)

	t.Run("fully-declared-passes", func(t *testing.T) {
		regs := []*registry.Registration{
			{
				Name: "demo",
				Sends: []rpc.MessageSendDecl{
					{Message: "system-rib:route-install"},
					{Message: "system-rib:route-metrics"},
					{Message: "resolve:dns"},
					{Message: "bgp:raw"},
					{Message: "bgp:update"},
					{Message: "bgp:refresh"},
					{Message: "cli:request bgp adj-rib-in batch-validate"},
					{Message: "cli:clear bgp peer"},
					{Message: "cli:request bgp watchdog"},
					{Message: "cli:request peer"},
					{Message: "cli:show bgp peer"},
					{Message: "cli:show bgp-ls"},
				},
			},
			{
				Name: "demo-nested",
				Sends: []rpc.MessageSendDecl{
					{Message: "cli:show nested status"},
				},
			},
		}

		findings, checked, err := CheckPluginSends(tree, regs)
		if err != nil {
			t.Fatalf("CheckPluginSends returned error: %v", err)
		}
		if checked != 2 {
			t.Errorf("checked = %d, want 2", checked)
		}
		if len(findings) != 0 {
			t.Errorf("expected 0 findings for fully declared fixture, got %d: %+v", len(findings), findings)
		}
	})

	t.Run("undeclared-ops-and-commands-fail", func(t *testing.T) {
		regs := []*registry.Registration{
			{
				Name: "demo",
				// "cli:show bgp" covers "show bgp peer" at a word boundary,
				// but MUST NOT cover "show bgp-ls topology".
				Sends: []rpc.MessageSendDecl{
					{Message: "cli:show bgp"},
				},
			},
			{
				Name:  "demo-nested",
				Sends: nil,
			},
		}

		findings, checked, err := CheckPluginSends(tree, regs)
		if err != nil {
			t.Fatalf("CheckPluginSends returned error: %v", err)
		}
		if checked != 2 {
			t.Errorf("checked = %d, want 2", checked)
		}

		gotByCmd := make(map[string]Finding, len(findings))
		for _, f := range findings {
			if f.Kind != KindUndeclaredSend {
				t.Errorf("unexpected finding kind %q in %+v", f.Kind, f)
			}
			if f.Line <= 0 {
				t.Errorf("finding %+v has non-positive line number", f)
			}
			gotByCmd[f.Command] = f
		}

		wantMissing := []string{
			"system-rib:route-install",
			"system-rib:route-metrics",
			"resolve:dns",
			"bgp:raw",
			"bgp:update",
			"bgp:refresh",
			"cli:request bgp adj-rib-in batch-validate",
			"cli:clear bgp peer",
			"cli:request bgp watchdog announce",
			"cli:request peer",
			"cli:show bgp-ls topology",
			"cli:show nested status",
		}
		for _, want := range wantMissing {
			if _, found := gotByCmd[want]; !found {
				t.Errorf("missing expected undeclared-send finding for %q; got findings: %+v", want, findings)
			}
		}
		if _, spurious := gotByCmd["cli:show bgp peer"]; spurious {
			t.Errorf("word-boundary prefix cli:show bgp should cover cli:show bgp peer, got finding: %+v", gotByCmd["cli:show bgp peer"])
		}
		// Ensure nested plugin call was attributed to demo-nested, not demo.
		if f, ok := gotByCmd["cli:show nested status"]; ok {
			if !strings.Contains(f.Detail, `"demo-nested"`) {
				t.Errorf("nested finding attributed to wrong plugin: %+v", f)
			}
		}
	})

	t.Run("empty-registrations-refused", func(t *testing.T) {
		if _, _, err := CheckPluginSends(tree, nil); err == nil {
			t.Error("CheckPluginSends accepted empty registration slice")
		}
	})
}

// VALIDATES: Report.Text renders PluginsChecked and KindUndeclaredSend counts.
// PREVENTS: undeclared plugin sends being miscounted as unverifiable emitters.
func TestReportTextRendersUndeclaredSendFindings(t *testing.T) {
	rendered := Report{
		SchemaVersion:   1,
		CommandsKnown:   10,
		EmittersChecked: 20,
		PluginsChecked:  5,
		Findings: []Finding{{
			File:    "internal/plugins/demo/engine.go",
			Line:    12,
			Kind:    KindUndeclaredSend,
			Emitter: "RouteInstall",
			Command: "system-rib:route-install",
			Detail:  `plugin "demo" calls RouteInstall which requires Sends entry "system-rib:route-install", not declared in Registration.Sends`,
		}},
	}.Text()

	for _, want := range []string{
		"Plugins checked:     5",
		`internal/plugins/demo/engine.go:12: undeclared-send: RouteInstall("system-rib:route-install")`, // <!-- doc-links: ignore (synthetic plugin location printed by this report fixture) -->
		"ci-dispatch check: FAIL (0 dead, 0 unverifiable, 1 undeclared-send)",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("Report.Text() missing %q:\n%s", want, rendered)
		}
	}
}
