// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Related: held_routes.go -- the code under test
// Related: adoption_test.go -- windowRouter, the router of these commits

package iface

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

const (
	// otherCard is a commit that gives eth0 one address, and not the one of the operator.
	otherCard = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{"ipv4":{"address":"198.51.100.1/24"}}}}}}}`
	// bareCard is a commit that takes every address from eth0. An entry with no unit has no
	// address to reconcile, and leaves the ones of the kernel alone.
	bareCard = `{"interface":{"backend":"test","ethernet":{"eth0":{"unit":{"default":{}}}}}}`

	operatorRoute = "default via 192.0.2.1"
	unrouteEth0   = "unroute eth0"
)

func (k *instanceKernel) hasIPv4(device string) bool {
	return slices.ContainsFunc(k.addrs[device], func(cidr string) bool {
		prefix, err := netip.ParsePrefix(cidr)
		return err == nil && prefix.Addr().Is4()
	})
}

// dropRoutes is what Linux does when a device goes down or loses its last IPv4 address
// (fib_disable_ip). The log has it, so that a test sees a route that came back too.
func (k *instanceKernel) dropRoutes(device string) {
	if len(k.routes[device]) == 0 {
		return
	}
	k.log = append(k.log, "unroute "+device)
	delete(k.routes, device)
}

func (k *instanceKernel) HoldRoutes(devices map[string]bool) (map[string][]HeldRoute, error) {
	held := map[string][]HeldRoute{}
	for device := range devices {
		for _, route := range k.routes[device] {
			held[device] = append(held[device], HeldRoute{Text: route, Message: []byte(device + "|" + route)})
		}
	}
	return held, nil
}

func (k *instanceKernel) ReturnRoutes(routes []HeldRoute) []error {
	outcomes := make([]error, len(routes))
	for i := range routes {
		outcomes[i] = k.returnRoute(&routes[i])
	}
	return outcomes
}

func (k *instanceKernel) returnRoute(route *HeldRoute) error {
	device, text, _ := strings.Cut(string(route.Message), "|")
	if slices.Contains(k.routes[device], text) {
		return nil
	}
	if k.ifaces[device].state != LinkStateUp || !k.hasIPv4(device) {
		return fmt.Errorf("add route %s over %s: network is unreachable", text, device)
	}
	k.routes[device] = append(k.routes[device], text)
	return nil
}

func newRoutedRouter(t *testing.T) *windowRouter {
	t.Helper()
	r := newHeldRouter(t)
	r.k.routes = map[string][]string{"eth0": {operatorRoute}}
	return r
}

// VALIDATES: eth0 is never without an IPv4 address in a commit that gives it another one, nor
// when the earlier config comes back or the commit is refused. So the default route stays.
// PREVENTS: a router whose address is back and that nobody reaches from another network.
//
// MUTATION: without returnAddressOperations in decomposeIfaceOperations the log has "unroute
// eth0" in "abort". Without returnEarly in configUndo.run it has it in "refused on a card the
// running config has". "refused" fails only when giveBack has none either.
func TestTheDefaultRouteStaysWithTheDevice(t *testing.T) {
	assertRouted := func(t *testing.T, r *windowRouter) {
		t.Helper()
		assert.ElementsMatch(t, []string{managementAddress, otherAddress}, r.k.addrs["eth0"])
		assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
		assert.NotContains(t, r.k.log, unrouteEth0)
	}
	t.Run("abort", func(t *testing.T) {
		r := newRoutedRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(otherCard)))
		require.Equal(t, []string{"198.51.100.1/24"}, r.k.addrs["eth0"])
		require.NotContains(t, r.k.log, unrouteEth0, "the commit adds its address before it removes the others")
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assertRouted(t, r)
	})
	t.Run("refused", func(t *testing.T) {
		r := newRoutedRouter(t)
		r.refuse = true
		require.ErrorIs(t, r.reload(otherCard, tx.ReloadApplies), errOtherPluginRefuses)
		assertRouted(t, r)
	})
	// The apply of the running config removes the address of the commit here. In "refused"
	// giveBack does it, after a returnEarly of its own.
	t.Run("refused on a card the running config has", func(t *testing.T) {
		r := newRoutedRouter(t)
		require.NoError(t, r.reload(bareCard, tx.ReloadApplies))
		r.k.addrs["eth0"] = []string{managementAddress, otherAddress}
		r.k.routes["eth0"] = []string{operatorRoute}
		r.k.log = nil
		r.refuse = true
		require.ErrorIs(t, r.reload(otherCard, tx.ReloadApplies), errOtherPluginRefuses)
		assertRouted(t, r)
	})
}

// VALIDATES: a route that the kernel deleted in the commit is there again when the earlier
// config comes back, and when the commit is refused.
// PREVENTS: the same loss where no order of the addresses can keep the route.
//
// MUTATION: drop returnRoutes from giveBack, or readRoutes from readHeld.
func TestARouteThatTheCommitCostIsBack(t *testing.T) {
	t.Run("abort", func(t *testing.T) {
		r := newRoutedRouter(t)
		require.NoError(t, r.window.Confirmed("alice", time.Hour, false, r.commit(bareCard)))
		require.Empty(t, r.k.routes["eth0"])
		require.NoError(t, r.window.Abort("alice"))
		r.wait(t)
		assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
	})
	t.Run("refused", func(t *testing.T) {
		r := newRoutedRouter(t)
		r.refuse = true
		require.ErrorIs(t, r.reload(bareCard, tx.ReloadApplies), errOtherPluginRefuses)
		require.Contains(t, r.k.log, unrouteEth0)
		assert.Equal(t, []string{operatorRoute}, r.k.routes["eth0"])
	})
}
