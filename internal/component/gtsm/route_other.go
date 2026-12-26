//go:build !linux

// Design: docs/architecture/gtsm.md -- non-Linux host-route stub
// Design: standards/rfc/short/rfc5082.md -- the transmit half of the related-message rule
// Overview: route_linux.go -- the implementation this stands in for

package gtsm

import (
	"errors"
	"log/slog"
	"net/netip"
)

// applyHopLimitRoutes reports that the hop-limit route is not installed here.
//
// The route metric is a Linux route attribute (RTAX_HOPLIMIT), and the
// non-Linux build reaches this only in a development environment: ze's daemon
// runs on Linux. It says so once for each peer rather than returning an error:
// an error would make SetPeers retry on every reconcile, and there is nothing
// a retry could install here.
func applyHopLimitRoutes(wanted, previous []Peer) error {
	return applyHopLimitRoutesInTable(defaultTableID, "", wanted, previous)
}

func applyHopLimitRoutesInTable(_ uint32, _ string, wanted, previous []Peer) error {
	_ = previous
	for _, p := range wanted {
		if p.HopLimit == 0 {
			continue
		}
		slog.Default().Warn("GTSM hop-limit route needs Linux, ICMP errors to this peer carry the system default TTL",
			"peer", p.Addr.String(), "hop-limit", p.HopLimit)
	}
	return nil
}

// listHopLimitRoutes answers no route: this build installs none, so an earlier
// run left none.
func listHopLimitRoutes() ([]Peer, error) { return nil, nil }

func listHopLimitRoutesInTable(uint32) ([]Peer, error) { return nil, nil }

// peerOnLink answers the address as it is: no rule of this build reaches a
// kernel, so none needs the name of an interface.
func peerOnLink(addr netip.Addr) (netip.Addr, error) { return addr, nil }

// errNeedsLinux says the hop-limit route is a Linux route attribute, so no
// kernel this build runs on can hold it.
var errNeedsLinux = errors.New("the GTSM hop-limit route needs Linux")

// hopLimitRouteInstalledInTable answers false on every non-Linux platform: the
// route above is never installed, so a doctor run here reports what the
// daemon's own warning says.
func hopLimitRouteInstalledInTable(uint32, Peer) (bool, error) { return false, nil }

// peerRouteResolvableInInstance answers the same reason: the route cannot be
// installed here whatever the kernel resolves.
func peerRouteResolvableInInstance(string, netip.Addr) error { return errNeedsLinux }
