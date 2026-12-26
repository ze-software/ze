// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 rationalization contract tests for OSPF
// Related: register.go, cmd_show.go, cmd_pipes.go, debug_wiring.go

package ospf

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// stage4SurvivingOSPFCommands is the exact Choice C-2(a) surviving show command set:
// 13 OSPFv2 + 9 OSPFv3 = 22 commands. The hidden command `show rib ospf` is forwarded to
// (cmdShowRIBProvider) is not among them: no operator types it.
var stage4SurvivingOSPFCommands = []string{
	// OSPFv2 (13).
	cmdShowProcess,
	cmdShowInstance,
	cmdShowGracefulRestart,
	cmdShowSegmentRouting,
	cmdShowNeighbor,
	cmdShowInterface,
	cmdShowDatabase,
	cmdShowDatabaseRI,
	cmdShowTEDatabase,
	cmdShowVirtualLinks,
	cmdShowBorderRouters,
	cmdShowSPF,
	cmdShowLDPSync,
	// OSPFv3 (9).
	cmdShowIPv6,
	cmdShowIPv6Instance,
	cmdShowIPv6Interface,
	cmdShowIPv6GracefulRestart,
	cmdShowIPv6SegmentRouting,
	cmdShowIPv6Database,
	cmdShowIPv6DatabaseRI,
	cmdShowIPv6Neighbor,
	cmdShowIPv6SPF,
}

// stage4RetiredOSPFCommands is the exact set of 25 retired show ospf* subcommands.
var stage4RetiredOSPFCommands = []string{
	// 11 detail subcommands.
	"show ospf interface detail",
	"show ospf neighbor detail",
	"show ospf spf detail",
	"show ospf database opaque-link detail",
	"show ospf database opaque-area detail",
	"show ospf database opaque-as detail",
	"show ospf ipv6 interface detail",
	"show ospf ipv6 neighbor detail",
	"show ospf ipv6 spf detail",
	"show ospf ipv6 database detail",
	"show ospf ipv6 database router detail",
	// 9 OSPFv2 LSA-type subcommands.
	"show ospf database router",
	"show ospf database network",
	"show ospf database summary",
	"show ospf database asbr-summary",
	"show ospf database external",
	"show ospf database nssa-external",
	"show ospf database opaque-link",
	"show ospf database opaque-area",
	"show ospf database opaque-as",
	// 3 OSPFv3 scope subcommands.
	"show ospf ipv6 database scope link",
	"show ospf ipv6 database scope area",
	"show ospf ipv6 database scope as",
	// Extended + duplicate segment-routing view.
	"show ospf ipv6 database extended",
	"show ospf ipv6 database segment-routing",
}

func registerOSPFPipesForStage4Test(t *testing.T) {
	t.Helper()
	const owner = "test-ospf-stage4"
	var filters []command.PluginPipeFilter
	for _, decl := range pipeDecls() {
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		if !ok {
			t.Fatalf("unknown pipe arg kind %q on %q (%q)", decl.Argument, decl.Name, decl.Command)
		}
		var keyKinds map[string]string
		for _, kv := range decl.KeyValues {
			if keyKinds == nil {
				keyKinds = make(map[string]string, len(decl.KeyValues))
			}
			keyKinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
				KeyKinds:    keyKinds,
			},
		})
	}
	decls := commandDecls()
	if err := rpc.ValidateCommandDeclarations(decls, pipeDecls()); err != nil {
		t.Fatalf("ValidateCommandDeclarations: %v", err)
	}
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	// The default selectors, as Stage 1 records them, so
	// command.CanonicalLine judges the words typed after a command.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)); err != nil {
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
	declared, err := command.PluginShapesFromDecls(decls)
	if err != nil {
		t.Fatalf("PluginShapesFromDecls: %v", err)
	}
	if err := command.RegisterPluginShapes(owner, declared); err != nil {
		t.Fatalf("RegisterPluginShapes: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginShapes(owner) })
}

func newStage4TestEngines(t *testing.T) (*engine, *instanceManager, *v6EngineSet) {
	t.Helper()
	rid := types.RouterID{10, 0, 0, 1}
	v4 := newEngine(transport.New(&fakeBackend{}))
	cfg := ospfConfig{
		RouterID: rid,
		Areas:    []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}},
		Interfaces: []interfaceConfig{{
			Name:          "eth0",
			AreaID:        types.BackboneArea,
			NetworkType:   types.NetworkBroadcast,
			Enabled:       true,
			Passive:       true,
			Cost:          10,
			Priority:      1,
			HelloInterval: 10,
			DeadInterval:  40,
		}},
	}
	v4.setConfig(cfg)
	if err := v4.initializeState(cfg); err != nil {
		t.Fatalf("v4 initializeState: %v", err)
	}
	v4.mu.Lock()
	v4.startInterfaceLocked(cfg.Interfaces[0])
	v4.mu.Unlock()
	t.Cleanup(func() {
		v4.mu.Lock()
		if rt := v4.interfaces["eth0"]; rt != nil {
			rt.Stop()
		}
		v4.mu.Unlock()
	})
	// Seed a Router-LSA, an AS-External-LSA, and an Opaque-Area LSA into the v4 LSDB.
	originateStage4V4LSAs(t, v4, rid)

	inst := newInstanceManager(v4, func(uint8) *engine {
		return newEngine(transport.New(&fakeBackend{}))
	}, nil)

	e6 := newV6DecodeEngine(t, rid)
	e6.cfg.Interfaces = []interfaceConfig{{Name: "eth0", AreaID: types.BackboneArea}}
	originateV6Router(t, e6, rid, types.BackboneArea)
	// Seed a link-local Link-LSA, an AS-scope External-LSA, and an RFC 8362 E-Router LSA.
	originateV6Raw(t, e6, ospfv3types.LSTypeLink, rid, types.BackboneArea, []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	originateV6Raw(t, e6, ospfv3types.LSTypeASExternal, rid, types.BackboneArea, []byte{0, 0, 0, 10, 0, 0, 0, 0})
	originateV6Raw(t, e6, ospfv3types.LSTypeERouter, rid, types.BackboneArea, []byte{0, 0, 0, 0})

	e4v3 := newEngineWithCodecAF(transport.New(&fakeBackend{}), v6Codec{}, afIPv4Unicast)
	e4v3.cfg.RouterID = rid
	e4v3.lsdb.SetSelfRouterID(rid)
	e4v3.cfg.Interfaces = []interfaceConfig{{Name: "eth1", AreaID: types.BackboneArea}}
	originateV6Router(t, e4v3, rid, types.BackboneArea)

	v6 := &v6EngineSet{
		engines: map[addressFamily]*engine{
			afIPv6Unicast: e6,
			afIPv4Unicast: e4v3,
		},
	}
	return v4, inst, v6
}

