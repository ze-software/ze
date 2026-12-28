// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: predicate.go -- MPLSTransitMTUInUse, SRv6InUse

package kernelcap

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: the transit MTU capability is in use exactly when RSVP-TE runs on
// the kernel FIB, the one configuration that installs a path MTU on an AF_MPLS
// route.
// PREVENTS: an LDP-only or labeled-BGP router warned about an MTU it never
// installs, and an RSVP-TE router on another backend probed for a kernel route
// attribute it does not use.
func TestMPLSTransitMTUInUse(t *testing.T) {
	withKernelFIB := func() *config.Tree {
		tree := config.NewTree()
		tree.GetOrCreateContainer("fib").GetOrCreateContainer("kernel")
		return tree
	}

	rsvp := withKernelFIB()
	rsvp.GetOrCreateContainer("rsvp-te")
	if !MPLSTransitMTUInUse(rsvp) {
		t.Error("RSVP-TE on the kernel FIB installs transit path MTUs, but the predicate says not in use")
	}

	ldp := withKernelFIB()
	ldp.GetOrCreateContainer("ldp")
	if MPLSTransitMTUInUse(ldp) {
		t.Error("LDP installs no path MTU, but the predicate says in use")
	}

	// The other writer is named, because RSVP-TE with no fib block loads the
	// kernel writer under the kernel backend.
	otherBackend := config.NewTree()
	otherBackend.GetOrCreateContainer("fib").GetOrCreateContainer("vpp")
	otherBackend.GetOrCreateContainer("rsvp-te")
	if MPLSTransitMTUInUse(otherBackend) {
		t.Error("RSVP-TE without the kernel FIB programs no AF_MPLS route, but the predicate says in use")
	}

	if MPLSTransitMTUInUse(nil) {
		t.Error("a nil tree is in use")
	}
}

// VALIDATES: SRv6 kernel capabilities are in use when the kernel FIB is
// configured with at least one BGP peer or group, and never without the kernel
// FIB or without any BGP peer/group.
// PREVENTS: probing or warning on non-BGP or non-kernel-FIB routers, and
// missing SRv6 checks on BGP routers whose peers live under a peer group.
func TestSRv6InUse(t *testing.T) {
	withKernelFIB := func() *config.Tree {
		tree := config.NewTree()
		tree.GetOrCreateContainer("fib").GetOrCreateContainer("kernel")
		return tree
	}

	withPeer := withKernelFIB()
	withPeer.GetOrCreateContainer("bgp").AddListEntry("peer", "p1", config.NewTree())
	if !SRv6InUse(withPeer) {
		t.Error("kernel FIB + BGP peer must be in use, but SRv6InUse returned false")
	}

	withGroup := withKernelFIB()
	withGroup.GetOrCreateContainer("bgp").AddListEntry("group", "g1", config.NewTree())
	if !SRv6InUse(withGroup) {
		t.Error("kernel FIB + BGP group must be in use, but SRv6InUse returned false")
	}

	noFIB := config.NewTree()
	noFIB.GetOrCreateContainer("bgp").AddListEntry("peer", "p1", config.NewTree())
	if SRv6InUse(noFIB) {
		t.Error("BGP peer without fib block must not be in use")
	}

	fibNoKernel := config.NewTree()
	fibNoKernel.GetOrCreateContainer("fib")
	fibNoKernel.GetOrCreateContainer("bgp").AddListEntry("peer", "p1", config.NewTree())
	if SRv6InUse(fibNoKernel) {
		t.Error("empty fib block without kernel must not be in use")
	}

	vppFIB := config.NewTree()
	vppFIB.GetOrCreateContainer("fib").GetOrCreateContainer("vpp")
	vppFIB.GetOrCreateContainer("bgp").AddListEntry("peer", "p1", config.NewTree())
	if SRv6InUse(vppFIB) {
		t.Error("BGP peer on VPP FIB must not trigger kernel SRv6 checks")
	}

	noBGP := withKernelFIB()
	if SRv6InUse(noBGP) {
		t.Error("kernel FIB without bgp block must not be in use")
	}

	emptyBGP := withKernelFIB()
	emptyBGP.GetOrCreateContainer("bgp")
	if SRv6InUse(emptyBGP) {
		t.Error("kernel FIB with empty bgp block (no peer or group) must not be in use")
	}

	if SRv6InUse(nil) {
		t.Error("a nil tree must not be in use")
	}
}

