//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- live-kernel MPLS
// dataplane verification. Exercises the real kernel FIB backend (mplsentry_linux.go,
// nexthop_linux.go) against the QEMU Alpine kernel: program push (IP route + label
// encap), swap (AF_MPLS in->out via next-hop) and pop (AF_MPLS disposition), then
// read the entries back from the kernel. The swap and pop proofs go one step
// further and inject a labeled frame (mplsframe_integration_linux_test.go),
// because an AF_MPLS entry that reads back says nothing about whether the
// kernel forwards on it. This is handover item #1 (kernel push/swap/pop
// end-to-end), which could not be verified on darwin.
package fibkernel

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/test/userns"
)

const mplsPlatformLabels = "/proc/sys/net/mpls/platform_labels"

// loadMPLSModules best-effort loads the kernel MPLS modules. Modules are global;
// the per-netns sysctl tree (net.mpls) only appears once mpls_router is loaded.
// Under userns.Enter the modprobe is refused (loading a module needs the host's
// root), so a host whose kernel has not loaded them skips here, naming them.
func loadMPLSModules(t *testing.T) {
	t.Helper()
	for _, m := range []string{"mpls_router", "mpls_iptunnel"} {
		_ = exec.Command("modprobe", m).Run() //nolint:errcheck,noctx // best-effort module load; verified below
	}
	if _, err := os.Stat(mplsPlatformLabels); err != nil {
		t.Skipf("kernel MPLS unavailable (no %s): %v -- build a kernel with CONFIG_MPLS_ROUTING", mplsPlatformLabels, err)
	}
}

// enableNetnsMPLS raises the per-netns MPLS label space so the kernel accepts
// AF_MPLS routes. Callers MUST switch to the test's network namespace first
// and provide the write privilege through userns.Enter or privileged test setup.
// A refused write fails the test.
func enableNetnsMPLS(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(mplsPlatformLabels, []byte("1048575"), 0o644); err != nil {
		t.Fatalf("cannot set net.mpls.platform_labels in netns: %v", err)
	}
}

// setupDummyLink brings loopback up (egress pop disposition routes out lo) and
// creates an up dummy interface with a connected /24 so next-hops used by
// swap/push routes resolve on-link.
func setupDummyLink(t *testing.T, h *netlink.Handle) {
	t.Helper()
	lo, err := h.LinkByName("lo")
	require.NoError(t, err)
	require.NoError(t, h.LinkSetUp(lo))

	la := netlink.NewLinkAttrs()
	la.Name = "ze-mpls0"
	require.NoError(t, h.LinkAdd(&netlink.Dummy{LinkAttrs: la}))
	link, err := h.LinkByName("ze-mpls0")
	require.NoError(t, err)
	addr, err := netlink.ParseAddr("10.0.0.1/24")
	require.NoError(t, err)
	require.NoError(t, h.AddrAdd(link, addr))
	require.NoError(t, h.LinkSetUp(link))
}

// mplsRoutes returns the fib-kernel-owned AF_MPLS routes keyed by in-label.
func mplsRoutes(t *testing.T, h *netlink.Handle) map[int]netlink.Route {
	t.Helper()
	routes, err := h.RouteList(nil, unix.AF_MPLS)
	require.NoError(t, err)
	out := make(map[int]netlink.Route)
	for i := range routes {
		r := routes[i]
		if r.Protocol != rtprotZE || r.MPLSDst == nil {
			continue
		}
		out[*r.MPLSDst] = r
	}
	return out
}

