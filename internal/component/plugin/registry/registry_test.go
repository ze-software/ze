package registry

import (
	"bytes"
	"errors"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// Interface-embedding fakes: they satisfy the target interface for identity
// round-trip tests without implementing every method (methods are never called).
type fakeEventBus struct{ ze.EventBus }
type fakeMetricsRegistry struct{ metrics.Registry }
type fakePluginServerAccessor struct {
	PluginServerAccessor
	metrics metrics.Registry
}

func (f *fakePluginServerAccessor) SetMetricsRegistry(reg metrics.Registry) { f.metrics = reg }

// TestConfigureHooksTyped is a compile-time-and-runtime contract that the three
// Configure* hooks stay typed rather than func(any). If any hook regressed to
// `any`, the typed function literals below would not assign and this file would
// not compile; the runtime assertions prove the callback receives the concrete
// typed value with no assertion needed.
//
// VALIDATES: P2 AC-1 (typed hook signatures) and AC-2 (implementers no longer
// need a `.(T)` assertion because the callback already holds the concrete type).
// PREVENTS: silently reverting a hook to func(any), which would reintroduce the
// ~60 per-plugin runtime type assertions this spec removed.
func TestConfigureHooksTyped(t *testing.T) {
	var gotEB ze.EventBus
	var gotMR metrics.Registry
	var gotPS PluginServerAccessor
	reg := Registration{
		ConfigureEventBus:     func(x ze.EventBus) { gotEB = x },
		ConfigureMetrics:      func(x metrics.Registry) { gotMR = x },
		ConfigurePluginServer: func(x PluginServerAccessor) { gotPS = x },
	}
	eb := &fakeEventBus{}
	mr := &fakeMetricsRegistry{}
	ps := &fakePluginServerAccessor{}
	reg.ConfigureEventBus(eb)
	reg.ConfigureMetrics(mr)
	reg.ConfigurePluginServer(ps)
	if gotEB != ze.EventBus(eb) {
		t.Errorf("ConfigureEventBus stored %v, want %v", gotEB, eb)
	}
	if gotMR != metrics.Registry(mr) {
		t.Errorf("ConfigureMetrics stored %v, want %v", gotMR, mr)
	}
	if gotPS != PluginServerAccessor(ps) {
		t.Errorf("ConfigurePluginServer stored %v, want %v", gotPS, ps)
	}
}

// TestTypedInstanceAccessorsRoundTrip proves the Set/Get instance accessors are
// typed end to end: a typed value stored via Set* returns the same value from
// Get* without any assertion at the injection point (inprocess.go).
//
// VALIDATES: P2 AC-1/AC-2 for the backing globals + accessors.
// PREVENTS: reverting the globals/accessors to `any`.
func TestTypedInstanceAccessorsRoundTrip(t *testing.T) {
	origEB, origMR, origPS := GetEventBus(), GetMetricsRegistry(), GetPluginServer()
	t.Cleanup(func() { SetEventBus(origEB); SetMetricsRegistry(origMR); SetPluginServer(origPS) })

	eb := &fakeEventBus{}
	SetEventBus(eb)
	if GetEventBus() != ze.EventBus(eb) {
		t.Errorf("GetEventBus() = %v, want %v", GetEventBus(), eb)
	}
	mr := &fakeMetricsRegistry{}
	SetMetricsRegistry(mr)
	if GetMetricsRegistry() != metrics.Registry(mr) {
		t.Errorf("GetMetricsRegistry() = %v, want %v", GetMetricsRegistry(), mr)
	}
	ps := &fakePluginServerAccessor{}
	SetPluginServer(ps)
	if GetPluginServer() != PluginServerAccessor(ps) {
		t.Errorf("GetPluginServer() = %v, want %v", GetPluginServer(), ps)
	}
	if ps.metrics != metrics.Registry(mr) {
		t.Errorf("plugin server metrics = %v, want %v", ps.metrics, mr)
	}
}

// dummyEngine is a stub RunEngine handler for testing.
func dummyEngine(_ net.Conn) int { return 0 }

// dummyCLI is a stub CLIHandler for testing.
func dummyCLI(_ []string) int { return 0 }

// dummyDecoder is a stub InProcessDecoder for testing.
func dummyDecoder(_, _ *bytes.Buffer) int { return 0 }

// validReg returns a minimal valid Registration for testing.
func validReg(name string) Registration {
	return Registration{
		Name:        name,
		Description: "test plugin " + name,
		RunEngine:   dummyEngine,
		CLIHandler:  dummyCLI,
	}
}

// TestRegister verifies that a valid registration succeeds.
//
// VALIDATES: Register stores a plugin that can be retrieved via Lookup.
// PREVENTS: Registration silently failing or losing data.
func TestRegister(t *testing.T) {
	t.Cleanup(func() { Reset() })

	err := Register(validReg("alpha"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	reg := Lookup("alpha")
	if reg == nil {
		t.Fatal("expected registration, got nil")
		return
	}
	if reg.Name != "alpha" {
		t.Errorf("expected name %q, got %q", "alpha", reg.Name)
	}
	if reg.Description != "test plugin alpha" {
		t.Errorf("expected description %q, got %q", "test plugin alpha", reg.Description)
	}
}

// VALIDATES: an exact command path identifies its sole selectable compiled
// provider. An unrelated command or a non-selectable registration cannot claim it.
func TestUniqueSelectableCommandProvider(t *testing.T) {
	original := Snapshot()
	Reset()
	t.Cleanup(func() { Restore(original) })
	const command = "request fixture recovery"
	add := func(name, path string, hidden bool) {
		t.Helper()
		reg := validReg(name)
		reg.HideFromSelection = hidden
		reg.Commands = []rpc.CommandDecl{{Name: path}}
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string, found bool) {
		t.Helper()
		got, ok := UniqueSelectableCommandProvider(command)
		if got != want || ok != found {
			t.Fatalf("provider = %q, %v, want %q, %v", got, ok, want, found)
		}
	}
	add("hidden", command, true)
	add("unrelated", command+" status", false)
	check("", false)
	add("provider", command, false)
	check("provider", true)
	add("other-provider", command, false)
	check("", false)
}

// TestRegisterDuplicate verifies that registering the same name twice returns an error.
//
// VALIDATES: Duplicate names are rejected with ErrDuplicateName.
// PREVENTS: Silent overwrites of existing plugins.
func TestRegisterDuplicate(t *testing.T) {
	t.Cleanup(func() { Reset() })

	if err := Register(validReg("dup")); err != nil {
		t.Fatalf("first register failed: %v", err)
	}

	err := Register(validReg("dup"))
	if !errors.Is(err, ErrDuplicateName) {
		t.Errorf("expected ErrDuplicateName, got %v", err)
	}
}

// TestRegisterEmptyName verifies that an empty name is rejected.
//
// VALIDATES: Empty name returns ErrEmptyName.
// PREVENTS: Anonymous plugins that cannot be looked up.
func TestRegisterEmptyName(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("")
	err := Register(reg)
	if !errors.Is(err, ErrEmptyName) {
		t.Errorf("expected ErrEmptyName, got %v", err)
	}
}

// TestRegisterNilRunEngine verifies that nil RunEngine is rejected.
//
// VALIDATES: Nil RunEngine returns ErrNilRunEngine.
// PREVENTS: Plugins that crash when engine mode is invoked.
func TestRegisterNilRunEngine(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("noengine")
	reg.RunEngine = nil
	err := Register(reg)
	if !errors.Is(err, ErrNilRunEngine) {
		t.Errorf("expected ErrNilRunEngine, got %v", err)
	}
}

// TestRegisterNilCLIHandler verifies that nil CLIHandler is rejected.
//
// VALIDATES: Nil CLIHandler returns ErrNilCLIHandler.
// PREVENTS: Plugins that crash when CLI mode is invoked.
func TestRegisterNilCLIHandler(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("nocli")
	reg.CLIHandler = nil
	err := Register(reg)
	if !errors.Is(err, ErrNilCLIHandler) {
		t.Errorf("expected ErrNilCLIHandler, got %v", err)
	}
}

// TestRegisterInProcessOnlyNeedsNoCLIHandler verifies that a plugin which
// declares RunsInProcessOnly registers with no CLI handler.
//
// VALIDATES: a declared registration with a nil CLIHandler is stored, and
// keeps both facts for the `ze plugin` dispatch that refuses the start.
// PREVENTS: a stub handler written only to satisfy Register, which exits with
// no message.
func TestRegisterInProcessOnlyNeedsNoCLIHandler(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("daemononly")
	reg.CLIHandler = nil
	reg.RunsInProcessOnly = true
	if err := Register(reg); err != nil {
		t.Fatalf("a declared plugin needs no CLI handler, got %v", err)
	}
	stored := Lookup("daemononly")
	if stored == nil {
		t.Fatal("the declared plugin is not registered")
	}
	if stored.CLIHandler != nil {
		t.Error("the registry invented a CLI handler")
	}
	if !stored.RunsInProcessOnly {
		t.Error("the registration lost RunsInProcessOnly")
	}
}

// TestRegisterInvalidFamily verifies that malformed family strings are rejected.
//
// VALIDATES: Family strings without "/" return ErrInvalidFamily.
// PREVENTS: Broken family-to-plugin mapping from typos.
func TestRegisterInvalidFamily(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("badfam")
	reg.Families = []string{"ipv4-flow"} // missing /
	err := Register(reg)
	if !errors.Is(err, ErrInvalidFamily) {
		t.Errorf("expected ErrInvalidFamily, got %v", err)
	}
}

// TestRegisterValidFamily verifies that well-formed family strings are accepted.
//
// VALIDATES: Family strings with "/" are accepted.
// PREVENTS: False rejection of valid family strings.
func TestRegisterValidFamily(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("goodfam")
	reg.Families = []string{"ipv4/flow", "ipv6/flow"}
	err := Register(reg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestLookupUnknown verifies that looking up an unregistered name returns nil.
//
// VALIDATES: Lookup returns nil for unknown plugins.
// PREVENTS: Nil pointer dereference from bad lookups.
func TestLookupUnknown(t *testing.T) {
	t.Cleanup(func() { Reset() })

	if reg := Lookup("nonexistent"); reg != nil {
		t.Errorf("expected nil, got %v", reg)
	}
}

// TestHas verifies the Has function.
//
// VALIDATES: Has returns true for registered, false for unknown.
// PREVENTS: Incorrect plugin existence checks.
func TestHas(t *testing.T) {
	t.Cleanup(func() { Reset() })

	if err := Register(validReg("exists")); err != nil {
		t.Fatal(err)
	}

	if !Has("exists") {
		t.Error("expected Has(exists)=true")
	}
	if Has("missing") {
		t.Error("expected Has(missing)=false")
	}
}

// TestAll verifies that All returns sorted registrations.
//
// VALIDATES: All returns all plugins sorted alphabetically.
// PREVENTS: Unstable ordering in help text and plugin listing.
func TestAll(t *testing.T) {
	t.Cleanup(func() { Reset() })

	for _, name := range []string{"charlie", "alpha", "bravo"} {
		if err := Register(validReg(name)); err != nil {
			t.Fatal(err)
		}
	}

	all := All()
	if len(all) != 3 {
		t.Fatalf("expected 3 registrations, got %d", len(all))
	}
	expected := []string{"alpha", "bravo", "charlie"}
	for i, want := range expected {
		if all[i].Name != want {
			t.Errorf("All()[%d].Name = %q, want %q", i, all[i].Name, want)
		}
	}
}

// TestNames verifies that Names returns sorted plugin names.
//
// VALIDATES: Names returns alphabetically sorted name list.
// PREVENTS: Unstable ordering in iteration.
func TestNames(t *testing.T) {
	t.Cleanup(func() { Reset() })

	for _, name := range []string{"zulu", "alpha"} {
		if err := Register(validReg(name)); err != nil {
			t.Fatal(err)
		}
	}

	names := Names()
	if len(names) != 2 {
		t.Fatalf("expected 2 names, got %d", len(names))
	}
	if names[0] != "alpha" || names[1] != "zulu" {
		t.Errorf("expected [alpha zulu], got %v", names)
	}
}

// TestFamilyMap verifies that FamilyMap aggregates families from all plugins.
//
// VALIDATES: FamilyMap returns family->plugin mapping from all registrations.
// PREVENTS: Missing families when multiple plugins register different families.
func TestFamilyMap(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg1 := validReg("flowspec")
	reg1.Families = []string{"ipv4/flow", "ipv6/flow"}
	reg2 := validReg("evpn")
	reg2.Families = []string{"l2vpn/evpn"}

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}

	fm := FamilyMap()
	if fm["ipv4/flow"] != "flowspec" {
		t.Errorf("ipv4/flow -> %q, want flowspec", fm["ipv4/flow"])
	}
	if fm["ipv6/flow"] != "flowspec" {
		t.Errorf("ipv6/flow -> %q, want flowspec", fm["ipv6/flow"])
	}
	if fm["l2vpn/evpn"] != "evpn" {
		t.Errorf("l2vpn/evpn -> %q, want evpn", fm["l2vpn/evpn"])
	}
	if len(fm) != 3 {
		t.Errorf("expected 3 entries, got %d", len(fm))
	}
}

// TestCapabilityMap verifies that CapabilityMap aggregates capability codes.
//
// VALIDATES: CapabilityMap returns code->plugin mapping.
// PREVENTS: Missing capability decode routing.
func TestCapabilityMap(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg1 := validReg("hostname")
	reg1.CapabilityCodes = []uint8{73}
	reg2 := validReg("llnh")
	reg2.CapabilityCodes = []uint8{77}

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}

	cm := CapabilityMap()
	if cm[73] != "hostname" {
		t.Errorf("code 73 -> %q, want hostname", cm[73])
	}
	if cm[77] != "llnh" {
		t.Errorf("code 77 -> %q, want llnh", cm[77])
	}
}

// TestInProcessDecoders verifies that only plugins with decoders are included.
//
// VALIDATES: InProcessDecoders filters to plugins with non-nil InProcessDecoder.
// PREVENTS: Nil decoder invocation for plugins without decode support.
func TestInProcessDecoders(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg1 := validReg("withDecoder")
	reg1.InProcessDecoder = dummyDecoder
	reg2 := validReg("withoutDecoder")

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}

	decoders := InProcessDecoders()
	if len(decoders) != 1 {
		t.Fatalf("expected 1 decoder, got %d", len(decoders))
	}
	if decoders["withDecoder"] == nil {
		t.Error("expected decoder for withDecoder")
	}
}

// TestYANGSchemas verifies that only plugins with YANG are included and
// writing into an answer or registration input leaves the stored schema intact.
//
// VALIDATES: YANGSchemas returns detached copies of the declared modules.
// PREVENTS: Empty entries or caller writes affecting schema readers.
func TestYANGSchemas(t *testing.T) {
	t.Cleanup(func() { Reset() })

	schemaFixture := func() *model.Module {
		return &model.Module{
			Name:    "test",
			Sources: []model.Source{{Name: "test", Text: "module test"}},
			Nodes: []*model.Node{{Name: "service", Children: []*model.Node{{
				Name: "mode", Type: &model.Type{Name: "string", Kind: model.TypeString},
			}}}},
		}
	}
	reg1 := validReg("withYANG")
	reg1.YANG = schemaFixture()
	reg2 := validReg("withoutYANG")

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}
	reg1.YANG.Sources[0].Text = "changed input"
	reg1.YANG.Nodes[0].Children[0].Type.Name = "changed input type"

	expected := schemaFixture()
	schemas := YANGSchemas()
	if len(schemas) != 1 {
		t.Fatalf("expected 1 schema, got %d", len(schemas))
	}
	first := schemas["withYANG"]
	if !reflect.DeepEqual(first, expected) {
		t.Fatalf("unexpected YANG after changing the registration input: %+v", first)
	}
	first.Name = "changed answer"
	first.Sources[0].Text = "changed answer text"
	first.Nodes[0].Children[0].Type.Name = "changed answer type"
	delete(schemas, "withYANG")
	if next := YANGSchemas()["withYANG"]; !reflect.DeepEqual(next, expected) {
		t.Errorf("writing into YANGSchemas changed its next answer: %+v", next)
	}
	if next := Lookup("withYANG").YANG; !reflect.DeepEqual(next, expected) {
		t.Errorf("writing into YANGSchemas changed Lookup's answer: %+v", next)
	}
}

// TestRegistrationReadsWithoutYANG checks ordered lookup and isolation of
// nested metadata for readers that need no compiled declaration.
func TestRegistrationReadsWithoutYANG(t *testing.T) {
	snapshot := Snapshot()
	t.Cleanup(func() { Restore(snapshot) })
	Reset()

	zeta := validReg("zeta")
	zeta.ConfigRoots = []string{"service"}
	zeta.Commands = []rpc.CommandDecl{{Name: "show service", Shape: "tab", Columns: []string{"name"}}}
	zeta.YANG = &model.Module{Name: "ze-service-conf"}
	for _, registration := range []Registration{zeta, validReg("alpha")} {
		if err := Register(registration); err != nil {
			t.Fatal(err)
		}
	}
	zeta.ConfigRoots[0] = "changed input root"
	zeta.Commands[0].Columns[0] = "changed input column"

	check := func(registration *Registration) {
		t.Helper()
		if registration == nil {
			t.Fatal("missing registered plugin zeta")
		}
		if registration.YANG != nil {
			t.Error("metadata copy contains YANG")
		}
		if !slices.Equal(registration.ConfigRoots, []string{"service"}) {
			t.Fatalf("metadata roots = %v, want service", registration.ConfigRoots)
		}
		wantCommands := []rpc.CommandDecl{{Name: "show service", Shape: "tab", Columns: []string{"name"}}}
		if !reflect.DeepEqual(registration.Commands, wantCommands) {
			t.Fatalf("metadata commands = %v, want %v", registration.Commands, wantCommands)
		}
	}
	all := AllWithoutYANG()
	full := All()
	if len(all) != 2 || len(full) != 2 {
		t.Fatalf("registry counts = %d without YANG, %d full, want 2 each", len(all), len(full))
	}
	for i, name := range []string{"alpha", "zeta"} {
		if all[i].Name != name || full[i].Name != name {
			t.Errorf("entry %d = %q without YANG, %q full, want %q", i, all[i].Name, full[i].Name, name)
		}
	}
	if full[1].YANG == nil || full[1].YANG.Name != "ze-service-conf" {
		t.Fatal("full registration lost its YANG declaration")
	}
	if LookupWithoutYANG("missing") != nil {
		t.Fatal("metadata lookup returned an unknown plugin")
	}
	check(all[1])
	one := LookupWithoutYANG("zeta")
	check(one)
	all[1].ConfigRoots[0] = "changed listed root"
	all[1].Commands[0].Columns[0] = "changed listed column"
	check(one)
	one.ConfigRoots[0] = "changed lookup root"
	one.Commands[0].Columns[0] = "changed lookup column"
	check(LookupWithoutYANG("zeta"))
	after := Lookup("zeta")
	if after.YANG == nil || after.YANG.Name != "ze-service-conf" {
		t.Fatal("full lookup lost its YANG declaration")
	}
	after.YANG = nil
	check(after)
}

// TestConfigRootsMap verifies that only plugins with config roots are included.
//
// VALIDATES: ConfigRootsMap filters to plugins that declared config roots.
// PREVENTS: Spurious config delivery to plugins that don't want it.
func TestConfigRootsMap(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg1 := validReg("wantsConfig")
	reg1.ConfigRoots = []string{"bgp"}
	reg2 := validReg("noConfig")

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}

	crm := ConfigRootsMap()
	if len(crm) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(crm))
	}
	if len(crm["wantsConfig"]) != 1 || crm["wantsConfig"][0] != "bgp" {
		t.Errorf("unexpected config roots: %v", crm["wantsConfig"])
	}
}