func originateStage4V4LSAs(t *testing.T, e *engine, rid types.RouterID) {
	t.Helper()
	// Type 1 Router-LSA.
	rBody := packet.RouterLSA{}
	rBytes := make([]byte, rBody.EncodedLen())
	rBody.WriteTo(rBytes, 0)
	rKey := types.LSAKey{Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(rid), AdvertisingRouter: rid}
	e.lsdb.OriginateSelf(types.BackboneArea, rKey, rBytes, func(seq types.LSSequenceNumber, purge bool) packet.LSA {
		hdr := packet.LSAHeader{
			Age:               0,
			Options:           types.OptionE,
			Type:              types.LSTypeRouter,
			LinkStateID:       types.LinkStateID(rid),
			AdvertisingRouter: rid,
			Sequence:          seq,
		}
		if purge {
			hdr.Age = types.LSAge(types.MaxAge)
		}
		return packet.LSA{Header: hdr, Router: &rBody}
	})

	// Type 10 Opaque-Area LSA (private-use type 200, one generic TLV).
	originateOpaque(t, e, rid, 200, 1, wellFormedTLV(1, []byte{0xde, 0xad, 0xbe, 0xef}))
}

func execOSPFStage4JSON(t *testing.T, e *engine, inst *instanceManager, v6 *v6EngineSet, cmd string, pipes []sdk.PipeOperation) []byte {
	t.Helper()
	status, data, err := executeOSPFCommand(e, inst, v6, cmd, nil, pipes)
	if err != nil {
		t.Fatalf("%s (pipes=%+v): unexpected error: %v", cmd, pipes, err)
	}
	if status != ospfStatusDone {
		t.Fatalf("%s (pipes=%+v): status = %q, want %q", cmd, pipes, status, ospfStatusDone)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("%s: marshal failed: %v", cmd, err)
	}
	return raw
}

func decodeStage4Object(t *testing.T, cmd string, raw []byte) map[string]any {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("%s: expected JSON object, got %s: %v", cmd, string(raw), err)
	}
	return obj
}

