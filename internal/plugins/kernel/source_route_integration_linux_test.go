// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: kernel_integration_linux_test.go -- addUplink, foreignRoute, waitForAnnouncements
// Related: replay_test.go -- the recording bus, runImporter

//go:build linux

package kernel

import (
	"net"
	"net/netip"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	sourceRouteGatewayV4 = "10.0.0.2"
	sourceRouteGatewayV6 = "2001:db8::2"
)

// ipRouteV6 changes one IPv6 route with the ip program, as an operator does. It
// skips the test when the kernel holds no route with a source prefix. Linux names
// the missing option in its answer (ip6_route_info_create).
func ipRouteV6(t *testing.T, args ...string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ip", append([]string{"-6", "route"}, args...)...).CombinedOutput()
	if err == nil {
		return
	}
	if strings.Contains(string(out), "IPV6_SUBTREES") {
		t.Skipf("this kernel is built without CONFIG_IPV6_SUBTREES, so it holds no route limited to a source: %s", out)
	}
	t.Fatalf("ip -6 route %s: %v\n%s", strings.Join(args, " "), err, out)
}

// markMainTable adds an IPv4 route and waits until the importer announces it. The
// kernel reports every change on the importer's one socket, in order, so each
// earlier change has been handled by then.
func markMainTable(t *testing.T, bus *replayBus, prefix netip.Prefix) {
	t.Helper()
	marker := foreignRoute(sourceRouteGatewayV4, wiredMetric)
	marker.Dst = &net.IPNet{IP: prefix.Addr().AsSlice(), Mask: net.CIDRMask(prefix.Bits(), 32)}
	require.NoError(t, netlink.RouteAdd(marker))
	waitForAnnouncements(t, bus, added(prefix, sourceRouteGatewayV4, wiredMetric))
}

// requireNoneOf requires that nothing was ever announced for prefix.
func requireNoneOf(t *testing.T, bus *replayBus, prefix netip.Prefix, why string) {
	t.Helper()
	for _, a := range bus.recorded() {
		require.NotEqual(t, prefix, a.prefix, why)
	}
}

// VALIDATES: spec-vrf-2-route-tables AC-33. On a real kernel, an IPv6 route limited
// to a source prefix is not announced, whether the importer reads it at the start or
// the kernel tells of it later. The route to the same prefix with no source is
// announced, and stays so once the limited ones are removed.
// METHOD: a route to another prefix is added after each change. Its announcement
// says that the change was handled.
// PREVENTS: a BGP peer sending every packet for the prefix to a router that carries
// only those of one source, and the prefix withdrawn while the kernel still forwards
// by the route with no source.
func TestIntegration_KernelImporterLeavesOutARouteLimitedToASource(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	eth0 := addUplink(t, "eth0", "10.0.0.1/24")
	addr, err := netlink.ParseAddr("2001:db8::1/64")
	require.NoError(t, err)
	require.NoError(t, netlink.AddrAdd(eth0, addr))

	// limited is the arguments of ip for the route to the tested prefix that serves
	// the packets from source alone.
	limited := func(verb, source string) []string {
		return []string{verb, replayPrefixV6.String(), "from", source, "via", sourceRouteGatewayV6, "dev", "eth0", "metric", "100"}
	}
	ipRouteV6(t, limited("add", "2001:db8:2::/48")...)
	require.NoError(t, netlink.RouteAdd(foreignRoute(sourceRouteGatewayV4, wiredMetric)))

	bus := newReplayBus()
	importer := newRouteObserver(bus)
	runImporter(t, bus, importer)
	// The announcement of the IPv4 route says that the reads began. The importer
	// then owes no IPv6 read once it made both.
	waitForAnnouncements(t, bus, added(replayPrefixOther, sourceRouteGatewayV4, wiredMetric))
	require.Eventually(t, func() bool { return !importer.readOwedFor(networkinstance.DefaultTableID, true) }, announceTimeout, 20*time.Millisecond)
	requireNoneOf(t, bus, replayPrefixV6, "a route limited to a source was read and announced")

	ipRouteV6(t, limited("add", "2001:db8:3::/48")...)
	markMainTable(t, bus, replayPrefixA)
	requireNoneOf(t, bus, replayPrefixV6, "a route limited to a source was added and announced")

	ipRouteV6(t, "add", replayPrefixV6.String(), "via", sourceRouteGatewayV6, "dev", "eth0", "metric", "100")
	plain := added(replayPrefixV6, sourceRouteGatewayV6, wiredMetric)
	waitForAnnouncements(t, bus, plain)

	ipRouteV6(t, limited("del", "2001:db8:2::/48")...)
	ipRouteV6(t, limited("del", "2001:db8:3::/48")...)
	markMainTable(t, bus, replayPrefixB)
	waitForAnnouncements(t, bus, plain)
}
