// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- following a dynamic WAN address
// Related: dynamic_wan.go -- planPeers, usesAutoLocal, publishWaiting
// Related: cycle_addr.go -- resolveCyclePair
// Related: doctor_interface_address.go -- checkIPsecInterfaceAddress
// Related: register.go -- closed block registration, peersWithoutLocalAddress, unbindablePeers
// Related: fsm.go -- PeerSession.runInitiator

package engine

import (
	"bytes"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/plugin/registry"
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

func testIPsecLocalAddrTree(peerName, localAddr, remoteAddr string) *config.Tree {
	tree := config.NewTree()
	vpn := tree.GetOrCreateContainer("vpn")
	sec := vpn.GetOrCreateContainer("ipsec")

	ikeProp := config.NewTree()
	ikeProp.Set("encryption", "aes256")
	ikeProp.Set("hash", "sha256")
	ikeProp.Set("dh-group", "14")
	ikeEntry := config.NewTree()
	ikeEntry.AddListEntry("proposal", "1", ikeProp)
	sec.AddListEntry("ike-group", "IKE", ikeEntry)

	espProp := config.NewTree()
	espProp.Set("encryption", "aes256")
	espProp.Set("hash", "sha256")
	espEntry := config.NewTree()
	espEntry.AddListEntry("proposal", "1", espProp)
	sec.AddListEntry("esp-group", "ESP", espEntry)

	sts := sec.GetOrCreateContainer("site-to-site")
	peer := config.NewTree()
	peer.Set("ike-group", "IKE")
	peer.Set("esp-group", "ESP")
	peer.Set("remote-address", remoteAddr)
	if localAddr != "" {
		peer.Set("local-address", localAddr)
	}
	auth := peer.GetOrCreateContainer("authentication")
	auth.Set("mode", "pre-shared-secret")
	auth.Set("pre-shared-secret", "test-secret")
	sts.AddListEntry("peer", peerName, peer)

	good := config.NewTree()
	good.Set("ike-group", "IKE")
	good.Set("esp-group", "ESP")
	good.Set("remote-address", "198.51.100.2")
	good.Set("local-address", "192.0.2.2")
	goodAuth := good.GetOrCreateContainer("authentication")
	goodAuth.Set("mode", "pre-shared-secret")
	goodAuth.Set("pre-shared-secret", "test-secret")
	sts.AddListEntry("peer", "ok", good)
	return tree
}

// VALIDATES: AC-12, AC-16a, R-2 -- initiating peers whose local-address is unstated
// (absent, 0.0.0.0, ::, or mismatched address family) are placed in plan.held, excluded
// from plan.cfg.Peers, plan.waiting, peersWithoutLocalAddress, and unbindablePeers with
// and without vpn ipsec interface across address changes, and resolveCyclePair refuses
// them directly without resolving or querying routes.
// PREVENTS: an unstated or unusable peer dialing, waiting on an interface as if auto,
// or failing a reload through unbindablePeers.
func TestPlanHoldsUnstatedPeer(t *testing.T) {
	mismatchCfg, err := ipsec.ParseIPsecConfig(testIPsecLocalAddrTree("mismatch", "2001:db8::1", "192.0.2.1"))
	if err != nil {
		t.Fatalf("ParseIPsecConfig(family mismatch): %v", err)
	}
	mismatchPeer := mismatchCfg.Peers["mismatch"]
	if mismatchPeer.LocalSource().IsStated() || mismatchPeer.LocalAddress != "" {
		t.Fatalf("parsed mismatch peer LocalSource = %v (addr=%q), want unstated",
			mismatchPeer.LocalSource(), mismatchPeer.LocalAddress)
	}
	if okPeer := mismatchCfg.Peers["ok"]; !okPeer.LocalSource().IsAddr() || okPeer.LocalAddress != "192.0.2.2" {
		t.Fatalf("sibling peer ok LocalSource = %v (addr=%q), want 192.0.2.2",
			okPeer.LocalSource(), okPeer.LocalAddress)
	}

	absentPeer := ipsec.SiteToSitePeer{Name: "absent", RemoteAddress: "198.51.100.9"}
	zeroV4Peer := ipsec.SiteToSitePeer{Name: "zero-v4", LocalAddress: "0.0.0.0", RemoteAddress: "198.51.100.9"}
	zeroV6Peer := ipsec.SiteToSitePeer{Name: "zero-v6", LocalAddress: "::", RemoteAddress: "2001:db8::9"}
	pinnedPeer := ipsec.SiteToSitePeer{Name: "dc", RemoteAddress: "198.51.100.20", LocalAddress: "192.0.2.5", LocalAddressKind: network.SourceAddr}
	autoPeer := ipsec.SiteToSitePeer{Name: "auto-peer", RemoteAddress: "198.51.100.30"}
	autoPeer.SetLocalSource(network.SourceAddressAuto())

	wantHeld := []string{"absent", "mismatch", "zero-v4", "zero-v6"}

	t.Run("without interface", func(t *testing.T) {
		cfg := testIPsecConfig(absentPeer, zeroV4Peer, zeroV6Peer, mismatchPeer, pinnedPeer, autoPeer)
		plan := planPeers(cfg, "")
		if !slices.Equal(plan.held, wantHeld) {
			t.Fatalf("held = %v, want %v", plan.held, wantHeld)
		}
		if len(plan.waiting) != 0 {
			t.Fatalf("waiting = %v, want empty", plan.waiting)
		}
		for _, name := range wantHeld {
			if _, ok := plan.cfg.Peers[name]; ok {
				t.Errorf("held peer %q leaked into plan.cfg.Peers", name)
			}
			if _, ok := plan.hostOf[name]; ok {
				t.Errorf("held peer %q leaked into plan.hostOf", name)
			}
		}
		if _, ok := plan.cfg.Peers["dc"]; !ok {
			t.Errorf("pinned peer dc missing from plan.cfg.Peers")
		}
		if _, ok := plan.cfg.Peers["auto-peer"]; !ok {
			t.Errorf("auto peer missing from plan.cfg.Peers")
		}
		if got := peersWithoutLocalAddress(cfg); got != 1 {
			t.Errorf("peersWithoutLocalAddress = %d, want 1 (auto-peer only)", got)
		}
	})

	t.Run("with interface empty then addressed", func(t *testing.T) {
		cfg := testIPsecConfig(absentPeer, zeroV4Peer, zeroV6Peer, mismatchPeer, pinnedPeer)
		cfg.Interface = "pppoe0"
		if got := peersWithoutLocalAddress(cfg); got != 0 {
			t.Errorf("peersWithoutLocalAddress = %d, want 0 (held peers are not auto)", got)
		}
		if err := unbindablePeers(cfg, nil); err != nil {
			t.Errorf("unbindablePeers refused config with only pinned and held peers: %v", err)
		}

		for _, ifIP := range []string{"", "203.0.113.10"} {
			plan := planPeers(cfg, ifIP)
			if !slices.Equal(plan.held, wantHeld) {
				t.Fatalf("ifIP=%q held = %v, want %v", ifIP, plan.held, wantHeld)
			}
			if len(plan.waiting) != 0 {
				t.Fatalf("ifIP=%q waiting = %v, want empty", ifIP, plan.waiting)
			}
			for _, name := range wantHeld {
				if _, ok := plan.cfg.Peers[name]; ok {
					t.Errorf("ifIP=%q held peer %q leaked into plan.cfg.Peers", ifIP, name)
				}
			}
			if _, ok := plan.cfg.Peers["dc"]; !ok {
				t.Errorf("ifIP=%q pinned peer dc missing from plan.cfg.Peers", ifIP)
			}
		}
	})

	t.Run("resolveCyclePair refuses unstated peer directly", func(t *testing.T) {
		origResolve := resolveRemoteFn
		origRoute := routeSourceFn
		t.Cleanup(func() {
			resolveRemoteFn = origResolve
			routeSourceFn = origRoute
		})
		resolveCalls := 0
		resolveRemoteFn = func(string) (*net.UDPAddr, error) {
			resolveCalls++
			return &net.UDPAddr{IP: net.ParseIP("198.51.100.9"), Port: 500}, nil
		}
		routeCalls := 0
		routeSourceFn = func(net.IP) (net.IP, error) {
			routeCalls++
			return net.ParseIP("198.51.100.2"), nil
		}

		for _, peer := range []ipsec.SiteToSitePeer{absentPeer, zeroV4Peer, zeroV6Peer, mismatchPeer} {
			_, err := resolveCyclePair(peer.Name, peer)
			if err == nil {
				t.Fatalf("resolveCyclePair(%s) succeeded, want refusal", peer.Name)
			}
			if !strings.Contains(err.Error(), "local-address auto") {
				t.Errorf("resolveCyclePair(%s) error %q does not name local-address auto", peer.Name, err)
			}
		}
		if resolveCalls != 0 {
			t.Errorf("resolveRemoteFn called %d times for unstated peers, want 0", resolveCalls)
		}
		if routeCalls != 0 {
			t.Errorf("routeSourceFn called %d times for unstated peers, want 0", routeCalls)
		}
	})
}

// VALIDATES: A-1, A-2 -- the closed leaf registration matches
// vpn/ipsec/site-to-site/peer[hq]/local-address without dropping vpn/ipsec, and
// validateIPsecConfigTree returns nil for trees with an initiating peer missing
// local-address, holding 0.0.0.0, or holding a family mismatch.
// PREVENTS: a missing or unusable local-address on one peer tearing down vpn/ipsec,
// sibling peers, or SPD entries during startup.
func TestStartHoldsOnlyThePeerWithoutLocalAddress(t *testing.T) {
	const leafPath = "vpn/ipsec/site-to-site/peer[hq]/local-address"
	concrete, service, matched := config.MatchServiceBlock(leafPath)
	if !matched {
		t.Fatalf("MatchServiceBlock(%q) did not match the closed leaf", leafPath)
	}
	if concrete != leafPath {
		t.Fatalf("MatchServiceBlock(%q) matched %q, want the closed leaf itself (not vpn/ipsec)", leafPath, concrete)
	}
	if service != "IPsec VPN hq" {
		t.Fatalf("MatchServiceBlock(%q) service = %q, want IPsec VPN hq", leafPath, service)
	}
	if config.ServiceBlockRemoves(leafPath, "vpn/ipsec") {
		t.Fatalf("ServiceBlockRemoves(%q, vpn/ipsec) = true, want false for closed leaf", leafPath)
	}

	cases := []struct {
		name   string
		local  string
		remote string
	}{
		{name: "absent", local: "", remote: "192.0.2.1"},
		{name: "unspecified v4", local: "0.0.0.0", remote: "192.0.2.1"},
		{name: "family mismatch", local: "2001:db8::1", remote: "192.0.2.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree := testIPsecLocalAddrTree("hq", tc.local, tc.remote)
			if err := validateIPsecConfigTree(tree); err != nil {
				t.Fatalf("validateIPsecConfigTree(%s) returned error: %v", tc.name, err)
			}
		})
	}
}