// VALIDATES: mpls-3 dataplane -- a swap entry installs an AF_MPLS route that the
// kernel accepts, keyed by in-label, carrying the out-label stack and next-hop,
// and the kernel then FORWARDS on it: a frame labeled 100 that arrives on an
// interface with net.mpls.conf.<iface>.input set leaves for next hop 10.0.0.2
// labeled 200, and leaves for nobody while input is unset or once the entry is
// withdrawn.
// PREVENTS: the netlink message AF_MPLS encoding silently failing on a real kernel, and
// a read-back reading green over a plane that forwards nothing.
func TestMPLSIntegration_Swap(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		bed := newMPLSTestbed(t, h)

		f := newFIBKernel(newTestBackend(h))
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:    mplsfibevents.ActionAdd,
			Op:        mplsfibevents.OpSwap,
			InLabel:   100,
			OutLabels: []uint32{200},
			NextHop:   mplsNextHop,
		}}})

		routes := mplsRoutes(t, h)
		swap, ok := routes[100]
		require.True(t, ok, "swap route for in-label 100 not found in kernel")
		require.NotNil(t, swap.NewDst, "swap route must carry an out-label stack")
		dst, ok := swap.NewDst.(*netlink.MPLSDestination)
		require.True(t, ok, "NewDst is *MPLSDestination")
		assert.Equal(t, []int{200}, dst.Labels)
		require.NotNil(t, swap.Via, "swap route must carry a via next-hop")

		// Control: the entry is in the table, and the interface does not accept
		// labeled frames, so the kernel forwards nothing.
		inner := ipv4UDP(netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.20"), 4000, []byte("swap"))
		bed.inject([]uint32{100}, inner)
		bed.requireNothingForwarded("input is unset on " + mplsZeLink)

		bed.enableInput()
		bed.inject([]uint32{100}, inner)
		out := bed.awaitForwarded("MPLS frame", isMPLS)
		assert.Equal(t, []uint32{200}, labelStack(out), "the kernel swapped to another label stack")
		assert.Equal(t, mplsNextMAC, net.HardwareAddr(out[0:6]), "the kernel sent the swapped frame to another next hop")
		assert.Equal(t, inner, out[ethernetHeaderLen+labelEntryLen:], "the kernel altered the inner packet under the swap")

		// Withdraw removes it from the kernel, and the same frame is then dropped.
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionRemove,
			Op:      mplsfibevents.OpSwap,
			InLabel: 100,
		}}})
		_, ok = mplsRoutes(t, h)[100]
		assert.False(t, ok, "swap route should be gone after withdraw")
		bed.inject([]uint32{100}, inner)
		bed.requireNothingForwarded("the swap entry for in-label 100 was withdrawn")
	})
}

