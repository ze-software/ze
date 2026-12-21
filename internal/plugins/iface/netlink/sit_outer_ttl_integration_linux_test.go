// Design: docs/features/interfaces.md -- Outer-header TTL
// Related: tunnel_outer_df_integration_linux_test.go -- v4Underlay and requireOuter
// Related: tunnel_linux.go -- buildSittun, which decides whether a TTL is sent

//go:build linux

package ifacenetlink

import (
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestSITOuterTTLFollowsTheLeaf reads the outer header a sit tunnel puts on the
// wire for each form of its ttl leaf.
//
// VALIDATES: a written ttl 0 copies the inner hop limit, 64 stays 64 whether or
// not no-pmtu-discovery is set, and another value is sent unchanged.
// PREVENTS: a ttl 0 the create message leaves out, which the kernel reads as 64,
// and a 64 sent as 0 to keep Don't Fragment clear, which would inherit.
func TestSITOuterTTLFollowsTheLeaf(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, row := range []struct {
		name         string
		ttl          uint8
		noDiscovery  bool
		dontFragment bool
		outerTTL     uint8
	}{
		{"ttl_0", 0, false, true, labForwardedTTL},
		{"ttl_0_no_discovery", 0, true, false, labForwardedTTL},
		{"ttl_64", 64, false, true, 64},
		{"ttl_64_no_discovery", 64, true, false, 64},
		{"ttl_33", 33, false, true, 33},
	} {
		t.Run(row.name, func(t *testing.T) {
			withTunnelNetNS(t, func(b iface.Backend) {
				lab := newTunnelLab(t, b, labUnderlayMTU)
				link := lab.create(t, underSIT.spec(row.ttl, row.noDiscovery), underSIT.far())
				requireOuter(t, underSIT.throughTunnel(t, lab, link), row.dontFragment, row.outerTTL)
			})
		})
	}
}