// TestOSPFStage4SurvivingCommandSet verifies the exact 22 surviving show ospf* commands
// (Choice C-2(a)), zero retired commands, registry vs sdk parity, and Stage 1 PipeDecl bounds.
//
// VALIDATES: AC-1, AC-6 for OSPF.
// PREVENTS: retired detail/LSA-type/scope/extended/duplicate subcommands lingering in
// commandDecls, pluginserver RPCs, or v3Views, or registry/sdk declaration drift.
func TestOSPFStage4SurvivingCommandSet(t *testing.T) {
	decls := commandDecls()
	showDecls := make(map[string]sdk.CommandDecl, len(stage4SurvivingOSPFCommands))
	for _, d := range decls {
		if strings.HasPrefix(d.Name, "show ospf") {
			if _, dup := showDecls[d.Name]; dup {
				t.Errorf("duplicate CommandDecl %q", d.Name)
			}
			showDecls[d.Name] = d
		}
	}
	if len(showDecls) != len(stage4SurvivingOSPFCommands)+1 {
		t.Fatalf("show ospf* CommandDecl count = %d, want the %d surviving commands and the provider's hidden command",
			len(showDecls), len(stage4SurvivingOSPFCommands))
	}
	// Whether a command is hidden is its node's ze:hidden, on the node or an
	// ancestor, so each surviving command is judged on the registered tree.
	tree := configyang.BuildCommandTree(loadOSPFModel(t))
	// The hidden command of the ospf provider of show rib is plumbing a show rib
	// line is forwarded to, never typed: its node MUST be hidden.
	if hidden := strings.Fields(cmdShowRIBProvider); !command.HiddenAtPath(tree, hidden) {
		t.Errorf("provider command %q must be hidden", cmdShowRIBProvider)
	}
	for _, want := range stage4SurvivingOSPFCommands {
		path := strings.Fields(want)
		if command.FindNode(tree, path) == nil {
			t.Errorf("surviving command %q has no node in the registered command schema", want)
		} else if command.HiddenAtPath(tree, path) {
			t.Errorf("surviving command %q must not be hidden", want)
		}
		d, ok := showDecls[want]
		if !ok {
			t.Errorf("surviving command %q missing from commandDecls()", want)
			continue
		}
		if d.Shape == "" {
			t.Errorf("surviving command %q declares empty Shape", want)
		}
		if d.Shape == rpc.AnswerTypeTable && len(d.Columns) == 0 {
			t.Errorf("surviving tab command %q declares empty Columns", want)
		}
	}
	for _, retired := range stage4RetiredOSPFCommands {
		if _, found := showDecls[retired]; found {
			t.Errorf("retired command %q still present in commandDecls()", retired)
		}
		if _, found := v3Views[retired]; found {
			t.Errorf("retired command %q still present in v3Views", retired)
		}
	}

	// Verify builtin RPC proxy parity.
	proxyCommands := make(map[string]bool)
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if strings.HasPrefix(reg.PluginCommand, "show ospf") {
			proxyCommands[reg.PluginCommand] = true
		}
	}
	if len(proxyCommands) != len(stage4SurvivingOSPFCommands)+1 {
		t.Errorf("show ospf* builtin RPC proxy count = %d, want the %d surviving commands and the provider's hidden command",
			len(proxyCommands), len(stage4SurvivingOSPFCommands))
	}
	if !proxyCommands[cmdShowRIBProvider] {
		t.Errorf("provider command %q missing from pluginserver.AllBuiltinRPCs()", cmdShowRIBProvider)
	}
	for _, want := range stage4SurvivingOSPFCommands {
		if !proxyCommands[want] {
			t.Errorf("surviving command %q missing from pluginserver.AllBuiltinRPCs()", want)
		}
	}
	for _, retired := range stage4RetiredOSPFCommands {
		if proxyCommands[retired] {
			t.Errorf("retired command %q still registered in pluginserver.AllBuiltinRPCs()", retired)
		}
	}

	// Verify registry.Registration parity with commandDecls() and pipeDecls().
	reg := registry.Lookup(Namespace)
	if reg == nil {
		t.Fatalf("registry.Lookup(%q) returned nil", Namespace)
	}
	if !slices.EqualFunc(reg.Commands, decls, func(a, b rpc.CommandDecl) bool {
		return a.Name == b.Name && a.Shape == b.Shape &&
			slices.Equal(a.Columns, b.Columns) && slices.Equal(a.AddressFields, b.AddressFields)
	}) {
		t.Errorf("registry.Registration.Commands diverges from commandDecls()")
	}
	pipes := pipeDecls()
	if len(pipes) > 32 {
		t.Fatalf("pipeDecls() length = %d, exceeds Stage 1 maxPipes = 32", len(pipes))
	}
	if !slices.EqualFunc(reg.Pipes, pipes, func(a, b rpc.PipeDecl) bool {
		return a.Command == b.Command && a.Name == b.Name &&
			a.Argument == b.Argument && slices.Equal(a.Keys, b.Keys)
	}) {
		t.Errorf("registry.Registration.Pipes diverges from pipeDecls()")
	}
	for _, p := range pipes {
		if _, owned := showDecls[p.Command]; !owned {
			t.Errorf("pipeDecl %q targets undeclared command %q", p.Name, p.Command)
		}
		if _, known := command.PipeArgKindNamed(p.Argument); !known {
			t.Errorf("pipeDecl %q on %q has invalid argument kind %q", p.Name, p.Command, p.Argument)
		}
		if len(p.Keys) > 0 && p.Argument != ospfPipeArgText {
			t.Errorf("pipeDecl %q on %q declares Keys with argument %q, want text", p.Name, p.Command, p.Argument)
		}
	}
}