// TestChildConfigRoots verifies that ChildConfigRoots derives direct child
// segment names of registered nested ConfigRoots under a parent root.
//
// VALIDATES: ChildConfigRoots returns sorted deduplicated direct children for
// nested roots while ignoring exact parent matches and sibling prefixes.
// PREVENTS: parent plugins hardcoding child plugin container names.
func TestChildConfigRoots(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regBGP := validReg("bgp-parent")
	regBGP.ConfigRoots = []string{"bgp"}
	regEPE := validReg("bgp-epe-child")
	regEPE.ConfigRoots = []string{"bgp/epe"}
	regLS := validReg("bgp-ls-child")
	regLS.ConfigRoots = []string{"bgp/ls-export", "bgp/epe/extra"}
	regOther := validReg("other-prefix")
	regOther.ConfigRoots = []string{"bgp2/ignored", "environment/bmp"}

	for _, reg := range []Registration{regBGP, regEPE, regLS, regOther} {
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}

	got := ChildConfigRoots("bgp")
	want := []string{"epe", "ls-export"}
	if !slices.Equal(got, want) {
		t.Errorf("ChildConfigRoots(\"bgp\") = %v, want %v", got, want)
	}
	if got := ChildConfigRoots("environment"); !slices.Equal(got, []string{"bmp"}) {
		t.Errorf("ChildConfigRoots(\"environment\") = %v, want [bmp]", got)
	}
	if got := ChildConfigRoots("none"); got != nil {
		t.Errorf("ChildConfigRoots(\"none\") = %v, want nil", got)
	}
	if got := ChildConfigRoots(""); got != nil {
		t.Errorf("ChildConfigRoots(\"\") = %v, want nil", got)
	}
}

