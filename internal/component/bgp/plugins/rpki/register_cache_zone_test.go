// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: register_cache_zone.go -- the registration this file judges

package rpki

import (
	"errors"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rpki/yang"
	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the RPKI cache servers: an address that names a member of
// a named instance is refused with the path an operator types, the feature and
// the fix, also for a server that is not the first. The zone of another
// interface, an address with no zone, a host name and a config with no RPKI
// block are accepted.
// PREVENTS: origin validation with no data, because the cache is on a link of
// another routing table.
//
// MUTATION: remove the registration, and every refused row is accepted. Return
// after the first server, and "second server" is accepted.
func TestCacheServerZone(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}

	const member = "bgp rpki cache-server fe80::1%eth0"
	const trusted = " trusted-network true"
	for _, tc := range []struct {
		name, lines string
		refused     bool
	}{
		{"member", "set " + member + trusted, true},
		{"second server", "set bgp rpki cache-server 192.0.2.1" + trusted + "\nset " + member + trusted, true},
		{"another interface", "set bgp rpki cache-server fe80::1%eth2" + trusted, false},
		{"no zone", "set bgp rpki cache-server 2001:db8::1" + trusted, false},
		{"host name", "set bgp rpki cache-server rtr.example.net" + trusted, false},
		{"no section", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewSetParser(schema).Parse(tc.lines)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.lines, err)
			}
			root := tree.ToPluginMap()
			root["interface"] = map[string]any{"ethernet": map[string]any{
				"eth0": map[string]any{}, "eth2": map[string]any{},
			}}
			err = ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("got %v, want an operator refusal", err)
			}
			if want := member + `: interface "eth0" belongs to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a link-local connection to an RPKI cache works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
}
