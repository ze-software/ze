// Design: docs/features/interfaces.md -- the WAN default routes behind the CE Router Lifetime
// Related: ra_integration_linux_test.go -- the capture socket and the decoder
// Related: wan_defaults_linux_test.go -- the watch alone, with no advertisement

//go:build linux

package ifacera

import (
	"net"
	"net/netip"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/ndp"
	"github.com/ze-software/ze/internal/test/userns"
)

// ceLifetime is the Router Lifetime the unit under test is configured with.
const ceLifetime = 1800

// ceUnit is a LAN unit in the CE role, whose hosts are behind capture, and the
// device of its WAN.
type ceUnit struct {
	spec    iface.RASenderSpec
	wan     netlink.Link
	capture *raCapture
}

// newCEUnit makes the devices of a CE in the network namespace of the process. The
// caller MUST have run userns.Enter or EnterAsRoot: the sender follows the main
// table from a goroutine of its own, so a namespace of one thread is not enough.
// Each test gives its own names, because iface.Resolve remembers a device by name.
func newCEUnit(t *testing.T, router, host, wan string) ceUnit {
	t.Helper()
	require.NoError(t, iface.EnsureBackend())
	require.NoError(t, netlink.LinkAdd(&netlink.Veth{Name: router, PeerName: host}))
	for _, dev := range []string{router, host} {
		writeSysctl(t, dev, "accept_dad", "0")
		// A Router Solicitation would be answered with the advertisement that these
		// tests expect of the WAN change alone.
		writeSysctl(t, dev, "accept_ra", "0")
		setLinkUp(t, dev)
	}
	for _, dev := range []string{router, host} {
		waitLinkLocal(t, dev, 5*time.Second)
	}
	require.NoError(t, netlink.LinkAdd(&netlink.Dummy{Name: wan}))
	setLinkUp(t, wan)
	link, err := netlink.LinkByName(wan)
	require.NoError(t, err)

	until := time.Now().Add(time.Hour)
	return ceUnit{
		wan:     link,
		capture: openRACapture(t, host),
		spec: iface.RASenderSpec{
			Interface: router,
			Unit:      "0",
			WANs:      []string{wan},
			Advertisement: ndp.RAConfig{
				CurHopLimit:    64,
				RouterLifetime: ceLifetime,
			},
			Delegated:       []iface.DelegatedAdvert{iface.NewDelegatedAdvert(wan, testSubnet, testDelegated, until, until)},
			MinimumInterval: 10 * time.Minute,
			MaximumInterval: 10 * time.Minute,
		},
	}
}

// defaultRoute is the IPv6 default route a WAN session installs.
func (u *ceUnit) defaultRoute() *netlink.Route {
	return &netlink.Route{
		LinkIndex: u.wan.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 8*net.IPv6len)},
		Gw:        net.ParseIP("fe80::1"),
		Protocol:  unix.RTPROT_RA,
		Priority:  1024,
		Table:     unix.RT_TABLE_MAIN,
	}
}

// requireLifetimes runs the sender, and requires that its first advertisement has
// Router Lifetime before. It then runs change, and requires that the next has after,
// and leaves for the change: later than MinDelayBetweenRAs allows, and earlier than
// the periodic one, which is MaxInitialAdvertInterval after the first. Both carry the
// delegated prefix.
func (u *ceUnit) requireLifetimes(t *testing.T, before, after uint16, change func()) {
	t.Helper()
	sender := startSender(t, u.spec)
	defer sender.Stop()

	first, err := u.capture.next(10 * time.Second)
	require.NoError(t, err, "no first advertisement")
	require.Equal(t, before, first.message.routerLifetime, "Router Lifetime of the first advertisement")
	u.requirePrefix(t, first)

	change()
	periodic := first.at.Add(ndp.MaxInitialAdvertInterval - time.Second)
	second, err := u.capture.next(time.Until(periodic))
	require.NoError(t, err, "no advertisement before the periodic one")
	require.Equal(t, after, second.message.routerLifetime, "Router Lifetime of the advertisement after the change")
	u.requirePrefix(t, second)
	// The gap is between two reads, not two sends.
	const readTolerance = 200 * time.Millisecond
	require.GreaterOrEqual(t, second.at.Sub(first.at)+readTolerance, ndp.MinDelayBetweenRAs)
}

func (u *ceUnit) requirePrefix(t *testing.T, got capturedRA) {
	t.Helper()
	require.Len(t, got.message.prefixes, 1)
	require.Equal(t, testSubnet.Masked(), got.message.prefixes[0].prefix)
	require.NotZero(t, got.message.prefixes[0].validLifetime, "the delegation still holds")
}

// VALIDATES: spec-vrf-2-route-tables AC-39, the first run with a route event. A CE
// that advertised itself as a default router says that it is none once the kernel
// lost the default route through its WAN. That advertisement does not wait for the
// periodic one, and keeps the prefix (RFC 7084 G-5).
// METHOD: the real sender against the real kernel, read on the other end of a veth.
// PREVENTS: hosts sending their packets to a router with no way out until the next
// periodic advertisement.
func TestIntegration_LostWANDefaultRouteReachesTheHosts(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	unit := newCEUnit(t, "zrg0", "zrg1", "zrg2")
	require.NoError(t, netlink.RouteAdd(unit.defaultRoute()))
	unit.requireLifetimes(t, ceLifetime, 0, func() {
		require.NoError(t, netlink.RouteDel(unit.defaultRoute()))
	})
}

// VALIDATES: spec-vrf-2-route-tables AC-39, the second run. The first advertisement
// has Router Lifetime 0 while the only default route through the WAN is limited to a
// source prefix. Once the kernel has one with no source, the next has the configured
// Router Lifetime.
// PREVENTS: a host with an address of another prefix choosing this router, which
// drops its packets.
func TestIntegration_WANDefaultRouteLimitedToASourceDoesNotCount(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	unit := newCEUnit(t, "zrh0", "zrh1", "zrh2")
	addLimitedDefault(t, unit.wan.Attrs().Name, testDelegated)
	unit.requireLifetimes(t, 0, ceLifetime, func() {
		require.NoError(t, netlink.RouteAdd(unit.defaultRoute()))
	})
}

// addLimitedDefault adds an IPv6 default route for the packets from source alone,
// with the ip program. It skips the test when the kernel holds no such route. Linux
// names the missing option in its answer (ip6_route_info_create).
func addLimitedDefault(t *testing.T, dev string, source netip.Prefix) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ip", "-6", "route", "add", "default",
		"from", source.String(), "via", "fe80::1", "dev", dev).CombinedOutput()
	if err == nil {
		return
	}
	if strings.Contains(string(out), "IPV6_SUBTREES") {
		t.Skipf("this kernel is built without CONFIG_IPV6_SUBTREES, so it holds no route limited to a source: %s", out)
	}
	t.Fatalf("add a default route from %s: %v\n%s", source, err, out)
}