// TestPluginForFamily verifies family lookup returns correct plugin.
//
// VALIDATES: PluginForFamily returns the plugin handling a family.
// PREVENTS: Incorrect family routing.
func TestPluginForFamily(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("vpn")
	reg.Families = []string{"ipv4/mpls-vpn", "ipv6/mpls-vpn"}
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}

	if got := PluginForFamily("ipv4/mpls-vpn"); got != "vpn" {
		t.Errorf("ipv4/mpls-vpn -> %q, want vpn", got)
	}
	if got := PluginForFamily("unknown/fam"); got != "" {
		t.Errorf("unknown/fam -> %q, want empty", got)
	}
}

// TestRequiredPlugins verifies deduplication of required plugins.
//
// VALIDATES: RequiredPlugins returns unique plugin names for given families.
// PREVENTS: Duplicate plugin starts for multi-family plugins.
func TestRequiredPlugins(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("flowspec")
	reg.Families = []string{"ipv4/flow", "ipv6/flow"}
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}

	got := RequiredPlugins([]string{"ipv4/flow", "ipv6/flow", "ipv4/unicast"})
	if len(got) != 1 || got[0] != "flowspec" {
		t.Errorf("expected [flowspec], got %v", got)
	}
}

// TestWriteUsage verifies help text generation.
//
// VALIDATES: WriteUsage produces formatted, sorted output.
// PREVENTS: Broken help text layout.
func TestWriteUsage(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg1 := validReg("gr")
	reg1.Description = "Graceful Restart"
	reg1.RFCs = []string{"4724"}
	reg2 := validReg("flowspec")
	reg2.Description = "FlowSpec NLRI"
	reg2.RFCs = []string{"8955", "8956"}

	if err := Register(reg1); err != nil {
		t.Fatal(err)
	}
	if err := Register(reg2); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := writeUsage(&buf); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	// flowspec comes before gr alphabetically.
	if !bytes.Contains([]byte(out), []byte("flowspec")) {
		t.Error("missing flowspec in output")
	}
	if !bytes.Contains([]byte(out), []byte("gr")) {
		t.Error("missing gr in output")
	}
	if !bytes.Contains([]byte(out), []byte("RFC 4724")) {
		t.Error("missing RFC 4724 in output")
	}
	if !bytes.Contains([]byte(out), []byte("RFC 8955, 8956")) {
		t.Error("missing RFC 8955, 8956 in output")
	}
}