// TestOSPFStage4PayloadContractsAll25Commands checks the payload contract of
// every surviving show ospf* command and of the ospf provider's hidden command,
// plain and under | fast-reroute, on both populated and empty engines. The
// name predates the deletion of the three route commands: the set is the 22
// surviving commands plus the provider.
//
// VALIDATES: AC-1, AC-6 payload envelope, kebab-case keys, column-orders, address-fields,
// and all 5 shipped renderers across the 22 surviving OSPF/OSPFv3 commands and the
// show rib ospf provider's answer.
// PREVENTS: bare JSON arrays, null list slices, undeclared shapes/columns, or mismatched
// column/address-field declarations on any OSPF command.
func TestOSPFStage4PayloadContractsAll25Commands(t *testing.T) {
	registerOSPFPipesForStage4Test(t)

	t.Run("populated", func(t *testing.T) {
		v4, inst, v6 := newStage4TestEngines(t)
		for _, cmd := range stage4SurvivingOSPFCommands {
			t.Run(cmd, func(t *testing.T) {
				raw := execOSPFStage4JSON(t, v4, inst, v6, cmd, nil)
				if len(raw) == 0 || raw[0] != '{' {
					t.Fatalf("%s returned non-object payload: %s", cmd, string(raw))
				}
				assertOSPFStage4Payload(t, cmd, raw)
			})
		}
		assertOSPFStage4ProviderPayloads(t, v4, inst, v6)
	})

	t.Run("empty", func(t *testing.T) {
		v4 := newEngine(transport.New(&fakeBackend{}))
		inst := newInstanceManager(v4, func(uint8) *engine {
			return newEngine(transport.New(&fakeBackend{}))
		}, nil)
		v6 := newV6EngineSet()
		for _, cmd := range stage4SurvivingOSPFCommands {
			t.Run(cmd, func(t *testing.T) {
				raw := execOSPFStage4JSON(t, v4, inst, v6, cmd, nil)
				if len(raw) == 0 || raw[0] != '{' {
					t.Fatalf("%s (empty) returned non-object payload: %s", cmd, string(raw))
				}
				assertOSPFStage4Payload(t, cmd, raw)
			})
		}
		assertOSPFStage4ProviderPayloads(t, v4, inst, v6)
	})
}

// assertOSPFStage4ProviderPayloads runs the ospf provider's hidden command
// through the plugin's command path, plain and under | fast-reroute, and
// checks each answer's payload contract.
func assertOSPFStage4ProviderPayloads(t *testing.T, v4 *engine, inst *instanceManager, v6 *v6EngineSet) {
	t.Helper()
	for _, view := range []struct {
		name  string
		pipes []sdk.PipeOperation
	}{
		{"plain", nil},
		{ribViewFastReroute, []sdk.PipeOperation{{Name: ribViewFastReroute}}},
	} {
		t.Run(cmdShowRIBProvider+" "+view.name, func(t *testing.T) {
			raw := execOSPFStage4JSON(t, v4, inst, v6, cmdShowRIBProvider, view.pipes)
			if len(raw) == 0 || raw[0] != '{' {
				t.Fatalf("%s (%s) returned non-object payload: %s", cmdShowRIBProvider, view.name, string(raw))
			}
			assertOSPFStage4Payload(t, cmdShowRIBProvider, raw)
		})
	}
}

// VALIDATES: AC-1, every OSPF subject has both standard views.
// PREVENTS: a view disappearing from help or becoming a no-op when the
// dispatcher divides work between the plugin and the generic renderer.
func TestOSPFStage4StandardViews(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	v4, inst, v6 := newStage4TestEngines(t)
	for _, cmd := range stage4SurvivingOSPFCommands {
		operations := command.PipeOperationsForCommand(cmd)
		for _, view := range []string{"status", "summary"} {
			t.Run(cmd+" | "+view, func(t *testing.T) {
				if !slices.ContainsFunc(operations, func(op command.PipeOperationEntry) bool {
					return op.Name == view && op.Available == command.PipeAvailableAlways
				}) {
					t.Fatalf("%s does not advertise | %s", cmd, view)
				}
				line, err := command.ReadDispatchLine(cmd + " | " + view)
				if err != nil {
					t.Fatal(err)
				}
				if err := line.ResidualRefusal(); err != nil {
					t.Fatal(err)
				}
				var pipes []sdk.PipeOperation
				for _, op := range line.DeclaredOperations() {
					pipes = append(pipes, sdk.PipeOperation(op))
				}
				raw := execOSPFStage4JSON(t, v4, inst, v6, cmd, pipes)
				answer, text, failure := line.ApplyAnswerStep(string(raw))
				if text || failure != "" {
					t.Fatalf("want JSON view, got text=%t failure=%q", text, failure)
				}
				obj := decodeStage4Object(t, cmd, []byte(answer))
				delete(obj, "pipe")
				if len(obj) == 0 {
					t.Fatal("view returned no data")
				}
				for key, value := range obj {
					if _, list := value.([]any); list && key != "address-families" {
						t.Errorf("view retained raw collection %q", key)
					}
				}
			})
		}
	}
}