// VALIDATES: mpls-4 AC-3 (RFC 4090 facility backup) -- a local-repair backup swap
// installs an AF_MPLS route carrying a TWO-label out-stack (the bypass label over
// the swapped protected label), exactly what rsvpte busFIB.ProgramBackup emits on
// local repair, and the kernel forwards on it: a frame labeled 100 leaves for the
// BYPASS next hop 10.0.0.5 carrying [5000, 200]. This is the live-kernel proof of
// spec assumption A-1: the kernel MPLS backend programs a 2-label facility-backup
// stack in one swap entry, so no new data-plane primitive is needed.
// PREVENTS: the facility-backup label stacking silently failing on a real kernel,
// and a repair that reads back replaced while the frame still takes the old path.
func TestMPLSIntegration_FacilityBackupSwap(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		bed := newMPLSTestbed(t, h)
		bed.enableInput()

		f := newFIBKernel(newTestBackend(h))
		// First the protected LSP's ordinary single-label swap is installed (what
		// rsvpte handleResvTransit emits when the LSP comes up), and the frame
		// takes the protected path.
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:    mplsfibevents.ActionAdd,
			Op:        mplsfibevents.OpSwap,
			InLabel:   100,
			OutLabels: []uint32{200},
			NextHop:   mplsNextHop,
		}}})
		inner := ipv4UDP(netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.20"), 4000, []byte("backup"))
		bed.inject([]uint32{100}, inner)
		out := bed.awaitForwarded("MPLS frame on the protected path", isMPLS)
		require.Equal(t, []uint32{200}, labelStack(out), "the protected swap forwarded another label stack")
		require.Equal(t, mplsNextMAC, net.HardwareAddr(out[0:6]), "the protected swap forwarded to another next hop")

		// On local repair rsvpte busFIB.ProgramBackup re-programs the SAME in-label
		// with the 2-label backup stack [bypass, protected] via the bypass next hop
		// (here a different on-link neighbor, modeling the alternate-link bypass).
		// This must REPLACE the existing swap (RouteReplace), not fail EEXIST.
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:    mplsfibevents.ActionAdd,
			Op:        mplsfibevents.OpSwap,
			InLabel:   100,
			OutLabels: []uint32{5000, 200}, // bypass label outermost, protected label under it
			NextHop:   mplsBypassHop,
		}}})

		swap, ok := mplsRoutes(t, h)[100]
		require.True(t, ok, "backup swap route for in-label 100 not found in kernel")
		require.NotNil(t, swap.NewDst, "backup swap must carry an out-label stack")
		dst, ok := swap.NewDst.(*netlink.MPLSDestination)
		require.True(t, ok, "NewDst is *MPLSDestination")
		assert.Equal(t, []int{5000, 200}, dst.Labels, "2-label facility-backup stack replaced the single-label swap")
		require.NotNil(t, swap.Via, "backup swap must carry a via next-hop")

		// The same frame now takes the bypass: two labels out, to the bypass neighbor.
		bed.inject([]uint32{100}, inner)
		out = bed.awaitForwarded("MPLS frame on the bypass", isMPLS)
		assert.Equal(t, []uint32{5000, 200}, labelStack(out), "the kernel forwarded another label stack after the repair")
		assert.Equal(t, mplsBypassMAC, net.HardwareAddr(out[0:6]), "the kernel forwarded to another next hop than the bypass")
		assert.Equal(t, inner, out[ethernetHeaderLen+2*labelEntryLen:], "the kernel altered the inner packet under the backup stack")

		// Withdraw removes it from the kernel, and the same frame is then dropped.
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action: mplsfibevents.ActionRemove, Op: mplsfibevents.OpSwap, InLabel: 100,
		}}})
		_, ok = mplsRoutes(t, h)[100]
		assert.False(t, ok, "backup swap should be gone after withdraw")
		bed.inject([]uint32{100}, inner)
		bed.requireNothingForwarded("the backup swap for in-label 100 was withdrawn")
	})
}

// VALIDATES: mpls-2 AC-3 / mpls-3 dataplane -- a pop entry with a next-hop
// (penultimate-style disposition) installs an AF_MPLS route with no out-labels,
// and the kernel forwards on it: a frame labeled 101 leaves for next hop 10.0.0.2
// as a bare IPv4 packet, and leaves for nobody while input is unset.
// PREVENTS: a pop that reads back correct while the interface discards every
// labeled frame.
func TestMPLSIntegration_PopWithNextHop(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		bed := newMPLSTestbed(t, h)

		f := newFIBKernel(newTestBackend(h))
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionAdd,
			Op:      mplsfibevents.OpPop,
			InLabel: 101,
			NextHop: mplsNextHop,
		}}})

		pop, ok := mplsRoutes(t, h)[101]
		require.True(t, ok, "pop route for in-label 101 not found in kernel")
		assert.Nil(t, pop.NewDst, "pop route must have no out-label stack")

		// Control: the entry is in the table, and the interface does not accept
		// labeled frames, so the kernel forwards nothing.
		inner := ipv4UDP(netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.20"), 4000, []byte("pop"))
		bed.inject([]uint32{101}, inner)
		bed.requireNothingForwarded("input is unset on " + mplsZeLink)

		bed.enableInput()
		bed.inject([]uint32{101}, inner)
		out := bed.awaitForwarded("IPv4 frame", isIPv4)
		assert.Equal(t, mplsNextMAC, net.HardwareAddr(out[0:6]), "the kernel sent the popped packet to another next hop")
		// The kernel propagates the decremented label TTL into the IPv4 header
		// (net.mpls.ip_ttl_propagate defaults to 1) and refreshes the header
		// checksum, so the popped packet is the inner one with those two fields
		// rewritten. Compare everything else, then the TTL on its own.
		popped := out[ethernetHeaderLen:]
		require.GreaterOrEqual(t, len(popped), len(inner), "the popped packet is shorter than the inner one")
		assert.Equal(t, inner[:8], popped[:8], "the kernel altered the IPv4 header before the TTL")
		assert.Equal(t, inner[12:], popped[12:len(inner)], "the kernel altered the inner packet after the checksum")
		assert.Equal(t, uint8(mplsTTL-1), popped[8], "the kernel wrote another TTL into the popped packet")
	})
}

