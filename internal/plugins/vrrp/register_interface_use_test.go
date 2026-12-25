// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges
// Related: yang_vocabulary_test.go -- augmentedInterfaceLists, the lists the YANG augments

package vrrp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/vrrp/yang"
)

// VALIDATES: the registration covers the group list of both families of every
// interface list the YANG augments, and the schema has each.
// PREVENTS: a list that gains VRRP groups in the YANG and that no check covers.
//
// MUTATION: remove "bond" from groupInterfaceKinds, and the two lists differ.
// Remove familyIPv6 from the loop of init, and the covered paths differ.
func TestVRRPInterfaceUseCoversTheAugmentedLists(t *testing.T) {
	augmented, _ := augmentedInterfaceLists(t)
	slices.Sort(augmented)
	if !slices.Equal(groupInterfaceKinds, augmented) {
		t.Fatalf("groupInterfaceKinds is %q, and the YANG augments %q", groupInterfaceKinds, augmented)
	}
	// The bond list is of Linux only, so the parser's schema has none on another host.
	schema, err := config.YANGSchemaForDocumentation()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var want, covered []string
	for _, kind := range augmented {
		for _, family := range []string{"ipv4", "ipv6"} {
			list := "interface/" + kind + "/unit/" + family + "/vrrp/group"
			want = append(want, list+"/name")
			node, err := schema.Lookup(list)
			if err != nil {
				t.Fatalf("the schema has no %s: %v", list, err)
			}
			if group, isList := node.(*config.ListNode); !isList || group.KeyName != "name" {
				t.Errorf("%s is no list with the key name", list)
			}
		}
	}
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "VRRP" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	slices.Sort(want)
	if !slices.Equal(covered, want) {
		t.Errorf("VRRP covers %q, want %q", covered, want)
	}
}

// VALIDATES: AC-17 for VRRP: a group on an interface of a named instance is
// refused with the path an operator types, the feature and the fix. A unit with
// a vlan-id is the interface <name>.<vlan-id>, so the group of such a unit is
// judged by that name and not by the name of its parent. A group on an
// interface of the default instance is accepted.
// PREVENTS: a virtual router that commits and whose address nobody in its
// segment can reach.
//
// MUTATION: in unitGroups use name as device, and "VLAN of a member's
// parent" is accepted and "VLAN of a member" is refused. Remove familyIPv6 from
// its loop, and the IPv6 row is accepted. In writtenGroups return after the
// first kind, and "second list" is accepted.
func TestVRRPInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"bridge", "ethernet"})
	}

	for _, tc := range []struct{ name, before, path, member string }{
		{name: "IPv4", path: "interface ethernet eth0 unit 0 ipv4 vrrp group web", member: "eth0"},
		{name: "IPv6", path: "interface ethernet eth0 unit 0 ipv6 vrrp group web", member: "eth0"},
		{
			name: "second list", before: "set interface bridge br0 unit 0 ipv4 vrrp group lan\n",
			path: "interface ethernet eth0 unit 0 ipv4 vrrp group web", member: "eth0",
		},
		{
			name: "VLAN of a member's parent", before: "set interface ethernet eth1 unit 100 vlan-id 100\n",
			path: "interface ethernet eth1 unit 100 ipv4 vrrp group web", member: "eth1.100",
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, tc.before+"set "+tc.path))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			if want := tc.path + `: interface "` + tc.member + `" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "VRRP works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface " + tc.member; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
	for name, lines := range map[string]string{
		"interface":             "set interface ethernet eth2 unit 0 ipv4 vrrp group web",
		"parent of a VLAN":      "set interface ethernet eth1 unit 0 ipv4 vrrp group web",
		"VLAN of a member":      "set interface ethernet eth0 unit 200 vlan-id 200\nset interface ethernet eth0 unit 200 ipv4 vrrp group web",
		"member with no group":  "set interface ethernet eth0 unit 0 ipv4 address 192.0.2.1/24",
		"tracks a member":       "set interface ethernet eth2 unit 0 ipv4 vrrp group web track interface eth0 priority-decrement 10",
		"another VLAN of a tag": "set interface ethernet eth1 unit 200 vlan-id 200\nset interface ethernet eth1 unit 200 ipv6 vrrp group web",
	} {
		t.Run("accepted/"+name, func(t *testing.T) {
			if err := judge(t, lines); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no interface section, no unit or no group gives the
// check no value, and so does a unit whose vlan-id is no number. The name of a
// group is quoted in the path when a command needs it.
// PREVENTS: a panic on such a config, a group judged by the name of the parent of
// its VLAN, and a path that an operator cannot type.
//
// MUTATION: in unitGroups go on after the error of unitVLANID, and "wrong
// vlan-id" answers a value. Write group.Key without QuoteCommandWord, and the
// last path has no quotes.
func TestVRRPInterfaceUseValues(t *testing.T) {
	ethernet := func(unit map[string]any) map[string]any {
		return map[string]any{"interface": map[string]any{
			"backend":  "kernel",
			"ethernet": map[string]any{"eth0": map[string]any{"unit": map[string]any{"0": unit}}},
		}}
	}
	group := map[string]any{"vrrp": map[string]any{"group": map[string]any{"to lab": map[string]any{}}}}
	for name, root := range map[string]map[string]any{
		"no section":    {},
		"empty section": {"interface": map[string]any{}},
		"no group":      ethernet(map[string]any{"ipv4": map[string]any{}}),
		"wrong vlan-id": ethernet(map[string]any{"vlan-id": "blue", "ipv4": group}),
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	want := []ni.InterfaceUseValue{{Value: "eth0", Path: `interface ethernet eth0 unit 0 ipv4 vrrp group "to lab"`}}
	if got := interfaceUseValues(ethernet(map[string]any{"ipv4": group})); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
