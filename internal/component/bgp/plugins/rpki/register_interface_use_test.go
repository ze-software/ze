// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_interface_use.go -- the registration this file judges

package rpki

import (
	"errors"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki/yang"
	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for RPKI: a source address that only an interface of a named
// instance holds is refused with the path an operator types, the feature and the
// fix, also for a cache server that is not the first. An address of the default
// instance is accepted, and so is one no interface of the config holds. The
// schema has the covered leaf.
// PREVENTS: origin validation with no data, because the connection to the cache
// is bound to an address of another routing table.
//
// MUTATION: remove the registration, and the covered paths differ. In
// sourceAddressValues return after the first server, and "second server" is
// accepted.
func TestRPKIInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "RPKI" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	const leaf = "bgp/rpki/cache-server/source-address"
	if !slices.Equal(covered, []string{leaf}) {
		t.Fatalf("RPKI covers %q, want %q", covered, leaf)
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

	const source = "bgp rpki cache-server 192.0.2.200 source-address"
	for name, before := range map[string]string{
		"one server":    "",
		"second server": "set bgp rpki cache-server 192.0.2.100 source-address 192.0.2.9\n",
	} {
		t.Run(name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, before+"set "+source+" 192.0.2.1"))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			if want := source + `: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "RPKI works in the default network instance only"; refusal.Why() != want {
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

// registeredRPKISourceValues returns the registered Values callback for
// bgp/rpki/cache-server/source-address installed by config.RegisterSourceAddress.
func registeredRPKISourceValues(t *testing.T) func(map[string]any) []ni.InterfaceUseValue {
	t.Helper()
	for _, use := range ni.InterfaceUses() {
		if slices.Contains(use.SchemaPaths, "bgp/rpki/cache-server/source-address") {
			return use.Values
		}
	}
	t.Fatal("bgp/rpki/cache-server/source-address is not registered")
	return nil
}

// VALIDATES: a config with no BGP, no cache server, no source address, or a
// source that is no address gives the check no value.
// PREVENTS: a panic on a router with no RPKI, and an empty text judged as an
// address.
//
// MUTATION: in sourceAddressInterfaceUses remove the IsAddr check, and the last
// row answers a value.
func TestRPKIInterfaceUseValues(t *testing.T) {
	sourceAddressValues := registeredRPKISourceValues(t)
	server := func(fields map[string]any) map[string]any {
		return map[string]any{"bgp": map[string]any{"rpki": map[string]any{
			"cache-server": map[string]any{"rtr.example.net": fields},
		}}}
	}
	for name, root := range map[string]map[string]any{
		"no BGP":    {},
		"no server": {"bgp": map[string]any{"rpki": map[string]any{}}},
		"no source": server(map[string]any{}),
		"a word":    server(map[string]any{"source-address": "auto"}),
	} {
		if got := sourceAddressValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	want := []ni.InterfaceUseValue{{Value: "2001:db8::1", Path: "bgp rpki cache-server rtr.example.net source-address"}}
	if got := sourceAddressValues(server(map[string]any{"source-address": "2001:db8::1"})); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