// VALIDATES: mpls-2 AC-3 / mpls-3 egress -- the LDP and RSVP-TE egress-pop paths
// emit a pop entry with NO next-hop (ultimate-hop popping). The backend must give
// it an output device (loopback) so the kernel accepts it and routes the inner
// packet via a normal FIB lookup, and the kernel then does so: a frame labeled
// 102 whose inner packet is addressed to ze's own address is delivered to a UDP
// socket listening there, and is delivered to nobody while input is unset. Goes
// through the production handleMPLSEntry path.
// PREVENTS: regression of the live-kernel "no such device" rejection that the
// QEMU run surfaced for no-via pops, and a loopback disposition that reads back
// while the popped packet never re-enters the IP receive path.
func TestMPLSIntegration_EgressPopNoNextHop(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		bed := newMPLSTestbed(t, h)

		f := newFIBKernel(newTestBackend(h))
		// Exactly what ldpFIB.programPop / rsvpte busFIB.ProgramPop emit: pop, no
		// out-labels, no via.
		f.handleMPLSEntry(&mplsfibevents.EntryBatch{Entries: []mplsfibevents.Entry{{
			Action:  mplsfibevents.ActionAdd,
			Op:      mplsfibevents.OpPop,
			InLabel: 102,
		}}})

		lo, err := h.LinkByName("lo")
		require.NoError(t, err)
		pop, ok := mplsRoutes(t, h)[102]
		require.True(t, ok, "egress pop route for in-label 102 not found in kernel (no-via pop rejected?)")
		assert.Nil(t, pop.NewDst, "egress pop must have no out-label stack")
		assert.Equal(t, lo.Attrs().Index, pop.LinkIndex, "egress pop must dispose via loopback")

		// The inner packet is from the on-link neighbor to ze's own address, so
		// once popped and re-injected through loopback the FIB delivers it locally.
		conn, port := listenUDP(t)
		inner := ipv4UDP(mplsNextHop, netip.MustParseAddr("10.0.0.1"), port, []byte("egress"))

		// Control: the entry is in the table, and the interface does not accept
		// labeled frames, so nothing reaches the socket.
		bed.inject([]uint32{102}, inner)
		requireNoDatagram(t, conn, "input is unset on "+mplsZeLink)

		bed.enableInput()
		bed.inject([]uint32{102}, inner)
		assert.Equal(t, []byte("egress"), awaitDatagram(t, conn), "the kernel delivered another payload than the popped one")
	})
}

// VALIDATES: mpls-3 dataplane -- a push entry installs an IP route with an MPLS
// label encap (ingress imposition), reusing the rich-route path.
func TestMPLSIntegration_Push(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)

		f := newFIBKernel(newTestBackend(h))
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Add,
			TableID: mainTableID,
			Prefix:  netip.MustParsePrefix("10.9.0.0/24"),
			Labels:  []uint32{300},
			NextHop: netip.MustParseAddr("10.0.0.2"),
		}}))

		routes, err := h.RouteList(nil, netlink.FAMILY_V4)
		require.NoError(t, err)
		var push *netlink.Route
		for i := range routes {
			if routes[i].Protocol == rtprotZE && routes[i].Dst != nil && routes[i].Dst.String() == "10.9.0.0/24" {
				push = &routes[i]
				break
			}
		}
		require.NotNil(t, push, "push route 10.9.0.0/24 not found in kernel")
		require.NotNil(t, push.Encap, "push route must carry an MPLS label encap")
		enc, ok := push.Encap.(*netlink.MPLSEncap)
		require.True(t, ok, "encap is *MPLSEncap")
		assert.Equal(t, []int{300}, enc.Labels)

		// Withdraw removes the push route.
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Withdraw,
			TableID: mainTableID,
			Prefix:  netip.MustParsePrefix("10.9.0.0/24"),
		}}))
		routes, err = h.RouteList(nil, netlink.FAMILY_V4)
		require.NoError(t, err)
		for i := range routes {
			if routes[i].Protocol == rtprotZE && routes[i].Dst != nil && routes[i].Dst.String() == "10.9.0.0/24" {
				t.Fatal("push route should be gone after withdraw")
			}
		}
	})
}