// VALIDATES: spec-ipsec-dataplane-selector AC-4 -- IPsecInUse returns true for
// omitted or explicit `kernel` backend with site-to-site peers or remote-access,
// and false when `vpn ipsec backend` selects a non-kernel backend (such as vpp).
// PREVENTS: VPP IPsec configurations triggering Linux XFRM kernel capability
// probes or startup refusals on hosts without CONFIG_XFRM_USER.
func TestIPsecInUseFalseForVPPBackend(t *testing.T) {
	ipsecTreeWithPeer := func(backend string) *config.Tree {
		tree := config.NewTree()
		ipsecNode := tree.GetOrCreateContainer("vpn").GetOrCreateContainer("ipsec")
		if backend != "" {
			ipsecNode.Set("backend", backend)
		}
		ipsecNode.GetOrCreateContainer("site-to-site").AddListEntry("peer", "branch-1", config.NewTree())
		return tree
	}
	ipsecTreeWithRA := func(backend string) *config.Tree {
		tree := config.NewTree()
		ipsecNode := tree.GetOrCreateContainer("vpn").GetOrCreateContainer("ipsec")
		if backend != "" {
			ipsecNode.Set("backend", backend)
		}
		ipsecNode.GetOrCreateContainer("remote-access")
		return tree
	}

	const vppDataPlane = "vpp"

	if !IPsecInUse(ipsecTreeWithPeer("")) {
		t.Error("omitted backend with peer must be in use")
	}
	if !IPsecInUse(ipsecTreeWithPeer(kernelDataPlane)) {
		t.Error("explicit kernel backend with peer must be in use")
	}
	if !IPsecInUse(ipsecTreeWithRA("")) {
		t.Error("omitted backend with remote-access must be in use")
	}
	if !IPsecInUse(ipsecTreeWithRA(kernelDataPlane)) {
		t.Error("explicit kernel backend with remote-access must be in use")
	}
	if IPsecInUse(ipsecTreeWithPeer(vppDataPlane)) {
		t.Error("vpp backend with peer must not trigger Linux XFRM kernel capabilities")
	}
	if IPsecInUse(ipsecTreeWithRA(vppDataPlane)) {
		t.Error("vpp backend with remote-access must not trigger Linux XFRM kernel capabilities")
	}

	peerless := config.NewTree()
	peerless.GetOrCreateContainer("vpn").GetOrCreateContainer("ipsec").Set("backend", kernelDataPlane)
	if IPsecInUse(peerless) {
		t.Error("peerless kernel ipsec block must not be in use")
	}
	if IPsecInUse(nil) {
		t.Error("a nil tree must not be in use")
	}
}

// VALIDATES: StaticNextTableInUse returns true when the kernel FIB loads and
// either static/table/default/route/* or network/instance/*/static/route/* sets
// next-table, and returns false on non-kernel FIBs, plain static routes, or
// nil trees.
// PREVENTS: probing or refusing stock kernels when next-table is unused or on
// VPP, or skipping the gate when next-table is configured only in an instance.
func TestStaticNextTableInUse(t *testing.T) {
	withKernelFIB := func() *config.Tree {
		tree := config.NewTree()
		tree.GetOrCreateContainer("fib").GetOrCreateContainer("kernel")
		return tree
	}

	defaultNextTable := withKernelFIB()
	defTbl := config.NewTree()
	defRoute := config.NewTree()
	defRoute.Set("next-table", "red")
	defTbl.AddListEntry("route", "10.1.0.0/24", defRoute)
	defaultNextTable.GetOrCreateContainer("static").AddListEntry("table", "default", defTbl)
	if !StaticNextTableInUse(defaultNextTable) {
		t.Error("kernel FIB + static/table/default/route next-table must be in use")
	}

	instanceNextTable := withKernelFIB()
	inst := config.NewTree()
	instRoute := config.NewTree()
	instRoute.Set("next-table", "default")
	inst.GetOrCreateContainer("static").AddListEntry("route", "192.0.2.0/24", instRoute)
	instanceNextTable.GetOrCreateContainer("network").AddListEntry("instance", "surfprotect", inst)
	if !StaticNextTableInUse(instanceNextTable) {
		t.Error("kernel FIB + network/instance/*/static/route next-table must be in use")
	}

	plainStatic := withKernelFIB()
	plainTbl := config.NewTree()
	plainRoute := config.NewTree()
	plainRoute.GetOrCreateContainer("next").AddListEntry("hop", "192.0.2.1", config.NewTree())
	plainTbl.AddListEntry("route", "10.2.0.0/24", plainRoute)
	plainStatic.GetOrCreateContainer("static").AddListEntry("table", "default", plainTbl)
	if StaticNextTableInUse(plainStatic) {
		t.Error("plain static route without next-table must not trigger StaticNextTableInUse")
	}

	vppFIB := config.NewTree()
	vppFIB.GetOrCreateContainer("fib").GetOrCreateContainer("vpp")
	vppTbl := config.NewTree()
	vppRoute := config.NewTree()
	vppRoute.Set("next-table", "red")
	vppTbl.AddListEntry("route", "10.1.0.0/24", vppRoute)
	vppFIB.GetOrCreateContainer("static").AddListEntry("table", "default", vppTbl)
	if StaticNextTableInUse(vppFIB) {
		t.Error("static next-table on VPP FIB must not trigger kernelcap StaticNextTableInUse")
	}

	if StaticNextTableInUse(nil) {
		t.Error("a nil tree must not be in use")
	}
}