// VALIDATES: AC-1, AC-13, the default and typed keys of every OSPF selector.
// PREVENTS: losing a filter or accepting the other version's LSA vocabulary.
func TestOSPFStage4LimitKeys(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	af := map[string]string{"address-family": "ospf-address-family"}
	for _, tc := range []struct {
		cmd, defaultKey string
		kinds           map[string]string
	}{
		{cmdShowDatabase, "type", map[string]string{"type": "ospf-lsa-type"}},
		{cmdShowDatabaseRI, "address-family", af},
		{cmdShowIPv6Database, "type", map[string]string{
			"type": "ospfv3-lsa-type", "scope": "ospf-lsa-scope", "address-family": "ospf-address-family",
		}},
		{cmdShowIPv6DatabaseRI, "address-family", af},
		{cmdShowNeighbor, "router-id", map[string]string{"router-id": "ospf-router-id", "interface": "name"}},
		{cmdShowInterface, "name", map[string]string{"name": "name"}},
		{cmdShowIPv6Neighbor, "address-family", map[string]string{
			"address-family": "ospf-address-family", "router-id": "ospf-router-id", "interface": "name",
		}},
		{cmdShowIPv6Interface, "address-family", map[string]string{
			"address-family": "ospf-address-family", "name": "name",
		}},
		{cmdShowIPv6SPF, "address-family", af},
		{cmdShowIPv6GracefulRestart, "address-family", af},
		{cmdShowIPv6SegmentRouting, "address-family", af},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			selector, found := command.DefaultSelectorForCommand(tc.cmd)
			if key, ok := selector.Key(); !found || !ok || key != tc.defaultKey {
				t.Errorf("default key = %q, want %q", key, tc.defaultKey)
			}
			for _, op := range command.PipeFiltersForCommand(tc.cmd) {
				if op.Name != "limit" {
					continue
				}
				for key, kind := range tc.kinds {
					if !slices.Contains(op.Keys, key) || op.KeyKinds[key] != kind {
						t.Errorf("want | limit %s of kind %q, got %+v", key, kind, op)
					}
				}
				return
			}
			t.Fatal("missing | limit")
		})
	}
}