// TestMPLSIntegration_PushImplicitNull: an empty push stack (the downstream
// label was Implicit NULL, RFC 3032 Section 2.1) installs a plain IP route via
// the next hop, with no MPLS encap, and the withdraw removes it.
func TestMPLSIntegration_PushImplicitNull(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)

		f := newFIBKernel(newTestBackend(h))
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Add,
			TableID: mainTableID,
			Prefix:  netip.MustParsePrefix("10.9.0.0/24"),
			NextHop: netip.MustParseAddr("10.0.0.2"),
		}}))

		routes, err := h.RouteList(nil, netlink.FAMILY_V4)
		require.NoError(t, err)
		var plain *netlink.Route
		for i := range routes {
			if routes[i].Protocol == rtprotZE && routes[i].Dst != nil && routes[i].Dst.String() == "10.9.0.0/24" {
				plain = &routes[i]
				break
			}
		}
		require.NotNil(t, plain, "route 10.9.0.0/24 not found in kernel")
		assert.Nil(t, plain.Encap, "Implicit NULL imposes no label")
		assert.Equal(t, "10.0.0.2", plain.Gw.String(), "forwarded via the next hop")

		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Withdraw,
			TableID: mainTableID,
			Prefix:  netip.MustParsePrefix("10.9.0.0/24"),
		}}))
		routes, err = h.RouteList(nil, netlink.FAMILY_V4)
		require.NoError(t, err)
		for i := range routes {
			if routes[i].Protocol == rtprotZE && routes[i].Dst != nil && routes[i].Dst.String() == "10.9.0.0/24" {
				t.Fatal("route should be gone after withdraw")
			}
		}
	})
}

// pushEncapLabels returns the MPLS encap labels of the fib-kernel push route for
// dst, or nil if absent.
func pushEncapLabels(t *testing.T, h *netlink.Handle, dst string) []int { //nolint:unparam // dst kept explicit for call-site readability
	t.Helper()
	routes, err := h.RouteList(nil, netlink.FAMILY_V4)
	require.NoError(t, err)
	for i := range routes {
		if routes[i].Protocol == rtprotZE && routes[i].Dst != nil && routes[i].Dst.String() == dst {
			enc, ok := routes[i].Encap.(*netlink.MPLSEncap)
			if !ok {
				return nil
			}
			return enc.Labels
		}
	}
	return nil
}

// VALIDATES: mpls-2 -- a labeled IP push for a prefix another FIB writer
// already owns does NOT clobber that route (first install uses RouteAdd, which
// fails EEXIST).
func TestMPLSIntegration_PushNoClobberForeignRoute(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)

		const foreignProto = 100 // not rtprotZE
		addProtocolRoute(t, h, "10.9.0.0/24", "10.0.0.2", foreignProto)

		f := newFIBKernel(newTestBackend(h))
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action:  routeaction.Add,
			TableID: mainTableID,
			Prefix:  netip.MustParsePrefix("10.9.0.0/24"),
			Labels:  []uint32{300},
			NextHop: netip.MustParseAddr("10.0.0.2"),
		}}))

		routes, err := h.RouteList(nil, netlink.FAMILY_V4)
		require.NoError(t, err)
		var found *netlink.Route
		for i := range routes {
			if routes[i].Dst != nil && routes[i].Dst.String() == "10.9.0.0/24" {
				found = &routes[i]
			}
		}
		require.NotNil(t, found, "foreign route disappeared")
		assert.Equal(t, foreignProto, int(found.Protocol), "foreign route must be preserved, not taken over by ze")
		assert.Nil(t, found.Encap, "foreign route must not gain an MPLS label encap")
	})
}

