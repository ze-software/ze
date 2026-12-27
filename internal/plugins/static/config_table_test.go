package static

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/sysctl" // register "sysctl" so interface's dependency closes in ResolveDependencies
	_ "github.com/ze-software/ze/internal/component/sysrib" // register "rib" so ResolveDependencies closes static's deps
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/routingtable"
	_ "github.com/ze-software/ze/internal/plugins/routingtable" // register "routing-table" so ConfigNeeds and cycle-free resolution can be asserted
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func testRegistry() *routingtable.Registry {
	return routingtable.New(map[string]uint32{
		"lns":         100,
		"surfprotect": 200,
	})
}

func TestExtractRouteInTable(t *testing.T) {
	input := `{"routing":{"table":{"lns":{"id":"100","static":{"route":{"0.0.0.0/0":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseRoutingTableStaticRoutes(input, testRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	if routes[0].Table != 100 {
		t.Errorf("table = %d, want 100", routes[0].Table)
	}
	if routes[0].TableName != "lns" {
		t.Errorf("tableName = %q, want %q", routes[0].TableName, "lns")
	}
	if routes[0].Prefix != netip.MustParsePrefix("0.0.0.0/0") {
		t.Errorf("prefix = %s, want 0.0.0.0/0", routes[0].Prefix)
	}
}

func TestExtractRouteInDefaultTable(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"10.0.0.0/8":{"next":{"hop":{"192.168.1.1":{}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseStaticConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	if routes[0].Table != 0 {
		t.Errorf("table = %d, want 0", routes[0].Table)
	}
}

func TestExtractInterfaceOnlyRoute(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"0.0.0.0/0":{"next":{"interface":{"pppoe0":{}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseStaticConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	r := routes[0]
	if r.Action != actionForward {
		t.Errorf("action = %s, want forward", r.Action)
	}
	if len(r.NextHops) != 1 {
		t.Fatalf("got %d next-hops, want 1", len(r.NextHops))
	}
	nh := r.NextHops[0]
	if nh.Address.IsValid() {
		t.Errorf("address = %s, want zero (interface-only)", nh.Address)
	}
	if nh.Interface != "pppoe0" {
		t.Errorf("interface = %q, want %q", nh.Interface, "pppoe0")
	}
	if nh.Weight != 1 {
		t.Errorf("weight = %d, want 1", nh.Weight)
	}
}

func TestExtractTableAndInterface(t *testing.T) {
	input := `{"routing":{"table":{"lns":{"id":"100","static":{"route":{"0.0.0.0/0":{"next":{"interface":{"tun100":{}}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseRoutingTableStaticRoutes(input, testRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	if routes[0].Table != 100 {
		t.Errorf("table = %d, want 100", routes[0].Table)
	}
	if routes[0].NextHops[0].Interface != "tun100" {
		t.Errorf("interface = %q, want %q", routes[0].NextHops[0].Interface, "tun100")
	}
}

func TestExtractMixedECMP(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"0.0.0.0/0":{"next":{"hop":{"10.0.0.1":{"weight":3}},"interface":{"pppoe0":{"weight":1}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseStaticConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	r := routes[0]
	if len(r.NextHops) != 2 {
		t.Fatalf("got %d next-hops, want 2 (mixed ECMP)", len(r.NextHops))
	}
	var hasGateway, hasInterface bool
	for _, nh := range r.NextHops {
		if nh.Address.IsValid() {
			hasGateway = true
		}
		if nh.Interface == "pppoe0" {
			if !nh.Address.IsValid() {
				hasInterface = true
			}
		}
	}
	if !hasGateway {
		t.Error("missing gateway next-hop in mixed ECMP")
	}
	if !hasInterface {
		t.Error("missing interface-only next-hop in mixed ECMP")
	}
}

func TestExtractSamePrefixDifferentTables(t *testing.T) {
	sections := []sdk.ConfigSection{
		{Root: pluginName, Data: `{"static":{"table":{"default":{"route":{"0.0.0.0/0":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}`},
		{Root: routingtable.ConfigRoot, Data: `{"routing":{"table":{"lns":{"id":"100","static":{"route":{"0.0.0.0/0":{"next":{"interface":{"tun100":{}}}}}}}}}}`},
	}
	routes, found, err := verifyCandidateStatic(sections)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected static routes found")
	}
	if len(routes) != 2 {
		t.Fatalf("got %d routes, want 2 (same prefix, different tables)", len(routes))
	}
	tables := map[uint32]bool{}
	for _, r := range routes {
		tables[r.Table] = true
	}
	if !tables[0] {
		t.Errorf("expected route in table 0, got tables %v", tables)
	}
	if !tables[100] {
		t.Errorf("expected route in table 100, got tables %v", tables)
	}
}

func TestRejectNextHopNoAddressNoInterface(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"10.0.0.0/8":{}}}}}}`
	_, err := parseStaticConfig(input)
	if err == nil {
		t.Fatal("expected error for route with no action")
	}
}

func TestRejectBFDOnInterfaceOnly(t *testing.T) {
	for _, bfdJSON := range []string{`{"profile":"fast"}`, `{}`} {
		input := `{"static":{"table":{"default":{"route":{"10.0.0.0/8":{"next":{"interface":{"eth0":{"bfd":` + bfdJSON + `}}}}}}}}}` //nolint:lll // JSON test fixture
		_, err := parseStaticConfig(input)
		if err == nil {
			t.Fatalf("bfd=%s: expected error for BFD on interface-only next-hop", bfdJSON)
		}
	}
}

// VALIDATES: parseRoutingTableStaticRoutes refuses a routing table entry whose
// name is absent from the routing-table registry via reg.Resolve.
// PREVENTS: a route under an unregistered routing table name from silently
// resolving to table 0.
func TestRejectUnknownTableName(t *testing.T) {
	input := `{"routing":{"table":{"nonexistent":{"id":"100","static":{"route":{"10.0.0.0/8":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}}` //nolint:lll // JSON test fixture
	_, err := parseRoutingTableStaticRoutes(input, routingtable.New(nil))
	if err == nil {
		t.Fatal("expected error for unknown routing table")
	}
	if !strings.Contains(err.Error(), "nonexistent") {
		t.Errorf("error %q must name the unknown routing table", err.Error())
	}
}

// VALIDATES: any non-default table name under top-level `static { table <name> }`
// is refused with an *opererr.Error pointing the operator to
// `routing { table <name> { static { ... } } }`.
// PREVENTS: silent acceptance of the retired `static { table <name> }` form.
func TestRejectNonDefaultStaticTable(t *testing.T) {
	input := `{"static":{"table":{"lns":{"route":{"10.0.0.0/8":{"next":{"hop":{"10.0.0.1":{}}}}}}}}}` //nolint:lll // JSON test fixture
	_, err := parseStaticConfig(input)
	if err == nil {
		t.Fatal("expected error for non-default table under top-level static")
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("error type = %T, want *opererr.Error", err)
	}
	if !strings.Contains(opErr.Error(), "routing { table lns { static {") {
		t.Errorf("error %q must point to routing { table lns { static { ... } } }", opErr.Error())
	}
}

func TestExistingGatewayRouteUnchanged(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"10.0.0.0/8":{"next":{"hop":{"192.168.1.1":{}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseStaticConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("got %d routes, want 1", len(routes))
	}
	r := routes[0]
	if r.Table != 0 {
		t.Errorf("table = %d, want 0", r.Table)
	}
	if r.Action != actionForward {
		t.Errorf("action = %s, want forward", r.Action)
	}
	if r.NextHops[0].Address != netip.MustParseAddr("192.168.1.1") {
		t.Errorf("next-hop = %s, want 192.168.1.1", r.NextHops[0].Address)
	}
	if r.NextHops[0].Weight != 1 {
		t.Errorf("weight = %d, want 1", r.NextHops[0].Weight)
	}
}

func TestInterfaceOnlyWithWeight(t *testing.T) {
	input := `{"static":{"table":{"default":{"route":{"0.0.0.0/0":{"next":{"interface":{"pppoe0":{"weight":5}}}}}}}}}` //nolint:lll // JSON test fixture
	routes, err := parseStaticConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if routes[0].NextHops[0].Weight != 5 {
		t.Errorf("weight = %d, want 5", routes[0].NextHops[0].Weight)
	}
}

// VALIDATES: AC-1, AC-2, AC-3, AC-6 (spec-tproxy-intercept-2) -- routing-table
// declares ConfigNeeds on ["routing", "table", "*", "static"] -> "static" with
// OptionalDependencies: ["static"], static drops "routing-table" from
// Dependencies (zero cycle in ResolveDependencies / TopologicalTiers) and sets
// HoldsBoot: true + BootHoldRoots: ["routing/table"], verifyStaticSections
// accepts a routing-only config with local routes, staticPath refuses
// actionLocal, and YANG accepts local under routing { table <name> { static } }
// while refusing local under top-level static { table default }.
// PREVENTS: a circular dependency between routing-table and static, missing
// auto-load when no top-level static block is written, VPP boot pruning a
// mandatory local route instead of holding boot, or local routes leaking into
// the main table / Loc-RIB.
func TestStaticNestedTableAutoLoadAndLocal(t *testing.T) {
	const routingTablePlugin = "routing-table"

	t.Run("routing-table ConfigNeeds and cycle-free dependency graph", func(t *testing.T) {
		rtReg := registry.Lookup(routingTablePlugin)
		if rtReg == nil {
			t.Fatal("routing-table plugin not registered")
		}
		if !slices.Contains(rtReg.OptionalDependencies, pluginName) {
			t.Errorf("routing-table OptionalDependencies = %v, want %q", rtReg.OptionalDependencies, pluginName)
		}
		wantPath := []string{routingtable.ConfigRoot, routingtable.TableListKey, registry.AnyEntry, pluginName}
		hasNeed := slices.ContainsFunc(rtReg.ConfigNeeds, func(n registry.ConfigNeed) bool {
			return slices.Equal(n.Path, wantPath) &&
				n.Value == registry.AnyValue &&
				slices.Equal(n.Providers, []string{pluginName})
		})
		if !hasNeed {
			t.Errorf("routing-table ConfigNeeds = %+v, want path %v value %q providers [%q]",
				rtReg.ConfigNeeds, wantPath, registry.AnyValue, pluginName)
		}

		stReg := registry.Lookup(pluginName)
		if stReg == nil {
			t.Fatal("static plugin not registered")
		}
		if slices.Contains(stReg.Dependencies, routingTablePlugin) {
			t.Errorf("static Dependencies = %v must not contain %q (would cycle with routing-table ConfigNeeds)",
				stReg.Dependencies, routingTablePlugin)
		}
		if !slices.Contains(stReg.ConfigReads, routingtable.ConfigRoot) {
			t.Errorf("static ConfigReads = %v, want %q", stReg.ConfigReads, routingtable.ConfigRoot)
		}
		if !stReg.HoldsBoot {
			t.Error("static HoldsBoot = false, want true")
		}
		if !slices.Contains(stReg.BootHoldRoots, routingtable.TableConfigPath) {
			t.Errorf("static BootHoldRoots = %v, want %q", stReg.BootHoldRoots, routingtable.TableConfigPath)
		}

		cfgWithNestedStatic := map[string]any{
			routingtable.ConfigRoot: map[string]any{
				routingtable.TableListKey: map[string]any{
					"tproxy": map[string]any{
						"id": "100",
						pluginName: map[string]any{
							"route": map[string]any{
								"0.0.0.0/0": map[string]any{
									"local": map[string]any{"interface": "lo"},
								},
							},
						},
					},
				},
			},
		}
		resolved, err := registry.ResolveDependencies([]string{routingTablePlugin}, nil, config.ConfigNeedHolds(cfgWithNestedStatic))
		if err != nil {
			t.Fatalf("ResolveDependencies with nested static: %v", err)
		}
		if !slices.Contains(resolved, pluginName) {
			t.Errorf("resolved = %v, want %q pulled via ConfigNeeds", resolved, pluginName)
		}
		if _, err := registry.TopologicalTiers(resolved, nil); err != nil {
			t.Fatalf("TopologicalTiers with nested static: %v", err)
		}

		cfgWithoutNestedStatic := map[string]any{
			routingtable.ConfigRoot: map[string]any{
				routingtable.TableListKey: map[string]any{
					"tproxy": map[string]any{"id": "100"},
				},
			},
		}
		resolvedPlain, err := registry.ResolveDependencies([]string{routingTablePlugin}, nil, config.ConfigNeedHolds(cfgWithoutNestedStatic))
		if err != nil {
			t.Fatalf("ResolveDependencies without nested static: %v", err)
		}
		if slices.Contains(resolvedPlain, pluginName) {
			t.Errorf("resolved without nested static = %v, must not pull %q", resolvedPlain, pluginName)
		}
	})

	t.Run("verifyStaticSections accepts routing-only config with local routes", func(t *testing.T) {
		sections := []sdk.ConfigSection{{
			Root: routingtable.ConfigRoot,
			Data: `{"routing":{"table":{"tproxy":{"id":"100","static":{"route":{"0.0.0.0/0":{"local":{"interface":"lo"}},"::/0":{"local":{"interface":"lo"}}}}}}}}`, //nolint:lll // JSON test fixture
		}}
		tables, err := candidateTables(sections)
		if err != nil {
			t.Fatalf("candidateTables: %v", err)
		}
		routes, found, err := verifyStaticSections(sections, tables)
		if err != nil {
			t.Fatalf("verifyStaticSections: %v", err)
		}
		if !found {
			t.Fatal("verifyStaticSections reported found = false, want true")
		}
		if len(routes) != 2 {
			t.Fatalf("got %d routes, want 2", len(routes))
		}
		for _, r := range routes {
			if r.Table != 100 || r.TableName != "tproxy" {
				t.Errorf("route %s: table = %d (%q), want 100 (tproxy)", r.Prefix, r.Table, r.TableName)
			}
			if r.Action != actionLocal {
				t.Errorf("route %s: action = %s, want local", r.Prefix, r.Action)
			}
			if r.LocalInterface != "lo" {
				t.Errorf("route %s: localInterface = %q, want lo", r.Prefix, r.LocalInterface)
			}
		}
	})

	t.Run("parser refuses local in main table and empty local interface", func(t *testing.T) {
		mainLocal := `{"static":{"table":{"default":{"route":{"0.0.0.0/0":{"local":{"interface":"lo"}}}}}}}`
		if _, err := parseStaticConfig(mainLocal); err == nil {
			t.Error("parseStaticConfig accepted local action in main table, want error")
		}

		emptyIf := `{"routing":{"table":{"tproxy":{"id":"100","static":{"route":{"0.0.0.0/0":{"local":{"interface":""}}}}}}}}`
		if _, err := parseRoutingTableStaticRoutes(emptyIf, routingtable.New(map[string]uint32{"tproxy": 100})); err == nil {
			t.Error("parseRoutingTableStaticRoutes accepted empty local interface, want error")
		}

		if _, err := staticPath(staticRoute{
			Prefix:         netip.MustParsePrefix("0.0.0.0/0"),
			Table:          0,
			Action:         actionLocal,
			LocalInterface: "lo",
		}); err == nil {
			t.Error("staticPath accepted actionLocal, want error")
		}
	})

	t.Run("YANG accepts local under routing table and refuses local under top-level static", func(t *testing.T) {
		schema, err := config.YANGSchema()
		if err != nil {
			t.Fatalf("YANGSchema: %v", err)
		}

		valid := `
routing {
    table tproxy {
        id 100;
        static {
            route 0.0.0.0/0 {
                local {
                    interface lo;
                }
            }
            route ::/0 {
                local {
                    interface lo;
                }
            }
        }
    }
}
`
		if _, err := config.NewParser(schema).Parse(valid); err != nil {
			t.Fatalf("YANG rejected local route under routing table: %v", err)
		}

		invalidMain := `
static {
    table default {
        route 0.0.0.0/0 {
            local {
                interface lo;
            }
        }
    }
}
`
		if _, err := config.NewParser(schema).Parse(invalidMain); err == nil {
			t.Fatal("YANG accepted local route under top-level static { table default }, want refusal (AC-3)")
		}
	})
}