// TestWriteUsageEmpty verifies no output when registry is empty.
//
// VALIDATES: WriteUsage returns nil with no output for empty registry.
// PREVENTS: Spurious output or errors when no plugins registered.
func TestWriteUsageEmpty(t *testing.T) {
	t.Cleanup(func() { Reset() })

	var buf bytes.Buffer
	if err := writeUsage(&buf); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Errorf("expected empty output, got %q", buf.String())
	}
}

// TestReset verifies that Reset clears all registrations.
//
// VALIDATES: Reset removes all plugins from the registry.
// PREVENTS: Test pollution between test cases.
func TestReset(t *testing.T) {
	if err := Register(validReg("temp")); err != nil {
		t.Fatal(err)
	}
	Reset()

	if Has("temp") {
		t.Error("expected empty registry after Reset")
	}
	if len(All()) != 0 {
		t.Errorf("expected 0 registrations, got %d", len(All()))
	}
}

// --- Dependencies tests ---

// TestRegisterWithDependencies verifies that Dependencies are stored and retrievable.
//
// VALIDATES: Dependencies field stored on registration, retrievable via Lookup.
// PREVENTS: Dependencies silently dropped during registration.
func TestRegisterWithDependencies(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("plugin-a")
	reg.Dependencies = []string{"plugin-b"}
	if err := Register(reg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got := Lookup("plugin-a")
	if got == nil {
		t.Fatal("expected registration, got nil")
		return
	}
	if len(got.Dependencies) != 1 || got.Dependencies[0] != "plugin-b" {
		t.Errorf("expected Dependencies=[plugin-b], got %v", got.Dependencies)
	}
}

// TestRegisterSelfDependency verifies that a plugin cannot depend on itself.
//
// VALIDATES: Self-dependency rejected with ErrSelfDependency.
// PREVENTS: Infinite loops in dependency resolution.
func TestRegisterSelfDependency(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("self-dep")
	reg.Dependencies = []string{"self-dep"}
	err := Register(reg)
	if !errors.Is(err, ErrSelfDependency) {
		t.Errorf("expected ErrSelfDependency, got %v", err)
	}
}

// TestRegisterEmptyDependencyName verifies that empty dependency names are rejected.
//
// VALIDATES: Empty string in Dependencies rejected with ErrEmptyDependency.
// PREVENTS: Invisible dependencies that can never be resolved.
func TestRegisterEmptyDependencyName(t *testing.T) {
	t.Cleanup(func() { Reset() })

	reg := validReg("has-empty-dep")
	reg.Dependencies = []string{""}
	err := Register(reg)
	if !errors.Is(err, ErrEmptyDependency) {
		t.Errorf("expected ErrEmptyDependency, got %v", err)
	}
}

// TestResolveDependencies_NoDeps verifies that plugins without deps return unchanged.
//
// VALIDATES: ResolveDependencies returns same list when no deps declared.
// PREVENTS: Spurious plugin additions from empty resolution.
func TestResolveDependencies_NoDeps(t *testing.T) {
	t.Cleanup(func() { Reset() })

	if err := Register(validReg("standalone")); err != nil {
		t.Fatal(err)
	}

	result, err := ResolveDependencies([]string{"standalone"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 || result[0] != "standalone" {
		t.Errorf("expected [standalone], got %v", result)
	}
}

// TestResolveDependencies_DirectDep verifies that a direct dependency is added.
//
// VALIDATES: A depends on B → both in result.
// PREVENTS: Missing direct dependencies in expanded list.
func TestResolveDependencies_DirectDep(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")

	if err := Register(regA); err != nil {
		t.Fatal(err)
	}
	if err := Register(regB); err != nil {
		t.Fatal(err)
	}

	result, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	has := make(map[string]bool)
	for _, n := range result {
		has[n] = true
	}
	if !has["a"] || !has["b"] {
		t.Errorf("expected [a, b], got %v", result)
	}
}

// TestResolveDependencies_TransitiveDep verifies transitive deps are resolved.
//
// VALIDATES: A→B→C: all three in result.
// PREVENTS: Transitive dependencies not followed.
func TestResolveDependencies_TransitiveDep(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")
	regB.Dependencies = []string{"c"}
	regC := validReg("c")

	for _, r := range []Registration{regA, regB, regC} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	result, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	has := make(map[string]bool)
	for _, n := range result {
		has[n] = true
	}
	if !has["a"] || !has["b"] || !has["c"] {
		t.Errorf("expected [a, b, c], got %v", result)
	}
}

// TestResolveDependencies_AlreadyPresent verifies no duplicates when dep already requested.
//
// VALIDATES: Both A and B requested, A depends on B → B appears once.
// PREVENTS: Duplicate plugin entries in expanded list.
func TestResolveDependencies_AlreadyPresent(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")

	if err := Register(regA); err != nil {
		t.Fatal(err)
	}
	if err := Register(regB); err != nil {
		t.Fatal(err)
	}

	result, err := ResolveDependencies([]string{"a", "b"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	count := 0
	for _, n := range result {
		if n == "b" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected b once, found %d times in %v", count, result)
	}
}

// TestResolveDependencies_CircularDep verifies circular deps are detected.
//
// VALIDATES: A→B→A returns ErrCircularDependency.
// PREVENTS: Infinite loops in dependency resolution.
func TestResolveDependencies_CircularDep(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")
	regB.Dependencies = []string{"a"}

	if err := Register(regA); err != nil {
		t.Fatal(err)
	}
	if err := Register(regB); err != nil {
		t.Fatal(err)
	}

	_, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if !errors.Is(err, ErrCircularDependency) {
		t.Errorf("expected ErrCircularDependency, got %v", err)
	}
}

// TestResolveDependencies_MissingDep verifies unknown deps are detected.
//
// VALIDATES: A depends on unknown -> returns ErrMissingDependency.
// PREVENTS: Silent skip of unregistered dependencies.
func TestResolveDependencies_MissingDep(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"unknown"}

	if err := Register(regA); err != nil {
		t.Fatal(err)
	}

	_, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if !errors.Is(err, ErrMissingDependency) {
		t.Errorf("expected ErrMissingDependency, got %v", err)
	}
}

// TestResolveDependenciesOptionalPresent verifies optional deps are pulled in
// like hard deps when the named plugin IS registered.
//
// VALIDATES: spec-rs-fastpath-2-adjrib AC-1 -- OptionalDependencies behave
// identically to Dependencies when the target plugin exists.
// PREVENTS: optional dep silently skipped when it is actually available
// (would defeat the "auto-load when present" intent).
func TestResolveDependenciesOptionalPresent(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.OptionalDependencies = []string{"b"}
	regB := validReg("b")

	for _, r := range []Registration{regA, regB} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	result, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	has := make(map[string]bool)
	for _, n := range result {
		has[n] = true
	}
	if !has["a"] || !has["b"] {
		t.Errorf("expected [a, b] resolved, got %v", result)
	}
}

// TestResolveDependenciesOptionalAbsent verifies optional deps are silently
// skipped (no error) when the named plugin is NOT registered.
//
// VALIDATES: spec-rs-fastpath-2-adjrib AC-2 -- absence of optional dep does
// NOT fail resolution. Owner is responsible for a graceful fallback.
// PREVENTS: optional dep treated as hard dep (would reintroduce the
// ErrMissingDependency case this feature is designed to avoid).
func TestResolveDependenciesOptionalAbsent(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.OptionalDependencies = []string{"not-registered"}

	if err := Register(regA); err != nil {
		t.Fatal(err)
	}

	result, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 || result[0] != "a" {
		t.Errorf("expected [a] (optional dep skipped), got %v", result)
	}
}

// TestResolveDependenciesMixedDeps verifies a plugin can declare both hard
// and optional deps simultaneously. Hard deps still fail when absent;
// optional deps are picked up when present.
//
// VALIDATES: coexistence of Dependencies and OptionalDependencies on the
// same Registration.
// PREVENTS: regression where adding OptionalDependencies breaks the
// hard-dep code path.
func TestResolveDependenciesMixedDeps(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"hard"}
	regA.OptionalDependencies = []string{"soft", "missing-soft"}
	regHard := validReg("hard")
	regSoft := validReg("soft")

	for _, r := range []Registration{regA, regHard, regSoft} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	result, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	has := make(map[string]bool)
	for _, n := range result {
		has[n] = true
	}
	if !has["a"] || !has["hard"] || !has["soft"] {
		t.Errorf("expected [a, hard, soft] (missing-soft skipped), got %v", result)
	}
	if has["missing-soft"] {
		t.Errorf("missing-soft should be skipped (not registered), got %v", result)
	}
}

// TestTopologicalTiersOptionalDep verifies tier ordering honors optional
// deps when the target plugin IS in the resolved name set.
//
// VALIDATES: spec-rs-fastpath-2-adjrib -- optional dep constrains startup
// order identically to hard dep when present.
// PREVENTS: rs starting before adj-rib-in in mixed-dep deployments.
func TestTopologicalTiersOptionalDep(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regB := validReg("b")
	regA := validReg("a")
	regA.OptionalDependencies = []string{"b"}

	for _, r := range []Registration{regA, regB} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	tiers, err := TopologicalTiers([]string{"a", "b"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tiers) != 2 {
		t.Fatalf("expected 2 tiers, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 1 || tiers[0][0] != "b" {
		t.Errorf("tier 0: expected [b], got %v", tiers[0])
	}
	if len(tiers[1]) != 1 || tiers[1][0] != "a" {
		t.Errorf("tier 1: expected [a], got %v", tiers[1])
	}
}

// TestResolveDependenciesOptionalSelf rejects an optional self-dependency at
// Register time, matching hard-dep behavior.
func TestResolveDependenciesOptionalSelf(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.OptionalDependencies = []string{"a"}

	err := Register(regA)
	if !errors.Is(err, ErrSelfDependency) {
		t.Errorf("expected ErrSelfDependency, got %v", err)
	}
}

// TestResolveDependenciesOptionalEmpty rejects an empty optional-dep string.
func TestResolveDependenciesOptionalEmpty(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.OptionalDependencies = []string{""}

	err := Register(regA)
	if !errors.Is(err, ErrEmptyDependency) {
		t.Errorf("expected ErrEmptyDependency, got %v", err)
	}
}

// TestResolveDependenciesOptionalCycle rejects a cycle that runs through an
// optional edge when both endpoints are in the resolved name set.
func TestResolveDependenciesOptionalCycle(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.OptionalDependencies = []string{"b"}
	regB := validReg("b")
	regB.Dependencies = []string{"a"}

	for _, r := range []Registration{regA, regB} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	_, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
	if !errors.Is(err, ErrCircularDependency) {
		t.Errorf("expected ErrCircularDependency through optional edge, got %v", err)
	}
}

// --- TopologicalTiers tests ---

// TestTopologicalTiers verifies correct tier assignment for a direct dependency.
//
// VALIDATES: bgp-adj-rib-in (no deps) = tier 0, bgp-rs (depends on bgp-adj-rib-in) = tier 1.
// PREVENTS: Dependent plugins starting in same tier as their dependencies.
func TestTopologicalTiers(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regRIB := validReg("bgp-adj-rib-in")
	regRS := validReg("bgp-rs")
	regRS.Dependencies = []string{"bgp-adj-rib-in"}

	for _, r := range []Registration{regRIB, regRS} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	tiers, err := TopologicalTiers([]string{"bgp-adj-rib-in", "bgp-rs"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tiers) != 2 {
		t.Fatalf("expected 2 tiers, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 1 || tiers[0][0] != "bgp-adj-rib-in" {
		t.Errorf("tier 0: expected [bgp-adj-rib-in], got %v", tiers[0])
	}
	if len(tiers[1]) != 1 || tiers[1][0] != "bgp-rs" {
		t.Errorf("tier 1: expected [bgp-rs], got %v", tiers[1])
	}
}

// TestTopologicalTiersCycle verifies cycle detection returns an error.
//
// VALIDATES: A→B→A returns ErrCircularDependency.
// PREVENTS: Infinite loops or deadlocks from cyclic plugin dependencies.
func TestTopologicalTiersCycle(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")
	regB.Dependencies = []string{"a"}

	for _, r := range []Registration{regA, regB} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	_, err := TopologicalTiers([]string{"a", "b"}, nil)
	if !errors.Is(err, ErrCircularDependency) {
		t.Errorf("expected ErrCircularDependency, got %v", err)
	}
}

// TestTopologicalTiersNoDeps verifies all plugins land in tier 0 when none have deps.
//
// VALIDATES: Independent plugins all in tier 0.
// PREVENTS: Spurious tier creation for plugins without dependencies.
func TestTopologicalTiersNoDeps(t *testing.T) {
	t.Cleanup(func() { Reset() })

	for _, name := range []string{"alpha", "bravo", "charlie"} {
		if err := Register(validReg(name)); err != nil {
			t.Fatal(err)
		}
	}

	tiers, err := TopologicalTiers([]string{"alpha", "bravo", "charlie"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tiers) != 1 {
		t.Fatalf("expected 1 tier, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 3 {
		t.Errorf("tier 0: expected 3 plugins, got %d: %v", len(tiers[0]), tiers[0])
	}
}

// TestTopologicalTiersTransitive verifies transitive chain A→B→C produces 3 tiers.
//
// VALIDATES: A→B→C produces [[C], [B], [A]] (C=tier0, B=tier1, A=tier2).
// PREVENTS: Transitive dependencies collapsing into fewer tiers.
func TestTopologicalTiersTransitive(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"b"}
	regB := validReg("b")
	regB.Dependencies = []string{"c"}
	regC := validReg("c")

	for _, r := range []Registration{regA, regB, regC} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	tiers, err := TopologicalTiers([]string{"a", "b", "c"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tiers) != 3 {
		t.Fatalf("expected 3 tiers, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 1 || tiers[0][0] != "c" {
		t.Errorf("tier 0: expected [c], got %v", tiers[0])
	}
	if len(tiers[1]) != 1 || tiers[1][0] != "b" {
		t.Errorf("tier 1: expected [b], got %v", tiers[1])
	}
	if len(tiers[2]) != 1 || tiers[2][0] != "a" {
		t.Errorf("tier 2: expected [a], got %v", tiers[2])
	}
}

// TestTopologicalTiersMultipleSameTier verifies siblings share a tier.
//
// VALIDATES: B→A, C→A produces [[A], [B,C]].
// PREVENTS: Siblings unnecessarily serialized into separate tiers.
func TestTopologicalTiersMultipleSameTier(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regB := validReg("b")
	regB.Dependencies = []string{"a"}
	regC := validReg("c")
	regC.Dependencies = []string{"a"}

	for _, r := range []Registration{regA, regB, regC} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	tiers, err := TopologicalTiers([]string{"a", "b", "c"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tiers) != 2 {
		t.Fatalf("expected 2 tiers, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 1 || tiers[0][0] != "a" {
		t.Errorf("tier 0: expected [a], got %v", tiers[0])
	}
	if len(tiers[1]) != 2 {
		t.Errorf("tier 1: expected 2 plugins, got %d: %v", len(tiers[1]), tiers[1])
	}
	// Check both b and c are in tier 1 (order within tier is sorted)
	tier1 := make(map[string]bool)
	for _, name := range tiers[1] {
		tier1[name] = true
	}
	if !tier1["b"] || !tier1["c"] {
		t.Errorf("tier 1: expected {b, c}, got %v", tiers[1])
	}
}

// TestTopologicalTiersUnknownPlugin verifies external plugins go to tier 0.
//
// VALIDATES: Plugin not in registry is placed in tier 0.
// PREVENTS: External plugins being excluded or causing errors.
func TestTopologicalTiersUnknownPlugin(t *testing.T) {
	t.Cleanup(func() { Reset() })

	// Only register "known", not "external"
	if err := Register(validReg("known")); err != nil {
		t.Fatal(err)
	}

	tiers, err := TopologicalTiers([]string{"external", "known"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(tiers) != 1 {
		t.Fatalf("expected 1 tier, got %d: %v", len(tiers), tiers)
	}
	if len(tiers[0]) != 2 {
		t.Errorf("tier 0: expected 2 plugins, got %d: %v", len(tiers[0]), tiers[0])
	}
}

// TestResolveDependencies_Diamond verifies diamond deps produce no duplicates.
//
// VALIDATES: A→C, B→C: C appears once in result.
// PREVENTS: Duplicate entries from diamond dependency graphs.
func TestResolveDependencies_Diamond(t *testing.T) {
	t.Cleanup(func() { Reset() })

	regA := validReg("a")
	regA.Dependencies = []string{"c"}
	regB := validReg("b")
	regB.Dependencies = []string{"c"}
	regC := validReg("c")

	for _, r := range []Registration{regA, regB, regC} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	result, err := ResolveDependencies([]string{"a", "b"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	count := 0
	for _, n := range result {
		if n == "c" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected c once, found %d times in %v", count, result)
	}
	if len(result) != 3 {
		t.Errorf("expected 3 plugins, got %d: %v", len(result), result)
	}
}

// TestResolveDependenciesExternalNameIgnoresRegistration verifies that a name an
// `external` config block declared takes no dependency from a compiled-in
// registration of the same name.
//
// VALIDATES: an external block names another PROGRAM, whose dependencies come
// from its own declaration over the protocol. docs/architecture/plugin/plugin-system.md
// states the same rule for the declaration a plugin row shows.
// PREVENTS: starting plugins the named program never asked for. A fixture that
// ran an external observer called `ospf` made the daemon start the compiled-in
// ospf's `interface` dependency, which refuses on darwin with "no backend
// configured and no OS default available", and the daemon never came up.
func TestResolveDependenciesExternalNameIgnoresRegistration(t *testing.T) {
	t.Cleanup(func() { Reset() })

	heavy := validReg("collides")
	heavy.Dependencies = []string{"needs-a-kernel"}
	if err := Register(heavy); err != nil {
		t.Fatal(err)
	}
	if err := Register(validReg("needs-a-kernel")); err != nil {
		t.Fatal(err)
	}

	external, err := ResolveDependencies([]string{"collides"}, map[string]bool{"collides": true}, holdsNoNeed)
	if err != nil {
		t.Fatalf("external resolution: %v", err)
	}
	if len(external) != 1 || external[0] != "collides" {
		t.Errorf("an external block's name pulled in a registration's dependencies: %v", external)
	}

	// The same name, NOT declared external, still resolves from the registry:
	// the fix removes an inherited dependency, it does not remove the feature.
	registered, err := ResolveDependencies([]string{"collides"}, nil, holdsNoNeed)
	if err != nil {
		t.Fatalf("registry resolution: %v", err)
	}
	if len(registered) != 2 || !slices.Contains(registered, "needs-a-kernel") {
		t.Errorf("a registered plugin lost its dependency: %v", registered)
	}
}

// TestTopologicalTiersExternalNameTakesNoEdge verifies the ordering half of the
// same rule: a named program constrains nothing through a registration it does
// not own.
//
// VALIDATES: an external name sits at tier 0 beside the plugin its same-named
// registration declares a dependency on.
// PREVENTS: a startup order derived from a registration the running program
// never declared.
func TestTopologicalTiersExternalNameTakesNoEdge(t *testing.T) {
	t.Cleanup(func() { Reset() })

	heavy := validReg("collides")
	heavy.Dependencies = []string{"needs-a-kernel"}
	if err := Register(heavy); err != nil {
		t.Fatal(err)
	}
	if err := Register(validReg("needs-a-kernel")); err != nil {
		t.Fatal(err)
	}

	names := []string{"collides", "needs-a-kernel"}
	tiers, err := TopologicalTiers(names, map[string]bool{"collides": true})
	if err != nil {
		t.Fatalf("external tiers: %v", err)
	}
	if len(tiers) != 1 || len(tiers[0]) != 2 {
		t.Errorf("an external name took an edge from a registration it does not own: %v", tiers)
	}

	ordered, err := TopologicalTiers(names, nil)
	if err != nil {
		t.Fatalf("registry tiers: %v", err)
	}
	if len(ordered) != 2 {
		t.Errorf("a registered plugin lost its ordering: %v", ordered)
	}
}

// TestRegisterRefusesNeedOutsideOptionalDependencies proves Register refuses a
// config need it could never honor, and accepts a well-formed one.
//
// VALIDATES: AC-15. A need whose provider is not in OptionalDependencies, a
// need with an empty path or an empty path element, a need with no trigger
// value and a need with no provider are each refused with ErrInvalidConfigNeed,
// and the error names the plugin. A need whose providers are all optional
// dependencies registers.
// PREVENTS: a need that names a provider the owner never declared as an edge,
// which would refuse a config for a plugin the resolver never pulls, and a need
// whose empty path would never match any config, so it would refuse nothing.
func TestRegisterRefusesNeedOutsideOptionalDependencies(t *testing.T) {
	enrichment := []string{"flow-export", "enrichment", "bgp"}
	cases := []struct {
		name string
		need ConfigNeed
	}{
		{name: "provider outside optional dependencies", need: ConfigNeed{Path: enrichment, Value: "true", Providers: []string{"bgp-adj-rib-in"}}},
		{name: "one provider of two outside", need: ConfigNeed{Path: enrichment, Value: "true", Providers: []string{"bgp-rib", "bgp-adj-rib-in"}}},
		{name: "empty path", need: ConfigNeed{Value: "true", Providers: []string{"bgp-rib"}}},
		{name: "empty path element", need: ConfigNeed{Path: []string{"flow-export", "", "bgp"}, Value: "true", Providers: []string{"bgp-rib"}}},
		{name: "no trigger value", need: ConfigNeed{Path: enrichment, Providers: []string{"bgp-rib"}}},
		{name: "no provider", need: ConfigNeed{Path: enrichment, Value: "true"}},
		{name: "list marker first", need: ConfigNeed{Path: []string{AnyEntry, "enrichment", "bgp"}, Value: "true", Providers: []string{"bgp-rib"}}},
		{name: "list marker last", need: ConfigNeed{Path: []string{"flow-export", "enrichment", AnyEntry}, Value: "true", Providers: []string{"bgp-rib"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { Reset() })
			reg := validReg("flow-export")
			reg.OptionalDependencies = []string{"bgp-rib"}
			reg.ConfigNeeds = []ConfigNeed{tc.need}
			err := Register(reg)
			if !errors.Is(err, ErrInvalidConfigNeed) {
				t.Fatalf("expected ErrInvalidConfigNeed, got %v", err)
			}
			if !bytes.Contains([]byte(err.Error()), []byte(`"flow-export"`)) {
				t.Errorf("refusal does not name the plugin: %v", err)
			}
			if Lookup("flow-export") != nil {
				t.Error("a refused registration was stored")
			}
		})
	}

	t.Run("need through a list registers", func(t *testing.T) {
		t.Cleanup(func() { Reset() })
		reg := validReg("flow-export")
		reg.OptionalDependencies = []string{"bgp-rib"}
		reg.ConfigNeeds = []ConfigNeed{{Path: []string{"flow-export", "collector", AnyEntry, "bgp"}, Value: "true", Providers: []string{"bgp-rib"}}}
		if err := Register(reg); err != nil {
			t.Fatalf("a need crossing a list was refused: %v", err)
		}
	})

	t.Run("well-formed need registers", func(t *testing.T) {
		t.Cleanup(func() { Reset() })
		reg := validReg("flow-export")
		reg.OptionalDependencies = []string{"bgp-rib"}
		reg.ConfigNeeds = []ConfigNeed{{Path: enrichment, Value: "true", Providers: []string{"bgp-rib"}}}
		if err := Register(reg); err != nil {
			t.Fatalf("a well-formed need was refused: %v", err)
		}
		stored := Lookup("flow-export")
		if stored == nil {
			t.Fatal("the registration was not stored")
			return
		}
		if len(stored.ConfigNeeds) != 1 {
			t.Errorf("the stored registration lost its need: %+v", stored.ConfigNeeds)
		}
	})
}

// TestMissingDependencyErrorNamesTag verifies the hard-edge refusal names the
// plugin, the dependency and the build tags that carry it, with both fixes on
// the last line, and never guesses a tag for a name no build registers.
//
// VALIDATES: spec-plugin-optional-dependency-refusal AC-22 (the message every
// load path shows names the tag from the generated table) and AC-23 (an
// ungated, unregistered dependency is named as unknown to every build);
// spec-operator-errors-name-the-fix AC-10 (a compiled-out dependency names the
// ze_ build tags and both fixes, in the opererr three-part layout).
// PREVENTS: an operator told only "missing dependency" with no way to know which
// build carries it, and a refusal that invents a tag for a typo.
// METHOD: resolve a plugin whose dependency is the real gated name bgp-bmp
// (two nested tags in gated_plugins_gen.go), then one whose dependency no
// build of this tree registers, and compare the whole rendered text.
func TestMissingDependencyErrorNamesTag(t *testing.T) {
	cases := []struct {
		name       string
		dependency string
		tags       []string
		want       string
	}{
		{
			name:       "gated dependency names its nested tags",
			dependency: "bgp-bmp",
			tags:       []string{"ze_bgp", "ze_bmp"},
			want: `plugin "a" needs plugin "bgp-bmp", and this build of ze was compiled without it` + "\n" +
				`"a" does not work without "bgp-bmp", so ze refuses to start it` + "\n" +
				`fix: rebuild ze with ze_bgp ze_bmp added to its -tags list, or remove the configuration that loads "a"`,
		},
		{
			name:       "unknown dependency names no tag",
			dependency: "no-such-plugin",
			tags:       nil,
			want: `plugin "a" needs plugin "no-such-plugin", and no build of ze includes a plugin called "no-such-plugin"` + "\n" +
				`"a" does not work without "no-such-plugin", so ze refuses to start it` + "\n" +
				`fix: remove the configuration that loads "a", and report the unknown dependency "no-such-plugin" to the ze developers`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() { Reset() })

			reg := validReg("a")
			reg.Dependencies = []string{tc.dependency}
			if err := Register(reg); err != nil {
				t.Fatal(err)
			}

			_, err := ResolveDependencies([]string{"a"}, nil, holdsNoNeed)
			if !errors.Is(err, ErrMissingDependency) {
				t.Fatalf("errors.Is(err, ErrMissingDependency) = false, err = %v", err)
			}
			var missing *MissingDependencyError
			if !errors.As(err, &missing) {
				t.Fatalf("error is not a *MissingDependencyError: %T %v", err, err)
			}
			if missing.Plugin != "a" {
				t.Errorf("Plugin = %q, want %q", missing.Plugin, "a")
			}
			if missing.Dependency != tc.dependency {
				t.Errorf("Dependency = %q, want %q", missing.Dependency, tc.dependency)
			}
			if !slices.Equal(missing.Tags, tc.tags) {
				t.Errorf("Tags = %v, want %v", missing.Tags, tc.tags)
			}
			if got := err.Error(); got != tc.want {
				t.Errorf("message:\n got %q\nwant %q", got, tc.want)
			}
			var operator *opererr.Error
			if !errors.As(err, &operator) {
				t.Fatalf("errors.As(err, *opererr.Error) = false, err = %v", err)
			}
			if operator.Error() != tc.want {
				t.Errorf("operator error:\n got %q\nwant %q", operator.Error(), tc.want)
			}
		})
	}
}

// holdsNoNeed is the NeedHolds of a config that sets nothing. The tests that
// pass it register no ConfigNeed, so it is never called there; it stands in
// for the config those resolutions would have been given.
func holdsNoNeed(string, ConfigNeed) bool { return false }

// TestResolveDependenciesPullsNeededProviderOnlyWhenNeedHolds proves the
// conditional pull.
//
// VALIDATES: an optional provider a ConfigNeed names is pulled only when the
// config holds that need, and is then ordered before its owner (AC-5, AC-6);
// an optional provider no need names is pulled whatever the config (AC-17);
// the predicate is asked with the owner's name and its declared need; a nil
// predicate is refused (R-5); a need naming more than one provider is a set
// of alternatives and pulls none of them when it holds, although every one is
// compiled in.
// PREVENTS: flow export starting the BGP RIB with enrichment off, a caller
// resolving with no config as though no need held, and anomaly or DDoS
// detection starting every flow source (flow export, then interface) when the
// operator configured one or none.
func TestResolveDependenciesPullsNeededProviderOnlyWhenNeedHolds(t *testing.T) {
	t.Cleanup(func() { Reset() })

	need := ConfigNeed{Path: []string{"owner-root", "enrichment", "rib"}, Value: "true", Providers: []string{"needed-provider"}}
	owner := validReg("need-owner")
	owner.OptionalDependencies = []string{"needed-provider", "plain-provider"}
	owner.ConfigNeeds = []ConfigNeed{need}
	anyOfOwner := validReg("any-of-owner")
	anyOfOwner.OptionalDependencies = []string{"source-a", "source-b"}
	anyOfOwner.ConfigNeeds = []ConfigNeed{{
		Path: []string{"detect-root", "enabled"}, Value: "true", Providers: []string{"source-a", "source-b"},
	}}
	registrations := []Registration{
		owner, validReg("needed-provider"), validReg("plain-provider"),
		anyOfOwner, validReg("source-a"), validReg("source-b"),
	}
	for _, reg := range registrations {
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("need does not hold", func(t *testing.T) {
		var asked []string
		holds := func(ownerName string, asking ConfigNeed) bool {
			asked = append(asked, ownerName+" "+strings.Join(asking.Path, " ")+" "+asking.Value)
			return false
		}
		resolved, err := ResolveDependencies([]string{"need-owner"}, nil, holds)
		if err != nil {
			t.Fatalf("ResolveDependencies: %v", err)
		}
		if slices.Contains(resolved, "needed-provider") {
			t.Errorf("provider pulled although its need does not hold: %v", resolved)
		}
		if !slices.Contains(resolved, "plain-provider") {
			t.Errorf("provider no need names was not pulled: %v", resolved)
		}
		if !slices.Equal(asked, []string{"need-owner owner-root enrichment rib true"}) {
			t.Errorf("predicate asked %q, want the owner and its one need", asked)
		}
	})

	t.Run("need holds", func(t *testing.T) {
		holds := func(string, ConfigNeed) bool { return true }
		resolved, err := ResolveDependencies([]string{"need-owner"}, nil, holds)
		if err != nil {
			t.Fatalf("ResolveDependencies: %v", err)
		}
		for _, provider := range []string{"needed-provider", "plain-provider"} {
			if !slices.Contains(resolved, provider) {
				t.Errorf("provider %s not pulled when the need holds: %v", provider, resolved)
			}
		}
		tiers, err := TopologicalTiers(resolved, nil)
		if err != nil {
			t.Fatalf("TopologicalTiers: %v", err)
		}
		tierOf := make(map[string]int)
		for index, tier := range tiers {
			for _, name := range tier {
				tierOf[name] = index
			}
		}
		if tierOf["needed-provider"] >= tierOf["need-owner"] {
			t.Errorf("needed provider not ordered before its owner: %v", tiers)
		}
	})

	t.Run("any-of need holds", func(t *testing.T) {
		holds := func(string, ConfigNeed) bool { return true }
		resolved, err := ResolveDependencies([]string{"any-of-owner"}, nil, holds)
		if err != nil {
			t.Fatalf("ResolveDependencies: %v", err)
		}
		if !slices.Contains(resolved, "any-of-owner") {
			t.Fatalf("owner missing from the resolved set: %v", resolved)
		}
		for _, provider := range []string{"source-a", "source-b"} {
			if slices.Contains(resolved, provider) {
				t.Errorf("alternative %s pulled by an any-of need: %v", provider, resolved)
			}
		}
	})

	t.Run("no config", func(t *testing.T) {
		resolved, err := ResolveDependencies([]string{"need-owner"}, nil, nil)
		if !errors.Is(err, ErrConfigNeedsUnanswered) {
			t.Fatalf("nil NeedHolds answered %v, %v; want ErrConfigNeedsUnanswered", resolved, err)
		}
	})
}

// TestAddConfigNeed proves that an augmenting plugin can register a ConfigNeed
// and its optional dependency onto an already-registered owner, that invalid
// needs fail without mutating the registry, and that ResolveDependencies pulls
// the provider only when the matching path holds a value and not for sibling
// leaves such as cidr.
//
// VALIDATES: AddConfigNeed, AnyValue, optionalProviderPulled, ResolveDependencies.
// PREVENTS: Pulling a live-source provider on a cidr-only policy config or
// mutating a registration on a rejected ConfigNeed.
func TestAddConfigNeed(t *testing.T) {
	t.Cleanup(func() { Reset() })

	if err := Register(validReg("policy-owner")); err != nil {
		t.Fatalf("register policy-owner: %v", err)
	}
	if err := Register(validReg("address-group")); err != nil {
		t.Fatalf("register address-group: %v", err)
	}

	// An owner that is not registered yet may register later, so the need waits
	// (TestInstanceNeedIndependentOfInitOrder) and registers no plugin itself.
	if err := AddConfigNeed("unknown-owner", ConfigNeed{
		Path:      []string{"policy", "address-group", AnyEntry, "url"},
		Value:     AnyValue,
		Providers: []string{"address-group"},
	}); err != nil {
		t.Fatalf("AddConfigNeed on an owner not registered yet: %v", err)
	}
	if Lookup("unknown-owner") != nil {
		t.Fatal("AddConfigNeed registered the owner it waits for")
	}

	invalidCases := []struct {
		name string
		need ConfigNeed
		want error
	}{
		{
			name: "empty path",
			need: ConfigNeed{Value: AnyValue, Providers: []string{"address-group"}},
			want: ErrInvalidConfigNeed,
		},
		{
			name: "empty value",
			need: ConfigNeed{Path: []string{"policy", "address-group", AnyEntry, "url"}, Providers: []string{"address-group"}},
			want: ErrInvalidConfigNeed,
		},
		{
			name: "no providers",
			need: ConfigNeed{Path: []string{"policy", "address-group", AnyEntry, "url"}, Value: AnyValue},
			want: ErrInvalidConfigNeed,
		},
		{
			name: "empty provider",
			need: ConfigNeed{Path: []string{"policy", "address-group", AnyEntry, "url"}, Value: AnyValue, Providers: []string{""}},
			want: ErrEmptyDependency,
		},
		{
			name: "self dependency",
			need: ConfigNeed{Path: []string{"policy", "address-group", AnyEntry, "url"}, Value: AnyValue, Providers: []string{"policy-owner"}},
			want: ErrSelfDependency,
		},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			err := AddConfigNeed("policy-owner", tc.need)
			if !errors.Is(err, tc.want) {
				t.Fatalf("AddConfigNeed(%s) = %v, want %v", tc.name, err, tc.want)
			}
			stored := Lookup("policy-owner")
			if len(stored.ConfigNeeds) != 0 || len(stored.OptionalDependencies) != 0 {
				t.Fatalf("invalid AddConfigNeed mutated registration: needs=%+v optDeps=%v", stored.ConfigNeeds, stored.OptionalDependencies)
			}
		})
	}

	urlPath := []string{"policy", "address-group", AnyEntry, "url"}
	urlProviders := []string{"address-group"}
	urlNeed := ConfigNeed{Path: urlPath, Value: AnyValue, Providers: urlProviders}
	if err := AddConfigNeed("policy-owner", urlNeed); err != nil {
		t.Fatalf("AddConfigNeed(url): %v", err)
	}
	// Mutating caller slices after AddConfigNeed must not reach stored state.
	urlPath[3] = "mutated"
	urlProviders[0] = "mutated"

	// Adding an identical need again is a no-op (no duplicate entry or dep).
	if err := AddConfigNeed("policy-owner", ConfigNeed{
		Path:      []string{"policy", "address-group", AnyEntry, "url"},
		Value:     AnyValue,
		Providers: []string{"address-group"},
	}); err != nil {
		t.Fatalf("duplicate AddConfigNeed(url): %v", err)
	}

	// Adding a second need for the same provider adds the need once and keeps one optional dep.
	if err := AddConfigNeed("policy-owner", ConfigNeed{
		Path:      []string{"policy", "address-group", AnyEntry, "dns"},
		Value:     AnyValue,
		Providers: []string{"address-group"},
	}); err != nil {
		t.Fatalf("AddConfigNeed(dns): %v", err)
	}

	stored := Lookup("policy-owner")
	if !slices.Equal(stored.OptionalDependencies, []string{"address-group"}) {
		t.Fatalf("OptionalDependencies = %v, want [address-group]", stored.OptionalDependencies)
	}
	if len(stored.ConfigNeeds) != 2 {
		t.Fatalf("ConfigNeeds len = %d, want 2: %+v", len(stored.ConfigNeeds), stored.ConfigNeeds)
	}
	if !slices.Equal(stored.ConfigNeeds[0].Path, []string{"policy", "address-group", AnyEntry, "url"}) {
		t.Fatalf("stored path mutated by caller: %v", stored.ConfigNeeds[0].Path)
	}

	// A config with only sibling leaves (cidr) does not satisfy either need, so
	// address-group is not pulled.
	cidrOnlyHolds := func(_ string, need ConfigNeed) bool {
		return need.Path[len(need.Path)-1] == "cidr"
	}
	resolved, err := ResolveDependencies([]string{"policy-owner"}, nil, cidrOnlyHolds)
	if err != nil {
		t.Fatalf("ResolveDependencies(cidr only): %v", err)
	}
	if slices.Contains(resolved, "address-group") {
		t.Fatalf("address-group pulled for cidr-only config: %v", resolved)
	}

	// A config with a url leaf satisfies the url need and pulls address-group.
	urlPresentHolds := func(_ string, need ConfigNeed) bool {
		return need.Path[len(need.Path)-1] == "url" && need.Value == AnyValue
	}
	resolved, err = ResolveDependencies([]string{"policy-owner"}, nil, urlPresentHolds)
	if err != nil {
		t.Fatalf("ResolveDependencies(url present): %v", err)
	}
	if !slices.Contains(resolved, "address-group") {
		t.Fatalf("address-group not pulled when url need holds: %v", resolved)
	}
}