// VALIDATES: mpls-2 -- re-advertising a FEC with a new label updates the kernel
// route (RouteReplace), rather than leaving the old label imposed (RouteAdd EEXIST).
func TestMPLSIntegration_PushRelabel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)

		f := newFIBKernel(newTestBackend(h))
		fec := netip.MustParsePrefix("10.9.0.0/24")
		nh := netip.MustParseAddr("10.0.0.2")

		f.processEvent(makeSysribPayload([]incomingChange{{
			Action: routeaction.Add, TableID: mainTableID, Prefix: fec, Labels: []uint32{300}, NextHop: nh,
		}}))
		require.Equal(t, []int{300}, pushEncapLabels(t, h, "10.9.0.0/24"), "initial label")

		// Relabel the same FEC.
		f.processEvent(makeSysribPayload([]incomingChange{{
			Action: routeaction.Update, TableID: mainTableID, Prefix: fec, Labels: []uint32{400}, NextHop: nh,
		}}))
		require.Equal(t, []int{400}, pushEncapLabels(t, h, "10.9.0.0/24"), "relabel must update the kernel route")
	})
}

func requireMPLSSwapOutLabels(t *testing.T, h *netlink.Handle, inLabel int) []int {
	t.Helper()
	route, ok := mplsRoutes(t, h)[inLabel]
	require.True(t, ok, "AF_MPLS route for in-label %d not found in kernel", inLabel)
	require.NotNil(t, route.NewDst, "AF_MPLS route %d has nil NewDst", inLabel)
	dst, ok := route.NewDst.(*netlink.MPLSDestination)
	require.True(t, ok, "AF_MPLS route %d NewDst is %T, want *netlink.MPLSDestination", inLabel, route.NewDst)
	return dst.Labels
}

