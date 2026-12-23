// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_router_address.go -- the registration this file judges

package ospf

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the router address of OSPF: an address that only a member
// of a named instance holds is refused with the path an operator types, the
// feature and the fix. An address of the default instance, an address no
// interface of the config holds, and an unset leaf are accepted.
// PREVENTS: traffic-engineering LSAs that name an address no OSPF router
// reaches (RFC 3630 Section 2.4.1).
//
// MUTATION: remove the registration, and "member" is accepted. Remove the check
// of an empty address, and "unset" answers a value.
func TestRouterAddressUse(t *testing.T) {
	const addresses = "set interface ethernet eth0 unit 0 ipv4 address 192.0.2.1/24\n" +
		"set interface ethernet eth2 unit 0 ipv4 address 198.51.100.1/24\n"
	for _, tc := range []struct {
		name, lines string
		refused     bool
	}{
		{"member", addresses + "set ospf router-address 192.0.2.1", true},
		{"default instance", addresses + "set ospf router-address 198.51.100.1", false},
		{"no holder", addresses + "set ospf router-address 203.0.113.1", false},
		{"unset", addresses + "set ospf router-id 192.0.2.1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeSetLines(t, tc.lines)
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
			if want := `ospf router-address: address 192.0.2.1 is only on interface "eth0", which belongs to network instance red`; refusal.Problem() != want {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "the router address OSPF advertises works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
		})
	}
	for name, root := range map[string]map[string]any{
		"no block": {},
		"unset":    {"ospf": map[string]any{"router-id": "192.0.2.1"}},
	} {
		if got := routerAddressValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}
}
