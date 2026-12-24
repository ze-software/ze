// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_interface_use.go -- the registration this file judges

package bmp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for BMP: a source address that only an interface of a named
// instance holds is refused with the path an operator types, the feature and the
// fix, also for a collector that is not the first. An address of the default
// instance is accepted, and so is one no interface of the config holds. The
// schema has the covered leaf.
// PREVENTS: a collector that never hears from the router, because the connection
// is bound to an address of another routing table.
//
// MUTATION: remove the registration, and the covered paths differ. In
// sourceAddressValues return after the first collector, and "second collector"
// is accepted.
func TestBMPInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "BMP" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	const leaf = "bgp/bmp/sender/collector/source-address"
	if !slices.Equal(covered, []string{leaf}) {
		t.Fatalf("BMP covers %q, want %q", covered, leaf)
	}
	if _, err := schema.Lookup(leaf); err != nil {
		t.Fatalf("the schema has no %s: %v", leaf, err)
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

	const source = "bgp bmp sender collector noc source-address"
	for name, before := range map[string]string{
		"one collector":    "",
		"second collector": "set bgp bmp sender collector lab source-address 192.0.2.9\n",
	} {
		t.Run(name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, before+"set "+source+" 192.0.2.1"))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			if want := source + `: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "BMP works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			for _, outside := range []string{"192.0.2.9", "198.51.100.1"} {
				if err := judge(t, before+"set "+source+" "+outside); err != nil {
					t.Errorf("%s is refused: %v", outside, err)
				}
			}
		})
	}
}

// registeredBMPSourceValues returns the registered Values callback for
// bgp/bmp/sender/collector/source-address installed by config.RegisterSourceAddress.
func registeredBMPSourceValues(t *testing.T) func(map[string]any) []ni.InterfaceUseValue {
	t.Helper()
	for _, use := range ni.InterfaceUses() {
		if slices.Contains(use.SchemaPaths, "bgp/bmp/sender/collector/source-address") {
			return use.Values
		}
	}
	t.Fatal("bgp/bmp/sender/collector/source-address is not registered")
	return nil
}

// VALIDATES: a config with no BGP, no BMP sender, no source address, or a source
// that is no address gives the check no value. The name of a collector is quoted
// in the path when a command needs it.
// PREVENTS: an empty text judged as an address, and a path that an operator
// cannot type.
//
// MUTATION: in sourceAddressInterfaceUses remove the IsAddr check, and the last
// row answers a value. Write entry.Key without QuoteCommandWord, and the path
// has no quotes.
func TestBMPInterfaceUseValues(t *testing.T) {
	sourceAddressValues := registeredBMPSourceValues(t)
	collector := func(fields map[string]any) map[string]any {
		return map[string]any{"bgp": map[string]any{"bmp": map[string]any{"sender": map[string]any{
			"collector": map[string]any{"to lab": fields},
		}}}}
	}
	for name, root := range map[string]map[string]any{
		"no BGP":    {},
		"no sender": {"bgp": map[string]any{"bmp": map[string]any{}}},
		"no source": collector(map[string]any{}),
		"a word":    collector(map[string]any{"source-address": "auto"}),
	} {
		if got := sourceAddressValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	want := []ni.InterfaceUseValue{{Value: "2001:db8::1", Path: `bgp bmp sender collector "to lab" source-address`}}
	if got := sourceAddressValues(collector(map[string]any{"source-address": "2001:db8::1"})); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