// TestOSPFStage4PipesAndBoundaries verifies | status, | summary, | depth 2, | recursive,
// | limit type, | limit scope, | limit address-family, and RegisterChildBoundary isolation.
//
// VALIDATES: AC-1 pipe behavior and child-boundary isolation.
// PREVENTS: pipe filtering regressions, detail expansion failure, or parent pipes leaking
// onto distinct child subjects.
func TestOSPFStage4PipesAndBoundaries(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	v4, inst, v6 := newStage4TestEngines(t)

	// 1. Pipe partitioner accepts valid chains and rejects child-boundary leaks.
	validChains := []string{
		"show ospf | status",
		"show ospf | summary",
		"show ospf neighbor | depth 2",
		"show ospf neighbor | recursive",
		"show ospf interface | depth 2",
		"show ospf interface | recursive",
		"show ospf spf | recursive",
		"show ospf database | limit type router",
		"show ospf database | limit type opaque-area | recursive",
		"show ospf database router-information | limit address-family ipv6-unicast",
		"show ospf ipv6 | status",
		"show ospf ipv6 | summary",
		"show ospf ipv6 interface | limit address-family ipv6-unicast | recursive",
		"show ospf ipv6 neighbor | limit address-family ipv4-unicast | depth 2",
		"show ospf ipv6 spf | limit address-family ipv6-unicast | recursive",
		"show ospf ipv6 database | limit scope area",
		"show ospf ipv6 database | limit type extended",
		"show ospf ipv6 database | limit address-family ipv6-unicast | limit scope link",
		"show ospf ipv6 database router-information | limit address-family ipv6-unicast",
		"show ospf ipv6 graceful-restart | limit address-family ipv6-unicast",
		"show ospf ipv6 segment-routing | limit address-family ipv6-unicast",
	}
	for _, line := range validChains {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Errorf("valid pipe chain %q refused: %s", line, errMsg)
		}
	}

	// Child boundaries stop parent | limit keys leaking onto child subjects.
	leakedChains := []string{
		"show ospf database router-information | limit type router",
		"show ospf ipv6 database router-information | limit scope area",
		"show ospf ipv6 database router-information | limit type extended",
	}
	for _, line := range leakedChains {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg == "" {
			t.Errorf("child-boundary violation %q was unexpectedly accepted", line)
		}
	}

	// 2. show ospf | status and | summary.
	stObj := decodeStage4Object(t, "show ospf | status",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowProcess, []sdk.PipeOperation{{Name: ospfPipeStatus}}))
	if stObj["router-id"] != "10.0.0.1" {
		t.Errorf("show ospf | status router-id = %v, want 10.0.0.1", stObj["router-id"])
	}
	sumObj := decodeStage4Object(t, "show ospf | summary",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowProcess, []sdk.PipeOperation{{Name: ospfPipeSummary}}))
	if _, hasAreas := sumObj["areas"]; hasAreas {
		t.Errorf("show ospf | summary should omit areas table")
	}
	// `| summary` after `| status` is not handed to the command: the status
	// view replaced its answer, and the engine runs the generic `| summary`
	// over it, so the handler sees one view.
	twoViews, err := command.ReadDispatchLine("show ospf | status | summary")
	if err != nil {
		t.Fatalf("ReadDispatchLine show ospf | status | summary: %v", err)
	}
	if refusal := twoViews.ResidualRefusal(); refusal != nil {
		t.Fatalf("show ospf | status | summary refused: %v", refusal)
	}
	if declared := twoViews.DeclaredOperations(); len(declared) != 1 || declared[0].Name != ospfPipeStatus {
		t.Errorf("show ospf | status | summary handed %+v, want | status alone", declared)
	}

	// 3. show ospf ipv6 | status and | summary.
	v6St := decodeStage4Object(t, "show ospf ipv6 | status",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowIPv6, []sdk.PipeOperation{{Name: ospfPipeStatus}}))
	if v6St["instance-count"] != float64(2) {
		t.Errorf("show ospf ipv6 | status instance-count = %v, want 2", v6St["instance-count"])
	}
	v6Sum := decodeStage4Object(t, "show ospf ipv6 | summary",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowIPv6, []sdk.PipeOperation{{Name: ospfPipeSummary}}))
	if v6Sum["instance-count"] != float64(2) {
		t.Errorf("show ospf ipv6 | summary instance-count = %v, want 2", v6Sum["instance-count"])
	}

	// 4. show ospf interface bare vs | depth 2 / | recursive.
	bareIface := decodeStage4Object(t, "show ospf interface",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowInterface, nil))
	ifaces, ok := bareIface["interfaces"].([]any)
	if !ok || len(ifaces) != 1 {
		t.Fatalf("bare interfaces = %#v, want 1 row", bareIface["interfaces"])
	}
	if row, ok := ifaces[0].(map[string]any); ok {
		if _, hasDetail := row["opaque-capable-neighbors"]; hasDetail {
			t.Errorf("bare show ospf interface should not emit opaque-capable-neighbors")
		}
	}
	recIface := decodeStage4Object(t, "show ospf interface | recursive",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowInterface, []sdk.PipeOperation{{Name: ospfPipeRecursive}}))
	recRows, ok := recIface["interfaces"].([]any)
	if !ok || len(recRows) == 0 {
		t.Fatalf("recursive interfaces = %#v, want a row", recIface["interfaces"])
	}
	if row, ok := recRows[0].(map[string]any); !ok {
		t.Fatalf("recursive interface row is not an object")
	} else if _, hasDetail := row["opaque-capable-neighbors"]; !hasDetail {
		t.Errorf("show ospf interface | recursive missing opaque-capable-neighbors detail field")
	}

	// 5. show ospf spf bare vs | depth 2 / | recursive.
	bareSPF := decodeStage4Object(t, "show ospf spf",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowSPF, nil))
	if _, hasExplain := bareSPF["explain"]; hasExplain {
		t.Errorf("bare show ospf spf should omit explain")
	}
	recSPF := decodeStage4Object(t, "show ospf spf | depth 2",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowSPF, []sdk.PipeOperation{{Name: ospfPipeDepth, Args: []string{"2"}}}))
	if _, hasExplain := recSPF["explain"]; !hasExplain {
		t.Errorf("show ospf spf | depth 2 missing explain field")
	}

	// 6. show ospf database | limit type <type> + opaque detail on | recursive.
	for _, typ := range []string{
		dbTypeRouter, dbTypeNetwork, dbTypeSummary, dbTypeASBRSummary,
		dbTypeExternal, dbTypeNSSAExternal, dbTypeOpaqueLink, dbTypeOpaqueArea, dbTypeOpaqueAS,
	} {
		raw := execOSPFStage4JSON(t, v4, inst, v6, cmdShowDatabase, []sdk.PipeOperation{
			{Name: ospfPipeLimit, Args: []string{ospfLimitKeyType, typ}},
		})
		assertOSPFStage4Payload(t, cmdShowDatabase, raw)
	}
	opaqueDetail := decodeStage4Object(t, "show ospf database | limit type opaque-area | recursive",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowDatabase, []sdk.PipeOperation{
			{Name: ospfPipeLimit, Args: []string{ospfLimitKeyType, dbTypeOpaqueArea}},
			{Name: ospfPipeRecursive},
		}))
	if det, ok := opaqueDetail["opaque-detail"].([]any); !ok || len(det) != 1 {
		t.Errorf("opaque-area | recursive opaque-detail = %#v, want 1 decoded opaque LSA", opaqueDetail["opaque-detail"])
	}
	if st, _, err := executeOSPFCommand(v4, inst, v6, cmdShowDatabase, nil, []sdk.PipeOperation{
		{Name: ospfPipeLimit, Args: []string{ospfLimitKeyType, "bogus"}},
	}); err == nil || st != ospfStatusError {
		t.Errorf("unknown | limit type bogus should be refused")
	}

	// 7. show ospf ipv6 database | limit scope, | limit type extended, | limit address-family.
	for _, sc := range []string{extRegistryLink, scopeAreaName, scopeASName} {
		obj := decodeStage4Object(t, "show ospf ipv6 database | limit scope "+sc,
			execOSPFStage4JSON(t, v4, inst, v6, cmdShowIPv6Database, []sdk.PipeOperation{
				{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, afNameIPv6Unicast}},
				{Name: ospfPipeLimit, Args: []string{ospfLimitKeyScope, sc}},
			}))
		dbs, ok := obj["databases"].([]any)
		if !ok || len(dbs) != 1 {
			t.Fatalf("scope %q databases = %#v, want 1 AF record", sc, obj["databases"])
		}
		dbMap, isObject := dbs[0].(map[string]any)
		if !isObject {
			t.Fatalf("scope %q database = %#v, want an object", sc, dbs[0])
		}
		lsas, isList := dbMap["lsas"].([]any)
		if !isList {
			t.Fatalf("scope %q lsas = %#v, want a list", sc, dbMap["lsas"])
		}
		if len(lsas) == 0 {
			t.Errorf("scope %q returned 0 LSAs; expected seeded LSA in that scope", sc)
		}
	}
	extObj := decodeStage4Object(t, "show ospf ipv6 database | limit type extended",
		execOSPFStage4JSON(t, v4, inst, v6, cmdShowIPv6Database, []sdk.PipeOperation{
			{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, afNameIPv6Unicast}},
			{Name: ospfPipeLimit, Args: []string{ospfLimitKeyType, ospfV3TypeExtended}},
		}))
	extDBs, ok := extObj["databases"].([]any)
	if !ok || len(extDBs) == 0 {
		t.Fatalf("| limit type extended databases = %#v, want an AF record", extObj["databases"])
	}
	extDB, ok := extDBs[0].(map[string]any)
	if !ok {
		t.Fatalf("| limit type extended database = %#v, want an object", extDBs[0])
	}
	if lsas, ok := extDB["lsas"].([]any); !ok || len(lsas) != 1 {
		t.Errorf("| limit type extended lsas = %#v, want 1 E-Router LSA", extDB["lsas"])
	}

	// Unknown scope and non-running AF are refused.
	if st, _, err := executeOSPFCommand(v4, inst, v6, cmdShowIPv6Database, nil, []sdk.PipeOperation{
		{Name: ospfPipeLimit, Args: []string{ospfLimitKeyScope, "reserved"}},
	}); err == nil || st != ospfStatusError {
		t.Errorf("reserved scope should be refused")
	}
	if st, _, err := executeOSPFCommand(v4, inst, v6, cmdShowIPv6SPF, nil, []sdk.PipeOperation{
		{Name: ospfPipeLimit, Args: []string{keywordAddressFamily, afNameIPv4Multicast}},
	}); err == nil || st != ospfStatusError {
		t.Errorf("non-running AF ipv4-multicast should be refused")
	}
}

