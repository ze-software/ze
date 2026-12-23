// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registrations this file judges

package rsvpte

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/rsvpte/yang"
)

// VALIDATES: AC-17 for RSVP-TE: an interface of a named instance, and a router
// ID only such an interface holds, are refused with the path an operator types,
// the feature and the fix. Values of the default instance are accepted, and so
// is a router ID no interface of the config holds. The schema has each covered
// leaf, the key of the interface list included.
// PREVENTS: a tunnel that commits and never signals, because its interface or
// its source address is in another routing table.
//
// MUTATION: remove one registration, and the covered paths differ. In
// interfaceUseValues return after the first entry, and "second interface" is
// accepted. In routerIDValues return nil, and "router ID" is accepted.
func TestRSVPTEInterfaceUses(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "RSVP-TE" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	if want := []string{"rsvp-te/interface/name", "rsvp-te/router-id"}; !slices.Equal(covered, want) {
		t.Fatalf("RSVP-TE covers %q, want %q", covered, want)
	}
	if _, err := schema.Lookup("rsvp-te/router-id"); err != nil {
		t.Errorf("the schema has no router-id: %v", err)
	}
	node, err := schema.Lookup("rsvp-te/interface")
	if err != nil {
		t.Fatalf("the schema has no interface list: %v", err)
	}
	if list, isList := node.(*config.ListNode); !isList || list.KeyName != "name" {
		t.Fatalf("rsvp-te/interface is no list with the key name: %+v", node)
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	holding := func(address string) map[string]any {
		return map[string]any{"unit": map[string]any{
			"0": map[string]any{"ipv4": map[string]any{"address": []any{address}}},
		}}
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		root := tree.ToPluginMap()
		root["interface"] = map[string]any{"ethernet": map[string]any{
			"eth0": holding("192.0.2.1/24"), "eth2": holding("192.0.2.9/24"),
		}}
		return ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
	}

	for _, tc := range []struct{ name, lines, problem string }{
		{
			"one interface", "set rsvp-te interface eth0",
			`rsvp-te interface eth0: interface "eth0" belongs to network instance red`,
		},
		{
			"second interface", "set rsvp-te interface ens1\nset rsvp-te interface eth0",
			`rsvp-te interface eth0: interface "eth0" belongs to network instance red`,
		},
		{
			"router ID", "set rsvp-te router-id 192.0.2.1",
			`rsvp-te router-id: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`,
		},
	} {
		t.Run("refused/"+tc.name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, tc.lines))
			if !ok {
				t.Fatalf("%s: want an operator refusal", tc.lines)
			}
			if !strings.HasPrefix(refusal.Problem(), tc.problem) {
				t.Errorf("problem %q, want %q", refusal.Problem(), tc.problem)
			}
			if want := "RSVP-TE works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
	for name, lines := range map[string]string{
		"interface":                         "set rsvp-te interface eth2",
		"router ID of the default instance": "set rsvp-te router-id 192.0.2.9",
		"router ID no interface holds":      "set rsvp-te router-id 198.51.100.1",
	} {
		t.Run("accepted/"+name, func(t *testing.T) {
			if err := judge(t, lines); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no RSVP-TE block, with an empty one, or with a value
// that is no address gives the check no value. An entry stored under a generated
// key answers the written name.
// PREVENTS: a panic on a router with no RSVP-TE, and a generated key compared
// with the interfaces of an instance.
//
// MUTATION: in routerIDValues remove the ParseAddr check, and every row answers
// a value. In interfaceUseValues use entry.Key as Value, and the generated key
// answers eth0#1.
func TestRSVPTEInterfaceUsesNameNothing(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":        {},
		"empty block":     {"rsvp-te": map[string]any{}},
		"wrong router ID": {"rsvp-te": map[string]any{"router-id": "loopback"}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names interfaces %+v, want nothing", name, got)
		}
		if got := routerIDValues(root); len(got) != 0 {
			t.Errorf("%s: names addresses %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"rsvp-te": map[string]any{"interface": map[string]any{
		"eth0#1": map[string]any{"!list-key": []any{"eth0"}},
	}}}
	if got := interfaceUseValues(root); len(got) != 1 || got[0].Value != "eth0" {
		t.Errorf("a generated key answers %+v, want eth0", got)
	}
}
