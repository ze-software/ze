package all

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	pluginimports "github.com/ze-software/ze/internal/le/plugin/imports"
)

func assertSnapshot(t *testing.T, label string, got, expected []string) {
	t.Helper()
	if slices.Equal(got, expected) {
		return
	}
	have := make(map[string]bool, len(got))
	for _, s := range got {
		have[s] = true
	}
	want := make(map[string]bool, len(expected))
	for _, s := range expected {
		want[s] = true
		if !have[s] {
			t.Errorf("missing %s: %q", label, s)
		}
	}
	for _, s := range got {
		if !want[s] {
			t.Errorf("unexpected %s: %q (add to expected list if intentional)", label, s)
		}
	}
}

// the three registry snapshots below moved from hand-maintained
// `expected := []string{...}` literals to golden files in testdata/. The
// assertSnapshot comparison is unchanged; only the source of `expected` moved,
// and -update regenerates it from the live registry so it can never drift from
// all.go.
var updateSnapshot = flag.Bool("update", false,
	"rewrite plugin/all registry snapshots in testdata/ from the live registry")

// snapshot compares got to testdata/<name>.snapshot, or rewrites that golden
// file when -update is set. Regenerate after adding a plugin with:
//
//	go test -tags '<ze_core + features>' ./internal/component/plugin/all/ -update
//
// The package path comes BEFORE -update. The go command stops reading its own
// flags at the first one it does not know, and treats every argument after it
// as an argument for the test binary. A package named after -update is
// therefore never a package: the run falls back to the current directory, which
// is the module root, and answers "build constraints exclude all Go files"
// without touching a snapshot.
func snapshot(t *testing.T, name string, got []string) {
	t.Helper()
	path := filepath.Join("testdata", name+".snapshot")
	if *updateSnapshot {
		var b strings.Builder
		for _, s := range got {
			b.WriteString(s)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			t.Fatalf("write snapshot %s: %v", path, err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot %s (regenerate: go test -tags '...' -update ./...): %v", path, err)
	}
	var expected []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if e := strings.TrimSpace(line); e != "" {
			expected = append(expected, e)
		}
	}
	assertSnapshot(t, name, got, expected)
}

// TestRegisteredPluginNames snapshots the full set of registered plugin names.
//
// VALIDATES: Every expected plugin is registered after init().
// PREVENTS: Silent removal of a plugin (deleted register.go, dropped import).
func TestRegisteredPluginNames(t *testing.T) {

	names := registry.Names()
	slices.Sort(names)

	// linux-only plugins (e.g. iface-dhcp) are excluded from the
	// cross-platform snapshot; TestPlatformPlugins covers them.
	platformOnly := map[string]bool{"iface-dhcp": true, "iface-ra": true, "memlock": true}

	var filtered []string
	for _, n := range names {
		if !platformOnly[n] {
			filtered = append(filtered, n)
		}
	}

	snapshot(t, "plugins", filtered)
}

// TestFilterTypeMappings snapshots the registered filter types.
//
// VALIDATES: Every expected plugin-backed policy filter type is registered,
// and the five list types a statement rule names (as-path-length, as-path-list,
// community-match, prefix-list, reject-asn) are none: a BGP chain reaches them
// only through a statement when condition.
// PREVENTS: Silent removal of a policy feature, and an old list type left
// answering as a chain member beside its statement condition.
func TestFilterTypeMappings(t *testing.T) {
	expected := map[string]string{
		"family-filter":     "bgp-filter-family",
		"remove-private-as": "bgp-filter-remove-private-as",
	}

	fm := registry.FilterTypesMap()
	for ft, wantPlugin := range expected {
		if got := fm[ft]; got != wantPlugin {
			t.Errorf("FilterTypesMap[%q] = %q, want %q", ft, got, wantPlugin)
		}
	}

	for ft, plugin := range fm {
		if _, ok := expected[ft]; !ok {
			t.Errorf("unexpected filter type %q -> %q (add to expected map if intentional)", ft, plugin)
		}
	}
}

// TestRegisteredWireMethods snapshots the full set of RPC wire methods.
//
// VALIDATES: Every expected CLI/API command is registered after init().
// PREVENTS: Silent removal of a user-facing command (deleted handler, dropped register).
func TestRegisteredWireMethods(t *testing.T) {

	rpcs := plugindispatch.AllBuiltinRPCs()
	var methods []string
	for _, r := range rpcs {
		methods = append(methods, r.WireMethod)
	}
	slices.Sort(methods)

	snapshot(t, "wire-methods", methods)
}

// TestYANGSchemaProviders snapshots the set of plugins that provide YANG schemas.
//
// VALIDATES: Every expected plugin provides a YANG schema.
// PREVENTS: Silent removal of configuration surface (deleted YANG field).
func TestYANGSchemaProviders(t *testing.T) {

	schemas := registry.YANGSchemas()
	var names []string
	for n := range schemas {
		names = append(names, n)
	}
	slices.Sort(names)

	snapshot(t, "yang-providers", names)
}

// TestGeneratedPluginImportsCurrent verifies that the generated blank-import
// file matches register.go discovery.
//
// It calls pluginimports.Check, which is the producer `./le plugin imports
// check` answers from (internal/le/plugin/imports/actions.go), so this test and
// the gate cannot disagree about what "current" means. The uncached backstop is
// `./le repo check generated`, whose first step is that same action
// (generationChecks, internal/le/repo/generate.go).
//
// Reading the tree in-process is what keeps the test honest about its own
// cache. `go help test`: "Tests that open files within the package's module ...
// only match future runs in which the files ... are unchanged." A register.go
// in a package this one does not import is such a file, and Check opens it, so
// adding one invalidates the cached PASS. The generator used to be run as a `go
// run` subprocess, whose opens the test binary never saw, which is the caching
// hole this comment used to record.
//
// VALIDATES: plugin/all generation is checked by the same generator that writes it.
// PREVENTS: Missing plugin registration when a register.go package is not imported.
func TestGeneratedPluginImportsCurrent(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find the checkout root: %v", err)
	}
	report, err := pluginimports.Check(root)
	if err != nil {
		t.Fatalf("read the tree: %v", err)
	}
	if report.Stale != "" {
		t.Fatalf("plugin/all generated imports are stale: %s %s; run `./le plugin imports update`", report.Stale, report.Reason)
	}
}