// TestOSPFStage4TwoViewsAreAnInternalFault asks what `show ospf` and
// `show ospf ipv6` answer when handed both `| status` and `| summary`, which
// the dispatcher never hands.
//
// VALIDATES: spec-cli-command-rationalization-families, "Operations after a
// view": each answers the internal fault naming both views
// (command.TwoViewsFault).
// PREVENTS: the handler answering the status view and dropping the summary,
// a silently wrong answer to a fault between the dispatcher and the plugin.
func TestOSPFStage4TwoViewsAreAnInternalFault(t *testing.T) {
	v4, inst, v6 := newStage4TestEngines(t)
	for _, cmd := range []string{cmdShowProcess, cmdShowIPv6} {
		st, _, err := executeOSPFCommand(v4, inst, v6, cmd, nil, []sdk.PipeOperation{
			{Name: ospfPipeStatus}, {Name: ospfPipeSummary},
		})
		if st != ospfStatusError {
			t.Errorf("%s | status | summary status = %q, want %q", cmd, st, ospfStatusError)
		}
		if err == nil {
			t.Fatalf("%s handed | status and | summary answered no error", cmd)
		}
		want := command.TwoViewsFault(cmd, ospfPipeStatus, ospfPipeSummary).Error()
		if err.Error() != want {
			t.Errorf("%s error = %q, want %q", cmd, err.Error(), want)
		}
	}
}

