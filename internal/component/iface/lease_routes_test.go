// Design: docs/architecture/config/apply-ordering.md -- the routes that need the lease of Ze's own DHCP client
// Related: lease_routes.go -- the code under test
// Related: adopted.go -- disturbedDevices, which decides whose routes are held

package iface

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const leasedCard = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"dhcp":{"enabled":"true"}}}}}}}}`

// disturbedBy answers the devices whose routes the commit from running to next holds.
func disturbedBy(t *testing.T, next, running *ifaceConfig, k Backend) map[string]bool {
	t.Helper()
	infos, err := k.ListInterfaces()
	require.NoError(t, err)
	next.held = heldIn(infos)
	next.adopts = adoptionOf(next, next.held, infos)
	return next.disturbedDevices(running, infos)
}

// VALIDATES: a commit that takes the DHCP client from a card holds the routes of the card, and
// one that keeps the client does not.
// PREVENTS: a refused commit from dhcp to a static address that loses the routes over the lease.
//
// MUTATION: drop the loop over configuredDHCP from disturbedDevices.
func TestACardThatLosesItsLeaseIsDisturbed(t *testing.T) {
	k := newInstanceKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
	k.addrs["eth0"] = []string{managementAddress}
	require.NoError(t, RegisterLeasedAddresses("eth0", "lease-test", []string{managementAddress}))
	t.Cleanup(func() { UnregisterLeasedAddresses("lease-test") })
	running := parsedConfig(t, leasedCard, networkNone)

	assert.True(t, disturbedBy(t, parsedConfig(t, otherCard, networkNone), running, k)["eth0"])
	assert.False(t, disturbedBy(t, parsedConfig(t, leasedCard, networkNone), running, k)["eth0"])
}

// VALIDATES: a tunnel with another remote end, a bond with another mode and the ports of a
// cross-connect that goes lose their routes, though no address and no name changed.
// PREVENTS: a refused commit that leaves such a device without the routes of the operator.
//
// MUTATION: drop remadeDevices, the loop over cfg.Tunnel or the one over cfg.Bond from
// replacedDevices.
func TestADeviceThatIsMadeAgainIsDisturbed(t *testing.T) {
	config := func(remote string, mode BondMode) *ifaceConfig {
		return &ifaceConfig{
			Backend: "test",
			Tunnel:  []tunnelEntry{{ifaceEntry: ifaceEntry{Name: "tun0"}, Spec: TunnelSpec{Name: "tun0", Kind: TunnelKindGRE, RemoteAddress: remote}}},
			Bond:    []bondEntry{{ifaceEntry: ifaceEntry{Name: "bond0"}, Spec: BondSpec{Name: "bond0", Mode: mode}}},
		}
	}
	running := config("198.51.100.1", BondModeActiveBackup)
	running.CrossConnect = []crossConnect{{Name: "pair", Ports: [2]ifaceEntry{{Name: "veth0"}, {Name: "veth1"}}}}
	k := newInstanceKernel(t,
		fakeIface{name: "tun0", linkType: "gre", index: 2, state: LinkStateUp},
		fakeIface{name: "bond0", linkType: TypeBond, index: 3, state: LinkStateUp},
		fakeIface{name: "veth0", linkType: TypeVeth, index: 4, state: LinkStateUp})

	disturbed := disturbedBy(t, config("198.51.100.2", BondMode8023AD), running, k)
	for _, device := range []string{"tun0", "bond0", "veth0"} {
		assert.True(t, disturbed[device], device)
	}
	same := disturbedBy(t, config("198.51.100.1", BondModeActiveBackup), running, k)
	assert.False(t, same["tun0"])
	assert.False(t, same["bond0"])
}

// VALIDATES: a route that the kernel refuses while the lease of Ze is not back waits for it, and
// goes back once it is there. A commit that begins first drops it with a warning.
// PREVENTS: a route that is lost for good because it was written a moment before its address.
//
// MUTATION: drop the test of awaitsLease from returnRoutes, keep from warnNotGivenBack, or
// ReturnRoutes from retry. Drop logNotGivenBack from drop, and "a new commit" fails.
func TestARouteWaitsForTheLease(t *testing.T) {
	waiting := func(t *testing.T) *instanceKernel {
		t.Helper()
		k := newInstanceKernel(t, fakeIface{name: "eth0", linkType: zeTypeEthernet, index: 2, state: LinkStateUp})
		k.routes = map[string][]string{}
		routesForLease.drop()
		t.Cleanup(routesForLease.drop)
		held := heldInterfaces{"eth0": {
			leased: map[string]bool{managementAddress: true},
			routes: []HeldRoute{{Text: operatorRoute, Message: []byte("eth0|" + operatorRoute)}},
		}}
		require.Empty(t, warningsFrom(t, func() { warnNotGivenBack("lost", held.returnRoutes(heldInterfaces{"eth0": {}}, k)) }))
		routesForLease.retry(k)
		require.Empty(t, k.routes["eth0"], "the address is not there")
		return k
	}
	t.Run("the lease arrives", func(t *testing.T) {
		k := waiting(t)
		k.addrs["eth0"] = []string{managementAddress}
		routesForLease.retry(k)
		assert.Equal(t, []string{operatorRoute}, k.routes["eth0"])
		assert.Empty(t, warningsFrom(t, routesForLease.drop))
	})
	t.Run("a new commit", func(t *testing.T) {
		waiting(t)
		assert.Contains(t, strings.Join(warningsFrom(t, routesForLease.drop), "\n"), "a route that waited for a lease is not back")
		assert.Empty(t, warningsFrom(t, routesForLease.drop), "it is dropped")
	})
}