// TestAllPluginsRegistered verifies that importing the all package populates
// the production plugin registry.
//
// VALIDATES: Production plugin aggregation registers plugins from plugin/all.
// VALIDATES: Production plugin aggregation excludes internal/test/plugins.
// PREVENTS: Shipping test scaffolding in cmd/ze.
func TestAllPluginsRegistered(t *testing.T) {
	names := registry.Names()
	if len(names) == 0 {
		t.Fatal("plugin/all registered no plugins")
	}

	for _, testOnly := range []string{"fakel2tp", "fakeredist"} {
		if slices.Contains(names, testOnly) {
			t.Errorf("test-only plugin %q registered in production plugin/all", testOnly)
		}
	}
}

// TestPlatformPlugins verifies platform-gated plugin registration.
//
// VALIDATES: Linux-only plugins register only on Linux builds.
// PREVENTS: Accidental non-Linux registration of Linux-only plugins.
func TestPlatformPlugins(t *testing.T) {
	names := registry.Names()
	for _, plugin := range []string{"iface-dhcp", "iface-ra", "memlock"} {
		present := slices.Contains(names, plugin)
		if runtime.GOOS == "linux" {
			if !present {
				t.Errorf("linux-only plugin %q not registered on linux", plugin)
			}
			continue
		}
		if present {
			t.Errorf("linux-only plugin %q registered on %s", plugin, runtime.GOOS)
		}
	}
}

// TestAllPluginsHaveRunEngine verifies that every registered plugin has a RunEngine handler.
//
// VALIDATES: No plugin was registered without an engine handler.
// PREVENTS: Nil pointer dereference when starting plugin in engine mode.
func TestAllPluginsHaveRunEngine(t *testing.T) {
	for _, reg := range registry.All() {
		if reg.RunEngine == nil {
			t.Errorf("plugin %q has nil RunEngine", reg.Name)
		}
	}
}

// TestAllPluginsHaveCLIHandler verifies that every registered plugin has a CLI
// handler, or declares that it runs inside the daemon only. cli.Run refuses the
// second kind with its reason (TestInProcessOnlyPluginsSayWhyTheyStop).
//
// VALIDATES: No plugin was registered without a CLI handler or that declaration.
// PREVENTS: Nil pointer dereference when dispatching CLI command.
func TestAllPluginsHaveCLIHandler(t *testing.T) {
	for _, reg := range registry.All() {
		if reg.RunsInProcessOnly {
			continue
		}
		if reg.CLIHandler == nil {
			t.Errorf("plugin %q has nil CLIHandler", reg.Name)
		}
	}
}