// TestOSPFStage4FormerSubcommandWordsRefused verifies that a word a command's
// grammar does not take (a former subcommand token or the former address-family
// path keyword included) is refused with an actionable pipe fix. A command that
// declares a default selector has its words judged by the dispatcher
// (command.CanonicalLine): one word its key's kind refuses, and two or more
// words, get the leftover-word refusal, whose fix is the `| limit` usage of the
// default key with the kind's example, and a single LSA-type word is that
// selector's value, run as its pipe form (AC-9, AC-11); a command that declares
// none refuses positional words in its handler, with the command as the fix.
// No refusal names a former spelling (the 2026-12-13 row of commands.md).
//
// VALIDATES: AC-1, AC-6 clean refusal of words a command does not take.
// PREVENTS: silent fallback or opaque errors when an operator types a word an
// OSPF command does not take.
func TestOSPFStage4FormerSubcommandWordsRefused(t *testing.T) {
	registerOSPFPipesForStage4Test(t)
	refused := []struct {
		line    string
		wantFix string
	}{
		{"show ospf database opaque-area detail", "show ospf database | limit type router"},
		{"show ospf database detail", "show ospf database | limit type router"},
		{"show ospf ipv6 database scope area", "show ospf ipv6 database | limit type router"},
		{"show ospf ipv6 database scope", "show ospf ipv6 database | limit type router"},
		{"show ospf ipv6 database segment-routing", "show ospf ipv6 database | limit type router"},
		{"show ospf ipv6 database router detail", "show ospf ipv6 database | limit type router"},
		{"show ospf ipv6 neighbor address-family ipv6-unicast", "show ospf ipv6 neighbor | limit address-family ipv6-unicast"},
		{"show ospf ipv6 neighbor address-family", "show ospf ipv6 neighbor | limit address-family ipv6-unicast"},
		{"show ospf ipv6 neighbor detail", "show ospf ipv6 neighbor | limit address-family ipv6-unicast"},
		{"show ospf ipv6 neighbor address-family ipv4-unicast detail", "show ospf ipv6 neighbor | limit address-family ipv6-unicast"},
	}
	for _, tc := range refused {
		_, err := command.CanonicalLine(tc.line)
		var refusal *opererr.Error
		if !errors.As(err, &refusal) {
			t.Errorf("CanonicalLine(%q) = %v, want an operator refusal", tc.line, err)
			continue
		}
		if refusal.Fix() != tc.wantFix {
			t.Errorf("CanonicalLine(%q) fix = %q, want %q", tc.line, refusal.Fix(), tc.wantFix)
		}
	}
	rewritten := map[string]string{
		"show ospf database router":            "show ospf database | limit type router",
		"show ospf ipv6 database extended":     "show ospf ipv6 database | limit type extended",
		"show ospf ipv6 neighbor ipv6-unicast": "show ospf ipv6 neighbor | limit address-family ipv6-unicast",
	}
	for line, want := range rewritten {
		got, err := command.CanonicalLine(line)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", line, err)
			continue
		}
		if got != want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", line, got, want)
		}
	}

	v4, inst, v6 := newStage4TestEngines(t)
	cases := []struct {
		cmd     string
		args    []string
		wantFix string
	}{
		{cmdShowNeighbor, []string{"detail"}, "show ospf neighbor"},
		{cmdShowInterface, []string{"detail"}, "show ospf interface"},
		{cmdShowSPF, []string{"detail"}, "show ospf spf"},
	}
	for _, tc := range cases {
		st, _, err := executeOSPFCommand(v4, inst, v6, tc.cmd, tc.args, nil)
		if err == nil || st != ospfStatusError {
			t.Fatalf("%s %v succeeded (%q, %v); want refusal", tc.cmd, tc.args, st, err)
		}
		// refuseOSPFArgs: the fix is the command alone, the last line.
		if !strings.HasSuffix(err.Error(), "\nfix: "+tc.wantFix) {
			t.Errorf("%s %v error = %q, want fix %q", tc.cmd, tc.args, err.Error(), tc.wantFix)
		}
	}
}
