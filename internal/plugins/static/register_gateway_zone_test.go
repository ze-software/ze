// Design: docs/architecture/cli/command-namespacing.md -- a gateway address that names an interface of another instance
// Related: register_gateway_zone.go -- the registration this file judges

package static

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the gateway of a static route: a link-local gateway that
// names a member of a named instance is refused in the main table and in a named
// table, also for a second hop and a second route, with the path an operator
// types, the feature and the fix. The name of a table is quoted when a command
// needs it. The zone of an interface of the default instance and a gateway with
// no zone are accepted.
// PREVENTS: a route of the default instance that leaves by a device of another
// one, which the interface leaf refuses and the address did not.
//
// MUTATION: remove the registration, and every refused row is accepted. In
// gatewayZoneValues leave out one of the two loops, and its rows are accepted;
// write table.Key without QuoteCommandWord, and "quoted table" has another path.
// In routeGatewayZones return after the first hop, and "second hop" or "second
// route" is accepted.
func TestGatewayZone(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	const (
		mainRoute  = "static table default route 2001:db8::/32 next hop "
		firstRoute = "static table default route 2001:db7::/32 next hop "
		namedRoute = "routing table lab static route ::/0 next hop "
		spaceRoute = `routing table "to lab" static route ::/0 next hop `
	)
	for _, tc := range []struct{ name, lines, path string }{
		{"main table", "set " + mainRoute + "fe80::1%eth0", mainRoute + "fe80::1%eth0"},
		{"second hop", "set " + mainRoute + "fe80::1%eth2\nset " + mainRoute + "fe80::2%eth0", mainRoute + "fe80::2%eth0"},
		{"second route", "set " + firstRoute + "fe80::1%eth2\nset " + mainRoute + "fe80::1%eth0", mainRoute + "fe80::1%eth0"},
		{"named table", "set " + namedRoute + "fe80::1%eth0", namedRoute + "fe80::1%eth0"},
		{"quoted table", "set " + spaceRoute + "fe80::1%eth0", spaceRoute + "fe80::1%eth0"},
		{"another interface", "set " + mainRoute + "fe80::1%eth2", ""},
		{"no zone", "set " + mainRoute + "2001:db8::1\nset " + namedRoute + "2001:db8::1", ""},
		{"no route", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewSetParser(schema).Parse(tc.lines)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.lines, err)
			}
			err = ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
			if tc.path == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("got %v, want an operator refusal", err)
			}
			if want := tc.path + `: interface "eth0" belongs to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a link-local next hop of a static route works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
}