// TestAllPluginsHaveDescription verifies that every registered plugin has a description.
//
// VALIDATES: Help text will have descriptions for all plugins.
// PREVENTS: Empty lines in `ze plugin help` output.
func TestAllPluginsHaveDescription(t *testing.T) {
	for _, reg := range registry.All() {
		if reg.Description == "" {
			t.Errorf("plugin %q has empty Description", reg.Name)
		}
	}
}

// TestFamilyMappings verifies that expected families are mapped to plugins.
//
// VALIDATES: Family-to-plugin mapping works after init() registration.
// PREVENTS: Broken auto-discovery when a family plugin is configured.
func TestFamilyMappings(t *testing.T) {
	fm := registry.FamilyMap()

	expected := map[string]string{
		"ipv4/flow":         "bgp-nlri-flowspec",
		"ipv6/flow":         "bgp-nlri-flowspec",
		"ipv4/flow-vpn":     "bgp-nlri-flowspec",
		"ipv6/flow-vpn":     "bgp-nlri-flowspec",
		"l2vpn/evpn":        "bgp-nlri-evpn",
		"ipv4/mpls-vpn":     "bgp-nlri-vpn",
		"ipv6/mpls-vpn":     "bgp-nlri-vpn",
		"bgp-ls/bgp-ls":     "bgp-nlri-ls",
		"bgp-ls/bgp-ls-vpn": "bgp-nlri-ls",
	}

	for fam, wantPlugin := range expected {
		if got := fm[fam]; got != wantPlugin {
			t.Errorf("FamilyMap[%q] = %q, want %q", fam, got, wantPlugin)
		}
	}
}

// TestBgpRSDependsOnAdjRibIn verifies bgp-rs still declares its relationship
// with bgp-adj-rib-in after the spec-rs-fastpath-2-adjrib soft-dep refactor.
//
// VALIDATES: bgp-rs has OptionalDependencies containing "bgp-adj-rib-in".
// PREVENTS: accidental removal of the relationship -- which would let bgp-rs
// silently start without the replay-on-peer-up capability and without the
// soft-dep resolver pulling adj-rib-in in when it is registered.
func TestBgpRSDependsOnAdjRibIn(t *testing.T) {
	reg := registry.Lookup("bgp-rs")
	if reg == nil {
		t.Fatal("bgp-rs not registered")
		return
	}

	if slices.Contains(reg.Dependencies, "bgp-adj-rib-in") {
		t.Errorf("bgp-rs Dependencies=%v must NOT contain bgp-adj-rib-in (moved to OptionalDependencies by spec-rs-fastpath-2-adjrib)", reg.Dependencies)
	}
	if !slices.Contains(reg.OptionalDependencies, "bgp-adj-rib-in") {
		t.Errorf("bgp-rs OptionalDependencies=%v, want to contain bgp-adj-rib-in", reg.OptionalDependencies)
	}
}

// TestPolicyRoutesDependsOnFirewall verifies policy-routes startup is ordered
// after the firewall plugin that owns nftables apply/reconcile.
//
// VALIDATES: policy-routes has Dependencies containing "firewall".
// PREVENTS: policy-routes applying firewall tables before firewall startup.
func TestPolicyRoutesDependsOnFirewall(t *testing.T) {
	reg := registry.Lookup("policy-routes")
	if reg == nil {
		t.Fatal("policy-routes not registered")
		return
	}

	if !slices.Contains(reg.Dependencies, "firewall") {
		t.Errorf("policy-routes Dependencies=%v, want to contain firewall", reg.Dependencies)
	}
}

