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
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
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