// VALIDATES: checkIPsecInterfaceAddress names local-address auto for waiting peers and
// emits nothing for peers held in plan.held.
// PREVENTS: doctor telling an operator a waiting peer has no local-address, or reporting
// a held unstated peer as waiting on the interface address.
func TestInterfaceWaitTextNamesAuto(t *testing.T) {
	previous := interfaceWaitPtr.Load()
	t.Cleanup(func() { interfaceWaitPtr.Store(previous) })

	autoPeer := ipsec.SiteToSitePeer{Name: "office", RemoteAddress: "198.51.100.9"}
	autoPeer.SetLocalSource(network.SourceAddressAuto())
	heldPeer := ipsec.SiteToSitePeer{Name: "legacy", RemoteAddress: "198.51.100.10"}

	cfg := testIPsecConfig(autoPeer, heldPeer)
	cfg.Interface = "pppoe0"

	plan := planPeers(cfg, "")
	publishWaiting(cfg, plan)

	got := checkIPsecInterfaceAddress(registry.DoctorCheckContext{})
	if len(got) != 1 {
		t.Fatalf("diagnostics = %+v, want 1 (auto peer office only)", got)
	}
	if got[0].Code != codeDoctorIPsecInterfaceAddress {
		t.Fatalf("code = %q, want %q", got[0].Code, codeDoctorIPsecInterfaceAddress)
	}
	if !strings.Contains(got[0].Message, "office") {
		t.Errorf("message %q does not name waiting peer office", got[0].Message)
	}
	if !strings.Contains(got[0].Message, "local-address auto") {
		t.Errorf("message %q does not name local-address auto", got[0].Message)
	}
	if strings.Contains(got[0].Message, "legacy") {
		t.Errorf("message %q unexpectedly mentions held peer legacy", got[0].Message)
	}
	if got[0].Fix != "set vpn ipsec site-to-site peer office local-address <ipv4>" {
		t.Errorf("fix = %q, want set vpn ipsec site-to-site peer office local-address <ipv4>", got[0].Fix)
	}
}