// TestNoRegistrationDependsOnAFIBWriter walks every registration the
// composition root links and refuses a Dependencies entry that names a plugin
// whose registration declares ProgramsFIB.
//
// VALIDATES: spec-fib-depth AC-16 -- no producer names a FIB writer: a
// producer whose routes or labels reach forwarding declares NeedsDataPlane,
// and the engine loads the writer of the configured data plane
// (appendDataPlaneWriterWithReason). Naming fib-kernel loads the kernel writer on a VPP
// deployment, the defect OSPF, IS-IS, LDP and RSVP-TE carried.
// PREVENTS: a new producer depending on fib-kernel or fib-vpp by name.
// METHOD: the writer set is asked of the registry (ProgramsFIB), never
// listed, so a new writer is covered with no edit here. The walk must meet
// at least one writer, or it proved nothing about this build.
func TestNoRegistrationDependsOnAFIBWriter(t *testing.T) {
	writers := fibWriters(t)
	for _, reg := range registry.All() {
		for _, dep := range reg.Dependencies {
			if writers[dep] {
				t.Errorf("%s Dependencies names %q, a ProgramsFIB plugin; declare NeedsDataPlane instead", reg.Name, dep)
			}
		}
	}
}

// fibWriters answers the names of the plugins whose registration declares
// ProgramsFIB, asked of the registry so a new writer is covered with no edit
// here. It fails the test when the composition root links none, because a
// walk over an empty set proves nothing about this build.
func fibWriters(t *testing.T) map[string]bool {
	t.Helper()
	writers := make(map[string]bool)
	for _, reg := range registry.All() {
		if reg.ProgramsFIB {
			writers[reg.Name] = true
		}
	}
	if len(writers) == 0 {
		t.Fatal("the composition root links no ProgramsFIB plugin, so the walk proves nothing")
	}
	return writers
}

// TestNoDoctorCheckDependsOnAFIBWriter is the doctor-check twin of
// TestNoRegistrationDependsOnAFIBWriter: it refuses a doctor check whose
// Dependencies name a ProgramsFIB plugin other than the check's own owner.
//
// VALIDATES: a doctor check names what it reads (its own plugin, the kernel,
// a component), never the FIB writer of one data plane. A writer's own check
// may name itself, because it judges that writer.
// PREVENTS: the geodns, as112 and dns-resolver listener and TLS checks naming
// fib-kernel, which they never use and which is wrong on a VPP box (journal
// plugin-list-hardcoded, 2026-11-11).
// METHOD: walks both declaration routes the doctor runner reads: the
// registry.DoctorCheckDef rows of every registration (owner: the plugin) and
// the diagnostic.RegisterDoctorCheck registry in every phase (owner: the
// check's Component). The walk must meet at least one plugin check, or it
// proved nothing about this build.
func TestNoDoctorCheckDependsOnAFIBWriter(t *testing.T) {
	writers := fibWriters(t)

	pluginChecks := registry.PluginDoctorChecks()
	if len(pluginChecks) == 0 {
		t.Fatal("no registration declares a doctor check, so the walk proves nothing")
	}
	for _, check := range pluginChecks {
		for _, dep := range check.Dependencies {
			if writers[dep] && dep != check.PluginName {
				t.Errorf("%s doctor check %q Dependencies names %q, a ProgramsFIB plugin; name the plugin that owns the check (%q) or what it reads",
					check.PluginName, check.Name, dep, check.PluginName)
			}
		}
	}

	// Every phase a check can register in (rpc.DoctorCheckPhase.Valid).
	phases := []diagnostic.DoctorCheckPhase{
		diagnostic.DoctorPhasePreConfig, diagnostic.DoctorPhaseMissingConfig,
		diagnostic.DoctorPhaseParsedConfig, diagnostic.DoctorPhasePostConfig,
		diagnostic.DoctorPhaseRuntime,
	}
	for _, phase := range phases {
		for _, check := range diagnostic.DoctorChecksForPhase(phase) {
			for _, dep := range check.Dependencies {
				if writers[dep] && dep != check.Component {
					t.Errorf("doctor check %q (component %q) Dependencies names %q, a ProgramsFIB plugin; name the check's owner or what it reads",
						check.Name, check.Component, dep)
				}
			}
		}
	}
}

