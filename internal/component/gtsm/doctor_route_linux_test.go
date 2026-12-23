//go:build linux

// Design: docs/architecture/gtsm.md -- what the doctor says about a host route
// Overview: doctor_route.go -- routeGetCommand, refusedRouteDiagnostic and failedMoveDiagnostic, the code under test
// Related: doctor_linux_test.go -- standInKernel; route_linux_test.go -- standInRoutes; route_settle_linux_test.go -- the fix for each refusal

package gtsm

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// checkRoutes asks the registered check and fails unless it answers one finding
// about address with that fix. It answers the message of the finding.
func checkRoutes(t *testing.T, address, fix string) string {
	t.Helper()
	diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 1 || diags[0].Path != address {
		t.Fatalf("diagnostics = %+v, want one for %s", diags, address)
	}
	if diags[0].Fix != fix {
		t.Errorf("fix = %q, want %q", diags[0].Fix, fix)
	}
	return diags[0].Message
}

// TestGTSMDoctorReportsARouteThatWasNotRenewed fails the lookup of a peer that has
// a GTSM route, so Ze puts that route back. The next publication succeeds.
//
// VALIDATES: the finding names the cause, the old next hop and the command that
// shows the route. It ends with the publication that settles the route.
// PREVENTS: a peer whose packets go to an old next hop with a doctor that reports
// nothing, because a route with the right hop limit is there.
func TestGTSMDoctorReportsARouteThatWasNotRenewed(t *testing.T) {
	for _, test := range []struct {
		peer Peer
		fix  string
	}{
		{peer: gtsmPeer(), fix: "ip -4 route show exact " + gtsmPeer().Addr.String() + "/32"},
		{peer: ipv6Peer(), fix: "ip -6 route show exact " + ipv6Peer().Addr.String() + "/128"},
	} {
		t.Run(test.peer.Addr.String(), func(t *testing.T) {
			peers := []Peer{test.peer}
			captureSeams(t)
			applyRoutes = applyHopLimitRoutes
			refuse := false
			standInRoutes(t, nil, &refuse)
			kernel := &kernelStandIn{
				routes:     []netlink.Route{ownRouteThrough(test.peer, nil)},
				resolveErr: unix.ENETUNREACH,
				tables:     FilterTables(peers, nil),
			}
			standInKernel(t, kernel)
			if err := SetPeers(peers, nil); !errors.Is(err, unix.ENETUNREACH) {
				t.Fatalf("SetPeers = %v, want the lookup that failed", err)
			}

			message := checkRoutes(t, test.peer.Addr.String(), test.fix)
			for _, want := range []string{unix.ENETUNREACH.Error(), "old next hop", "next commit"} {
				if !strings.Contains(message, want) {
					t.Errorf("message = %q, want %q in it", message, want)
				}
			}

			kernel.resolveErr = nil
			if err := SetPeers(peers, nil); err != nil {
				t.Fatalf("SetPeers again: %v", err)
			}
			if diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()}); len(diags) != 0 {
				t.Errorf("diagnostics = %+v once the route is settled, want none", diags)
			}
		})
	}
}

// TestGTSMDoctorCommandsForALinkLocalPeer asks about a peer whose address has a
// zone, before a start and after a route the kernel refused.
//
// VALIDATES: the lookup command names the interface with `oif`, the command that
// lists a host route names none, and a refused route asks for no restart.
// PREVENTS: a fix that `ip` refuses, because it takes no zone in an address, or
// that asks the kernel about another link, and a restart that ends every session
// when the next commit tries the route again.
func TestGTSMDoctorCommandsForALinkLocalPeer(t *testing.T) {
	peer := ipv6Peer()
	peer.Addr = netip.MustParseAddr("fe80::1%eth1")
	const get, show = "ip -6 route get fe80::1 oif eth1", "ip -6 route show exact fe80::1/128"
	standInLinks(t, "eth1")

	t.Run("before a start", func(t *testing.T) {
		offlineWithConfiguredPeers(t, peer)
		standInKernel(t, &kernelStandIn{})
		// A link-local peer is looked up on its own interface. This call puts the lookup
		// back when the case ends, so the next cases find a route.
		standInLinks(t, "eth1")
		routeResolveOn = func(net.IP, int) ([]netlink.Route, error) { return nil, unix.ENETUNREACH }
		checkRoutes(t, peer.Addr.String(), get)
	})
	for name, test := range map[string]struct {
		write error
		fix   string
	}{
		"the write is refused":         {write: unix.EINVAL, fix: get},
		"another route has the metric": {write: unix.EEXIST, fix: show},
	} {
		t.Run(name, func(t *testing.T) {
			captureSeams(t)
			applyRoutes = applyHopLimitRoutes
			refuse := false
			standInRoutes(t, nil, &refuse)
			recordAdds(func(int) error { return test.write })
			standInKernel(t, &kernelStandIn{tables: FilterTables([]Peer{peer}, nil)})
			if err := SetPeers([]Peer{peer}, nil); !errors.Is(err, test.write) {
				t.Fatalf("SetPeers = %v, want the write that was refused", err)
			}
			message := checkRoutes(t, peer.Addr.String(), test.fix)
			if strings.Contains(message, "restart ze") || !strings.Contains(message, "next commit") {
				t.Errorf("message = %q, want the next commit and no order to restart ze", message)
			}
		})
	}
}

// TestGTSMDoctorNamesTheEffectOfEachMissingHalf publishes a peer and takes away
// its route, its rules, or both.
//
// VALIDATES: a missing route is about the ICMP errors Ze sends and a missing rule
// about the packets that arrive, and each is named only when it is missing.
// PREVENTS: an operator told that packets below the floor reach BGP while the rule
// that drops them is in force.
func TestGTSMDoctorNamesTheEffectOfEachMissingHalf(t *testing.T) {
	peer := ipv6Peer()
	routes, tables := []netlink.Route{installedRoute(peer, 255)}, FilterTables([]Peer{peer}, nil)
	for name, test := range map[string]struct {
		kernel      kernelStandIn
		route, term bool
	}{
		"no route": {kernel: kernelStandIn{tables: tables}, route: true},
		"no rule":  {kernel: kernelStandIn{routes: routes}, term: true},
		"neither":  {route: true, term: true},
	} {
		t.Run(name, func(t *testing.T) {
			publishedInThisProcess(t, peer)
			standInKernel(t, &test.kernel)
			diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %+v, want one", diags)
			}
			message := diags[0].Message
			if strings.Contains(message, "ICMP errors to this peer leave with the default hop limit") != test.route {
				t.Errorf("message = %q, names the effect of a missing route: want %v", message, test.route)
			}
			if strings.Contains(message, "is not dropped before it reaches BGP") != test.term {
				t.Errorf("message = %q, names the effect of a missing rule: want %v", message, test.term)
			}
		})
	}
}