// TestMPLSIntegration_LeftoverLabelReclaimedByNextWriter exercises real Linux
// AF_MPLS persistence, restart reclaim, cross-source refusal, stale sweep, and
// stop flush across two fibKernel writers sharing one netns and label-owner
// state store.
//
// VALIDATES: spec-fib-kernel-label-ownership AC-12, AC-13, AC-14, AC-19 -- a
// restarting fibKernel lists protocol-250 AF_MPLS in-labels at startupSweep,
// refuses another source with EEXIST without touching the kernel, lets the
// saved source reclaim its in-label in place, sweeps unreclaimed attributed
// in-labels from the kernel and store, and flushes reclaimed AF_MPLS entries
// when stopped with flush-on-stop true.
// PREVENTS: EEXIST refusals on restarting fib-kernel's own AF_MPLS entries,
// orphaned AF_MPLS entries after restart reconvergence, or AF_MPLS leaks on
// flush-on-stop true.
func TestMPLSIntegration_LeftoverLabelReclaimedByNextWriter(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		h, err := netlink.NewHandle()
		require.NoError(t, err)
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)

		const (
			labelReclaimed uint32 = 16201
			labelSwept     uint32 = 16202
			sourceSaved    uint16 = 2
			sourceOther    uint16 = 1
		)
		nh := netip.MustParseAddr("10.0.0.2")
		store := newFakeLabelOwnerStore()

		// 1. First fibKernel installs two AF_MPLS swaps for source 2 and stops
		// with flush-on-stop false (both entries stay in the Linux AF_MPLS table).
		first := newFIBKernel(newTestBackend(h))
		first.setLabelOwnerStore(store)
		var ackErr error
		first.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{
				{
					Action:    mplsfibevents.ActionAdd,
					Op:        mplsfibevents.OpSwap,
					InLabel:   labelReclaimed,
					OutLabels: []uint32{2001},
					NextHop:   nh,
					Source:    sourceSaved,
				},
				{
					Action:    mplsfibevents.ActionAdd,
					Op:        mplsfibevents.OpSwap,
					InLabel:   labelSwept,
					OutLabels: []uint32{2002},
					NextHop:   nh,
					Source:    sourceSaved,
				},
			},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr)
		require.Equal(t, []int{2001}, requireMPLSSwapOutLabels(t, h, int(labelReclaimed)))
		require.Equal(t, []int{2002}, requireMPLSSwapOutLabels(t, h, int(labelSwept)))

		// Simulate stop with flush-on-stop false: admit no more writes, flush
		// dirty store buckets, remove no kernel AF_MPLS entries.
		first.beginStop()
		first.flushDirtyLabelOwnerBuckets()
		require.Equal(t, []int{2001}, requireMPLSSwapOutLabels(t, h, int(labelReclaimed)))
		require.Equal(t, []int{2002}, requireMPLSSwapOutLabels(t, h, int(labelSwept)))
		require.Equal(t, map[uint32]uint16{labelReclaimed: sourceSaved, labelSwept: sourceSaved},
			store.bucketMap(t, labelOwnerBucket(labelReclaimed)))

		// 2. Second fibKernel opens against the same netns and state store.
		second := newFIBKernel(newTestBackend(h))
		second.setLabelOwnerStore(store)
		stale := second.startupSweep()
		require.True(t, second.hasStaleMPLS(), "startupSweep must record leftover protocol-250 AF_MPLS in-labels")

		// 3. AC-13: another source (1) trying to add 16201 is refused with EEXIST
		// without touching the real kernel entry.
		second.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   labelReclaimed,
				OutLabels: []uint32{3001},
				NextHop:   nh,
				Source:    sourceOther,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.ErrorIs(t, ackErr, unix.EEXIST, "other source must be refused with EEXIST over saved-source leftover")
		assert.Equal(t, []int{2001}, requireMPLSSwapOutLabels(t, h, int(labelReclaimed)),
			"refused other-source add must leave kernel AF_MPLS entry untouched")

		// 4. AC-12: saved source (2) reclaims 16201 cleanly in place with new out-label 2101.
		second.handleMPLSEntry(&mplsfibevents.EntryBatch{
			Entries: []mplsfibevents.Entry{{
				Action:    mplsfibevents.ActionAdd,
				Op:        mplsfibevents.OpSwap,
				InLabel:   labelReclaimed,
				OutLabels: []uint32{2101},
				NextHop:   nh,
				Source:    sourceSaved,
			}},
			Acknowledge: func(err error) { ackErr = err },
		})
		require.NoError(t, ackErr, "saved source must reclaim its own leftover AF_MPLS in-label without EEXIST")
		assert.Equal(t, []int{2101}, requireMPLSSwapOutLabels(t, h, int(labelReclaimed)),
			"reclaimed AF_MPLS entry must reflect updated out-label in kernel")

		// 5. AC-14: sweepStale removes unreclaimed 16202 from kernel and store
		// while leaving reclaimed 16201 intact.
		second.sweepStale(stale)
		routes := mplsRoutes(t, h)
		_, stillHasSwept := routes[int(labelSwept)]
		assert.False(t, stillHasSwept, "unreclaimed attributed in-label 16202 must be swept from kernel")
		assert.Equal(t, []int{2101}, requireMPLSSwapOutLabels(t, h, int(labelReclaimed)),
			"reclaimed in-label 16201 must survive stale sweep")
		assert.Equal(t, map[uint32]uint16{labelReclaimed: sourceSaved},
			store.bucketMap(t, labelOwnerBucket(labelReclaimed)),
			"store must drop swept 16202 and retain reclaimed 16201")

		// 6. AC-19: stopping second fibKernel with flush-on-stop true removes
		// reclaimed 16201 from the kernel and forgets it in the store.
		second.beginStop()
		second.flushRoutes()
		routes = mplsRoutes(t, h)
		_, stillHasReclaimed := routes[int(labelReclaimed)]
		assert.False(t, stillHasReclaimed, "flushRoutes must remove reclaimed AF_MPLS in-label 16201 from kernel")
		assert.Nil(t, store.bucketMap(t, labelOwnerBucket(labelReclaimed)),
			"flushRoutes must forget flushed AF_MPLS in-label from store")
	})
}