// TestCapabilityMappings verifies that capability codes are mapped to plugins.
//
// VALIDATES: Capability-to-plugin mapping works after init() registration.
// PREVENTS: Broken capability decode in OPEN message handling.
func TestCapabilityMappings(t *testing.T) {
	cm := registry.CapabilityMap()

	if cm[64] != "bgp-gr" {
		t.Errorf("CapabilityMap[64] = %q, want bgp-gr", cm[64])
	}
	if cm[73] != "bgp-hostname" {
		t.Errorf("CapabilityMap[73] = %q, want bgp-hostname", cm[73])
	}
	if cm[75] != "bgp-softver" {
		t.Errorf("CapabilityMap[75] = %q, want bgp-softver", cm[75])
	}
	if cm[77] != "bgp-llnh" {
		t.Errorf("CapabilityMap[77] = %q, want bgp-llnh", cm[77])
	}
	if cm[9] != "bgp-role" {
		t.Errorf("CapabilityMap[9] = %q, want bgp-role", cm[9])
	}
	if cm[2] != "bgp-route-refresh" {
		t.Errorf("CapabilityMap[2] = %q, want bgp-route-refresh", cm[2])
	}
	if cm[70] != "bgp-route-refresh" {
		t.Errorf("CapabilityMap[70] = %q, want bgp-route-refresh", cm[70])
	}
}

// TestRegistrationCarriesTheDeclaredCommands is AC-4 of
// spec-daemon-backed-command-catalog, and it lives in
// internal/le/cli/list/commandlist_test.go rather than here.
//
// AC-4 is a claim about a READER: it answers a plugin's declarations without
// starting an engine. This package holds the composition root and no reader, so
// a test written here could stub every RunEngine and then never reach one,
// which is what the first version did: it read registry.All().Commands itself,
// so its `no engine started` assertion had nothing that could have started one.
// Collect (internal/le/cli/list) is the reader `./le cli list` runs, and
// the test drives it under the stub there.

// TestEveryDeclaredShapeIsOneStage1Accepts holds every command declaration in
// the tree to a shape the daemon accepts at Stage 1.
//
// VALIDATES: each rpc.CommandDecl on a registry.Registration carries a shape
// validateShapeDecls (internal/component/plugin/server/startup.go) admits: a
// spelling ParseAnswerShape knows, or no shape at all and then no column and no
// address field with it.
// PREVENTS: a catalog naming commands no daemon serves. validateShapeDecls
// fails the WHOLE Stage 1 registration for a mis-spelled shape, so `"table"`
// for `"tab"` stops the daemon registering that plugin, while the reader of the
// compiled tree (command.DeclaredForCommand) passes over the one declaration
// and publishes the plugin's other commands as though they were served.
//
// `./le plugin declarations check` cannot see this: it compares the two
// declaration literals as source text, and a shape written as a constant reads
// there as the identifier rather than as its value.
//
// This is the whole population in one walk. Four plugins assert the same
// spelling rule over their own commandDecls (adj_rib_in, healthcheck, rpki, rs),
// which fails closer to the author who wrote the declaration.
func TestEveryDeclaredShapeIsOneStage1Accepts(t *testing.T) {
	for _, reg := range registry.All() {
		for index := range reg.Commands {
			decl := &reg.Commands[index]
			if decl.Shape == "" {
				if len(decl.Columns) > 0 {
					t.Errorf("plugin %q: command %q declares columns and no shape, which Stage 1 refuses",
						reg.Name, decl.Name)
				}
				if len(decl.AddressFields) > 0 {
					t.Errorf("plugin %q: command %q declares address fields and no shape, which Stage 1 refuses",
						reg.Name, decl.Name)
				}
				continue
			}
			if _, known := command.ParseAnswerShape(decl.Shape); !known {
				t.Errorf("plugin %q: command %q declares answer shape %q, which is not doc, map or tab",
					reg.Name, decl.Name, decl.Shape)
			}
		}
	}
}

// TestEveryDeclaredFailureIsOneStage1Accepts holds every command failure
// declaration in the tree to the rules the daemon enforces at Stage 1.
//
// VALIDATES: each rpc.CommandDecl.Failures on a registry.Registration passes
// command.PluginFailuresFromDecls (the exact validator Stage 1 runs in
// validateFailureDecls).
// PREVENTS: a compiled-in plugin shipping an invalid failure declaration that
// compiles cleanly and fails Stage 1 registration at daemon start.
func TestEveryDeclaredFailureIsOneStage1Accepts(t *testing.T) {
	for _, reg := range registry.All() {
		for index := range reg.Commands {
			if _, err := command.PluginFailuresFromDecls(reg.Commands[index : index+1]); err != nil {
				t.Errorf("plugin %q: command %q declares failures Stage 1 refuses: %v",
					reg.Name, reg.Commands[index].Name, err)
			}
		}
	}
}
