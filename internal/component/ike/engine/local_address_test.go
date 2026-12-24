// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- following a dynamic WAN address
// Related: dynamic_wan.go -- planPeers, usesAutoLocal
// Related: cycle_addr.go -- resolveCyclePair

package engine

import (
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: AC-4, AC-5, AC-6 -- planPeers treats local-address auto identically to
// today's absent value: with vpn ipsec interface set and an address present, auto takes
// the interface's IPv4 address and sets fromInterface; with no address, auto waits; with
// no interface, auto stays empty so resolveCyclePair asks the routing table.
// PREVENTS: auto being skipped by interface binding or failing to ask the route when no
// interface is configured.
func TestPlanAuto(t *testing.T) {
	t.Run("interface with address", func(t *testing.T) {
		autoPeer := ipsec.SiteToSitePeer{Name: "hq", RemoteAddress: "198.51.100.9"}
		autoPeer.SetLocalSource(network.SourceAddressAuto())

		pinnedPeer := ipsec.SiteToSitePeer{Name: "dc", RemoteAddress: "198.51.100.20", LocalAddress: "192.0.2.5", LocalAddressKind: network.SourceAddr}

		cfg := testIPsecConfig(autoPeer, pinnedPeer)
		cfg.Interface = "pppoe0"

		plan := planPeers(cfg, "203.0.113.10")
		if len(plan.waiting) != 0 {
			t.Fatalf("waiting = %v, want empty", plan.waiting)
		}
		if got := plan.cfg.Peers["hq"].LocalAddress; got != "203.0.113.10" {
			t.Errorf("hq LocalAddress = %q, want 203.0.113.10", got)
		}
		if !plan.fromInterface["hq"] {
			t.Errorf("hq not marked fromInterface")
		}
		if got := plan.hostOf["hq"]; got != "203.0.113.10" {
			t.Errorf("hq hostOf = %q, want 203.0.113.10", got)
		}
		if got := plan.cfg.Peers["dc"].LocalAddress; got != "192.0.2.5" {
			t.Errorf("dc LocalAddress = %q, want 192.0.2.5", got)
		}
		if plan.fromInterface["dc"] {
			t.Errorf("dc unexpectedly marked fromInterface")
		}
		if got := peersWithoutLocalAddress(cfg); got != 1 {
			t.Errorf("peersWithoutLocalAddress = %d, want 1", got)
		}
	})

	t.Run("interface with no address", func(t *testing.T) {
		autoPeer := ipsec.SiteToSitePeer{Name: "hq", RemoteAddress: "198.51.100.9"}
		autoPeer.SetLocalSource(network.SourceAddressAuto())

		cfg := testIPsecConfig(autoPeer)
		cfg.Interface = "pppoe0"

		plan := planPeers(cfg, "")
		if len(plan.waiting) != 1 || plan.waiting[0] != "hq" {
			t.Fatalf("waiting = %v, want [hq]", plan.waiting)
		}
		if _, ok := plan.cfg.Peers["hq"]; ok {
			t.Errorf("hq should not be in running peers while waiting")
		}
	})

	t.Run("no interface uses route source", func(t *testing.T) {
		autoPeer := ipsec.SiteToSitePeer{Name: "hq", RemoteAddress: "198.51.100.9"}
		autoPeer.SetLocalSource(network.SourceAddressAuto())

		cfg := testIPsecConfig(autoPeer)
		plan := planPeers(cfg, "")
		gotPeer, ok := plan.cfg.Peers["hq"]
		if !ok {
			t.Fatalf("hq missing from running peers")
		}
		if !gotPeer.LocalSource().IsAuto() || gotPeer.LocalAddress != "" {
			t.Fatalf("hq LocalSource = %v (addr=%q), want auto (\"\")",
				gotPeer.LocalSource(), gotPeer.LocalAddress)
		}

		origResolve := resolveRemoteFn
		origRoute := routeSourceFn
		t.Cleanup(func() {
			resolveRemoteFn = origResolve
			routeSourceFn = origRoute
		})
		resolveRemoteFn = func(host string) (*net.UDPAddr, error) {
			return &net.UDPAddr{IP: net.ParseIP(host), Port: 500}, nil
		}
		routeCalls := 0
		routeSourceFn = func(net.IP) (net.IP, error) {
			routeCalls++
			return net.ParseIP("198.51.100.2"), nil
		}

		pair, err := resolveCyclePair("hq", gotPeer)
		if err != nil {
			t.Fatalf("resolveCyclePair(auto): %v", err)
		}
		if routeCalls != 1 {
			t.Fatalf("routeSourceFn calls = %d, want 1", routeCalls)
		}
		if got := pair.local.String(); got != "198.51.100.2" {
			t.Fatalf("pair.local = %s, want 198.51.100.2", got)
		}
	})
}
