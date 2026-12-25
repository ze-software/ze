// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package ospf

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	_ "github.com/ze-software/ze/internal/plugins/ospf/yang"
)

// checkOSPFInterfacePaths fails unless the registrations of OSPF cover the paths
// of want and no other, and the schema has each: as a leaf, or as the key of a
// list, which Lookup does not find as a child.
func checkOSPFInterfacePaths(t *testing.T, want ...string) {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "OSPF" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	slices.Sort(want)
	if !slices.Equal(covered, want) {
		t.Fatalf("OSPF covers %q, want %q", covered, want)
	}
	for _, leaf := range covered {
		if _, err := schema.Lookup(leaf); err == nil {
			continue
		}
		parent, err := schema.Lookup(path.Dir(leaf))
		if err != nil {
			t.Fatalf("the schema has no %s: %v", leaf, err)
		}
		if list, isList := parent.(*config.ListNode); !isList || list.KeyName != path.Base(leaf) {
			t.Errorf("the schema has no %s", leaf)
		}
	}
}

// judgeSetLines judges the config of lines on a router whose instance red holds
// eth0 and eth1.100.
func judgeSetLines(t *testing.T, lines string) error {
	t.Helper()
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	tree, err := config.NewSetParser(schema).Parse(lines)
	if err != nil {
		t.Fatalf("parse %s: %v", lines, err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
}

// VALIDATES: AC-17 for OSPF: an interface of a named instance is refused in the
// interface list of OSPFv2 and of each address family, with the path an operator
// types, the feature and the fix. A disabled interface counts. An interface of
// the default instance is accepted.
// PREVENTS: an OSPF interface that commits and never forms an adjacency,
// because its socket is in another routing table.
//
// MUTATION: remove one name from addressFamilyBlocks, and the covered paths
// differ and its row is accepted. In interfaceUseValues leave out the first
// interfaceListValues call, and the OSPFv2 rows are accepted. In
// interfaceListValues return after the first entry, and "second interface" is
// accepted. Change " interfaces interface " in Path, and every row has another
// path.
func TestOSPFInterfaceUse(t *testing.T) {
	checkOSPFInterfacePaths(t,
		"ospf/interfaces/interface/name",
		"ospf/address-family/ipv6/interfaces/interface/name",
		"ospf/address-family/ipv6-unicast/interfaces/interface/name",
		"ospf/address-family/ipv6-multicast/interfaces/interface/name",
		"ospf/address-family/ipv4-unicast/interfaces/interface/name",
		"ospf/address-family/ipv4-multicast/interfaces/interface/name",
		"network/instance/ospf/interfaces/interface/name",
		"network/instance/ospf/address-family/ipv6/interfaces/interface/name",
		"network/instance/ospf/address-family/ipv6-unicast/interfaces/interface/name",
		"network/instance/ospf/address-family/ipv6-multicast/interfaces/interface/name",
		"network/instance/ospf/address-family/ipv4-unicast/interfaces/interface/name",
		"network/instance/ospf/address-family/ipv4-multicast/interfaces/interface/name",
	)

	for _, tc := range []struct{ name, block, before, after, member string }{
		{name: "OSPFv2", block: "ospf", member: "eth0"},
		{name: "second interface", block: "ospf", before: "set ospf interfaces interface ens1\n", member: "eth1.100"},
		{name: "disabled interface", block: "ospf", after: " enabled false", member: "eth0"},
		{name: "ipv6", block: "ospf address-family ipv6", member: "eth0"},
		{name: "ipv6-unicast", block: "ospf address-family ipv6-unicast", member: "eth0"},
		{name: "ipv6-multicast", block: "ospf address-family ipv6-multicast", member: "eth0"},
		{name: "ipv4-unicast", block: "ospf address-family ipv4-unicast", member: "eth0"},
		{name: "ipv4-multicast", block: "ospf address-family ipv4-multicast", member: "eth0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usePath := tc.block + " interfaces interface " + tc.member
			err := judgeSetLines(t, tc.before+"set "+usePath+tc.after)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := usePath + `: interface "` + tc.member + `" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "OSPF works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface " + tc.member; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judgeSetLines(t, tc.before+"set "+tc.block+" interfaces interface eth2"+tc.after); err != nil {
				t.Errorf("eth2 is in the default instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no OSPF block, or with one that lists no interface,
// gives the check no value. An entry stored under a generated key answers the
// written name.
// PREVENTS: a panic on a router with no OSPF, and a generated key compared with
// the interfaces of an instance.
//
// MUTATION: in interfaceListValues use entry.Key as Value, and the generated key
// answers eth0#1.
func TestOSPFInterfaceUseValues(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":     {},
		"empty block":  {"ospf": map[string]any{}},
		"no interface": {"ospf": map[string]any{"interfaces": map[string]any{}, "address-family": map[string]any{"ipv6": map[string]any{}}}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"ospf": map[string]any{"interfaces": map[string]any{"interface": map[string]any{
		"eth0#1": map[string]any{"!list-key": []any{"eth0"}},
	}}}}
	if got := interfaceUseValues(root); len(got) != 1 || got[0].Value != "eth0" {
		t.Errorf("a generated key answers %+v, want eth0", got)
	}
}

// judgeInstanceSetLines judges lines on a router whose instance red holds
// eth0 and eth1.100, blue holds eth3, and default holds eth2.
func judgeInstanceSetLines(t *testing.T, lines string) error {
	t.Helper()
	// Without the interface section Ze cannot tell the device of eth0/eth1.100,
	// as for a `mac match`, and red would accept an unconfigured name.
	const configuredInterfaces = "set interface ethernet eth0\n" +
		"set interface ethernet eth1 unit 100 vlan-id 100\n" +
		"set interface ethernet eth2\n" +
		"set interface ethernet eth3\n"
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	tree, err := config.NewSetParser(schema).Parse(configuredInterfaces + lines)
	if err != nil {
		t.Fatalf("parse %s: %v", lines, err)
	}
	reg, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"eth3"}},
	})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	return ni.ValidateInterfaceUses(reg, tree.ToPluginMap(), []string{"ethernet"})
}

// VALIDATES: spec-vrf-4f AC-5: InterfaceUse.InInstance refuses OSPFv2 and
// OSPFv3 interfaces outside their named network instance with the full operator
// path and fix, refuses naming any VRF master device inside an instance or on
// top-level ospf (SendsPackets: true), accepts member interfaces of the
// instance, refuses `filter import` under `/network/instance/*/ospf` at YANG
// schema validation, and accepts/checks `filter export` via
// policy.MustRegisterRouteChainPath.
// PREVENTS: an OSPF instance binding sockets on interfaces belonging to the
// default instance or another VRF, sending packets into a VRF master device,
// or exposing unsupported per-instance Loc-RIB import filtering.
func TestOSPFInstanceInterfaceOutsideRefused(t *testing.T) {
	blocks := []struct {
		name  string
		block string
	}{
		{name: "OSPFv2", block: "network instance red ospf"},
		{name: "ipv6", block: "network instance red ospf address-family ipv6"},
		{name: "ipv6-unicast", block: "network instance red ospf address-family ipv6-unicast"},
		{name: "ipv6-multicast", block: "network instance red ospf address-family ipv6-multicast"},
		{name: "ipv4-unicast", block: "network instance red ospf address-family ipv4-unicast"},
		{name: "ipv4-multicast", block: "network instance red ospf address-family ipv4-multicast"},
	}

	for _, tc := range blocks {
		t.Run("member accepted/"+tc.name, func(t *testing.T) {
			if err := judgeInstanceSetLines(t, "set "+tc.block+" interfaces interface eth0 area 0.0.0.0"); err != nil {
				t.Errorf("member eth0 of red was refused: %v", err)
			}
			if err := judgeInstanceSetLines(t, "set "+tc.block+" interfaces interface eth1.100 area 0.0.0.0"); err != nil {
				t.Errorf("member eth1.100 of red was refused: %v", err)
			}
		})

		t.Run("default-instance interface refused/"+tc.name, func(t *testing.T) {
			usePath := tc.block + " interfaces interface eth2"
			err := judgeInstanceSetLines(t, "set "+usePath+" area 0.0.0.0")
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := usePath + `: interface "eth2" is not in network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "set network instance red interface eth2"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})

		t.Run("other-instance interface refused/"+tc.name, func(t *testing.T) {
			usePath := tc.block + " interfaces interface eth3"
			err := judgeInstanceSetLines(t, "set "+usePath+" area 0.0.0.0")
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := usePath + `: interface "eth3" belongs to network instance blue, not to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "delete network instance blue interface eth3, then set network instance red interface eth3"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})

		t.Run("VRF master device refused in instance/"+tc.name, func(t *testing.T) {
			for _, dev := range []string{"red", "blue"} {
				usePath := tc.block + " interfaces interface " + dev
				err := judgeInstanceSetLines(t, "set "+usePath+" area 0.0.0.0")
				refusal, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("VRF device %q: want an operator refusal, got %v", dev, err)
				}
				if want := usePath + `: "` + dev + `" is a network instance, not an interface`; refusal.Problem() != want {
					t.Errorf("problem %q, want %q", refusal.Problem(), want)
				}
				if want := "delete " + usePath; refusal.Fix() != want {
					t.Errorf("fix %q, want %q", refusal.Fix(), want)
				}
			}
		})
	}

	t.Run("VRF master device refused on top-level ospf via SendsPackets", func(t *testing.T) {
		for _, block := range []string{"ospf", "ospf address-family ipv6"} {
			usePath := block + " interfaces interface red"
			err := judgeInstanceSetLines(t, "set "+usePath+" area 0.0.0.0")
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("%s: want an operator refusal, got %v", usePath, err)
			}
			if want := usePath + `: "red" is a network instance, not an interface`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "delete " + usePath; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		}
	})

	t.Run("YANG schema refuses filter import and accepts filter export in named instance", func(t *testing.T) {
		schema, err := config.YANGSchema()
		if err != nil {
			t.Fatalf("schema: %v", err)
		}
		if _, err := config.NewSetParser(schema).Parse("set network instance red ospf filter import final accept"); err == nil {
			t.Fatal("YANG schema accepted `network instance red ospf filter import`, want refusal")
		}
		tree, err := config.NewSetParser(schema).Parse(
			"set policy statement SET-METRIC rule r1 set metric 50\n" +
				"set policy statement SET-METRIC rule r1 action accept\n" +
				"set policy statement SET-DIST rule r1 set distance 50\n" +
				"set policy statement SET-DIST rule r1 action accept\n" +
				"set network instance red table 1001\n" +
				"set network instance red ospf filter export filters SET-METRIC\n" +
				"set network instance red ospf filter export final accept\n",
		)
		if err != nil {
			t.Fatalf("YANG schema refused `network instance red ospf filter export`: %v", err)
		}
		resolved, err := configyang.DefaultLoader()
		if err != nil {
			t.Fatalf("yang.DefaultLoader: %v", err)
		}
		v := configyang.NewValidator(resolved)
		root := tree.ToPluginMap()
		offered := v.ReferenceInstances(root, []string{"network", "instance", "red", "ospf", "filter", "export", "filters"})
		if !slices.Contains(offered, "SET-METRIC") {
			t.Fatalf("completion for network instance red ospf filter export filters = %v, want SET-METRIC", offered)
		}
		if errs := v.ValidateReferences(root); len(errs) != 0 {
			t.Fatalf("valid export filter reference refused: %v", errs)
		}

		// Reference to an import-only statement (set distance) must be refused at
		// `ospf export` via MustRegisterRouteChainPath.
		badTree, err := config.NewSetParser(schema).Parse(
			"set policy statement SET-DIST rule r1 set distance 50\n" +
				"set policy statement SET-DIST rule r1 action accept\n" +
				"set network instance red table 1001\n" +
				"set network instance red ospf filter export filters SET-DIST\n" +
				"set network instance red ospf filter export final accept\n",
		)
		if err != nil {
			t.Fatalf("parse badTree: %v", err)
		}
		badErrs := v.ValidateReferences(badTree.ToPluginMap())
		if len(badErrs) == 0 {
			t.Fatal("ValidateReferences accepted import-only statement SET-DIST on network instance red ospf filter export")
		}
	})
}
