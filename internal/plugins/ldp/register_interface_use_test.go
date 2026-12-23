// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registrations this file judges

package ldp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/ldp/yang"
)

// VALIDATES: AC-17 for LDP: a discovery interface of a named instance, and a
// transport address only such an interface holds, are refused with the path an
// operator types, the feature and the fix. Values of the default instance are
// accepted, and so are an address no interface of the config holds and an LSR
// ID. The schema has each covered leaf.
// PREVENTS: an LDP session that commits and never opens, because its interface
// or its source address is in another routing table.
//
// MUTATION: remove one registration, and the covered paths differ. In
// interfaceUseValues return after the first name, and "second interface" is
// accepted. In transportAddressValues read "lsr-id", and the address row is
// accepted and the LSR ID row is refused.
func TestLDPInterfaceUses(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "LDP" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	if want := []string{"ldp/interfaces", "ldp/transport-address"}; !slices.Equal(covered, want) {
		t.Fatalf("LDP covers %q, want %q", covered, want)
	}
	for _, path := range covered {
		if _, err := schema.Lookup(path); err != nil {
			t.Errorf("the schema has no %s: %v", path, err)
		}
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
			"one interface", "set ldp interfaces eth0",
			`ldp interfaces: interface "eth0" belongs to network instance red`,
		},
		{
			"second interface", "set ldp interfaces eth2\nset ldp interfaces eth0",
			`ldp interfaces: interface "eth0" belongs to network instance red`,
		},
		{
			"transport address", "set ldp transport-address 192.0.2.1",
			`ldp transport-address: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`,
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
			if want := "LDP works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
	for name, lines := range map[string]string{
		"interface":                       "set ldp interfaces eth2",
		"address of the default instance": "set ldp transport-address 192.0.2.9",
		"address no interface holds":      "set ldp transport-address 198.51.100.1",
		"LSR ID":                          "set ldp lsr-id 192.0.2.1",
	} {
		t.Run("accepted/"+name, func(t *testing.T) {
			if err := judge(t, lines); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no LDP block, with an empty one, or with a value that
// is no address gives the check no value.
// PREVENTS: a panic on a router with no LDP, and an empty text judged as an
// address.
//
// MUTATION: in transportAddressValues remove the ParseAddr check, and every row
// answers a value.
func TestLDPInterfaceUsesNameNothing(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":      {},
		"empty block":   {"ldp": map[string]any{}},
		"wrong address": {"ldp": map[string]any{"transport-address": "loopback"}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names interfaces %+v, want nothing", name, got)
		}
		if got := transportAddressValues(root); len(got) != 0 {
			t.Errorf("%s: names addresses %+v, want nothing", name, got)
		}
	}
}