// VALIDATES: AC-8 -- on a wildcard IKE socket (no vpn ipsec interface), runInitiator
// sends IKE_SA_INIT via SendFrom with the peer's configured local-address rather than
// falling back to the routing table's source. When the host does not hold that literal
// address, the send fails without emitting a packet, logs the peer name, local-address,
// and doctor-ipsec-send-failed, and returns an error naming the address.
// PREVENTS: an unheld literal local-address silently sending IKE_SA_INIT from the
// route's source on a wildcard production socket.
func TestRunInitiatorUsesConfiguredLocalAddressOnWildcardSocket(t *testing.T) {
	recv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen receiver: %v", err)
	}
	t.Cleanup(func() { _ = recv.Close() })
	recvAddr, ok := recv.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("unexpected receiver addr type %T", recv.LocalAddr())
	}

	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))

	tr, err := transport.NewUDPTransport("0.0.0.0:0", log)
	if err != nil {
		t.Fatalf("open wildcard transport: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })

	origResolve := resolveRemoteFn
	t.Cleanup(func() { resolveRemoteFn = origResolve })
	resolveRemoteFn = func(string) (*net.UDPAddr, error) {
		return recvAddr, nil
	}

	const unheldAddr = "198.51.100.254"
	peer := testPeer()
	peer.Name = "unheld-peer"
	peer.LocalAddress = unheldAddr
	peer.LocalAddressKind = network.SourceAddr
	peer.RemoteAddress = "127.0.0.1"

	ps := &PeerSession{peerName: peer.Name, stopCh: make(chan struct{})}
	err = ps.runInitiator(peer, testIKEGroup(), NewSATable(), tr, nil, log)
	if err == nil {
		t.Fatalf("runInitiator succeeded with unheld local-address %s on wildcard socket", unheldAddr)
	}
	if !strings.Contains(err.Error(), unheldAddr) {
		t.Errorf("runInitiator error %q does not name %s", err, unheldAddr)
	}

	logged := logBuf.String()
	for _, want := range []string{codeDoctorIPsecSendFailed, "peer=unheld-peer", "local-address=" + unheldAddr} {
		if !strings.Contains(logged, want) {
			t.Errorf("log %q missing %q", logged, want)
		}
	}

	if err := recv.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 64)
	if n, _, readErr := recv.ReadFromUDP(buf); readErr == nil {
		t.Fatalf("receiver got %d unexpected bytes from unheld local-address", n)
	}
}
