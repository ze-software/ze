//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: a route-based tunnel takes the traffic over
// Related: tunnel_hold.go -- installHolds, the producer of the hold
// Related: unmatched_xfrm_interface.go -- planXFRMInterfaceEntries and installXFRMInterfaceEntries, the producers of the exemption
// Related: tunnel_hold_integration_linux_test.go -- TestHoldLetsARoutedTunnelTakeOver, the exemption for a forwarded IPv4 packet
// Related: tunnel_hold_outside_integration_linux_test.go -- answeredTunnel, which brings the tunnel up
// Related: rfc4301_fragment_forward_integration_linux_test.go -- the host behind Ze and the outside, for each family

package engine

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// routedTraffic is one kind of packet that a route sends into an XFRM interface.
type routedTraffic struct {
	name string
	// local and remote are the selector of the policy-based tunnel that is down.
	local, remote string
	// route is the destination that goes into the interface.
	route          string
	source, target string
	// open builds the lab. It answers how to send the packet, and the capture on the outside link.
	open func(t *testing.T, lab *espPolLab) (send func() error, outside int)
}

// routedHubIPv4 is UDP of Ze itself, from an ordinary socket.
func routedHubIPv4() routedTraffic {
	return routedTraffic{
		name: "an IPv4 packet of Ze itself", local: forwardSpokeB, remote: forwardSpokeA, route: forwardSpokeA,
		source: sadSelInnerLocal, target: sadSelInnerRemote,
		open: func(t *testing.T, lab *espPolLab) (send func() error, outside int) {
			t.Helper()
			_, outside = fragmentForwardPeers(t, lab)
			conn := sadSelListen(t, sadSelInnerLocal, sadSelSourcePort)
			to := &net.UDPAddr{IP: net.ParseIP(sadSelInnerRemote), Port: sadSelPort}
			return func() error {
				_, err := conn.WriteToUDP([]byte("ze-hub-itself"), to)
				return err
			}, outside
		},
	}
}

// routedForwardedIPv6 is UDP over IPv6 of a host behind Ze.
func routedForwardedIPv6() routedTraffic {
	return routedTraffic{
		name: "a forwarded IPv6 packet", local: fragmentIPv6HostPrefix, remote: fragmentIPv6PeerPrefix, route: fragmentIPv6PeerAddress + "/128",
		source: fragmentIPv6HostAddress, target: fragmentIPv6PeerAddress,
		open: func(t *testing.T, lab *espPolLab) (send func() error, outside int) {
			t.Helper()
			sender, outside, _ := fragmentForwardIPv6Peers(t, lab)
			packet := fragmentIPv6Packet(unix.IPPROTO_UDP, fragmentIPv6UDP(sadSelPort, []byte("ze-routed-ipv6")))
			return func() error {
				fragmentIPv6Send(t, sender, packet)
				return nil
			}, outside
		},
	}
}

// routedSeen reports whether the packet socket fd saw a packet from source to target, outside
// ESP, within fragmentCaptureWait. IPv4 has the addresses at octets 12 and 16, and IPv6 at 8 and
// 24. Every other frame is read and skipped. At most 256 frames are read.
func routedSeen(t *testing.T, fd int, source, target string) bool {
	t.Helper()
	from, to := net.ParseIP(source), net.ParseIP(target)
	deadline := time.Now().Add(fragmentCaptureWait)
	buf := make([]byte, 65535)
	for range 256 {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		ready, err := unix.Poll(poll, max(1, int(remaining/time.Millisecond)))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Fatalf("wait on a capture: %v", err)
		}
		if ready == 0 {
			return false
		}
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			t.Fatalf("read a capture: %v", err)
		}
		if n < 20 {
			continue
		}
		switch buf[0] >> 4 {
		case 4:
			if from.Equal(net.IP(buf[12:16])) && to.Equal(net.IP(buf[16:20])) {
				return true
			}
		case 6:
			if n >= 40 && from.Equal(net.IP(buf[8:24])) && to.Equal(net.IP(buf[24:40])) {
				return true
			}
		}
	}
	t.Fatal("a capture read 256 frames and not the packet, so it cannot say that the packet is absent")
	return false
}

// TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown proves, with packets on a real kernel and
// through a real XFRM interface, that a route can give the traffic of a policy-based tunnel that
// is down to a route-based peer. The packet goes through that tunnel while it is up, and is
// dropped inside the interface while it is down. It never leaves in the clear. This holds for an
// IPv4 packet of Ze itself and for a forwarded IPv6 packet, under both values of `unmatched`.
//
// Method: the configuration has the policy-based peer, whose hold names the packet, and the
// route-based one. installHolds installs the hold, and planXFRMInterfaceEntries with
// installXFRMInterfaceEntries the entries of the interface. Three places are read for each
// packet: the XFRM interface, which has to get it, the counter of the outbound SA, and the
// outside link. Control: before the configuration, under `unmatched bypass` and with no route
// into the interface, the packet is seen on the outside link in the clear.
//
// readXFRMInterfaceFn answers the index and the if_id of the device of this test, because no
// interface backend is loaded here. The device has no address: only an IPv6 packet of Ze itself
// needs one. The answer of the far end is the selector of the hold and not every address, so
// that what IPv6 sends on the interface by itself does not move the counter.
//
// MUTATION: dataplane.PriorityUnmatchedXFRMInterface at PriorityUnmatched - 1 puts the exemption
// behind the hold, and no packet reaches the interface. planXFRMInterfaceEntries building the
// exemption only under `unmatched discard` keeps them out of it under `unmatched bypass`.
//
//ze:guest-root
func TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown(t *testing.T) {
	for _, traffic := range []routedTraffic{routedHubIPv4(), routedForwardedIPv6()} {
		for _, final := range []struct {
			name   string
			action dataplane.SPAction
		}{{"unmatched bypass", dataplane.SPActionBypass}, {"unmatched discard", dataplane.SPActionDiscard}} {
			t.Run(traffic.name+", "+final.name, func(t *testing.T) { runRoutedTunnel(t, &traffic, final.action) })
		}
	}
}

// runRoutedTunnel is one row of TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown.
func runRoutedTunnel(t *testing.T, traffic *routedTraffic, action dataplane.SPAction) {
	t.Helper()
	log := slogutil.DiscardLogger()
	lab := newEspPolLab(t)
	send, outside := traffic.open(t, lab)
	espPolSPD(t)
	if err := installUnmatched(dataplane.Get(), dataplane.SPActionBypass, log); err != nil {
		t.Fatalf("set the final entries to bypass for the control: %v", err)
	}
	if err := send(); err != nil {
		t.Fatalf("send the packet of the control: %v", err)
	}
	if !routedSeen(t, outside, traffic.source, traffic.target) {
		t.Fatal("with no tunnel configured the packet did not leave in the clear, so this capture cannot judge a tunnel")
	}

	if err := netlink.LinkAdd(&netlink.Xfrmi{Name: icmpForwardXFRMLink, Ifid: icmpForwardIfID}); err != nil {
		t.Fatalf("add the XFRM interface: %v", err)
	}
	espPolUp(t, icmpForwardXFRMLink)
	index := espPolLink(t, icmpForwardXFRMLink).Attrs().Index
	if err := netlink.RouteAdd(&netlink.Route{
		LinkIndex: index, Scope: netlink.SCOPE_LINK, Dst: mustCIDRNet(t, traffic.route),
	}); err != nil {
		t.Fatalf("route %s into the XFRM interface: %v", traffic.route, err)
	}
	inside := transitEgressCapture(t, index)

	cfg := holdLabConfig(t, traffic.local, traffic.remote, 2000)
	cfg.Unmatched = action
	routed := holdPeer(t, "routed", holdOtherOuter, "", "", 2000)
	routed.VTIBind = icmpForwardXFRMLink
	cfg.Peers[routed.Name] = routed
	previous := readXFRMInterfaceFn
	readXFRMInterfaceFn = func(name string) (xfrmInterfaceFacts, error) {
		return xfrmInterfaceFacts{device: name, ifIndex: index, ifID: icmpForwardIfID}, nil
	}
	t.Cleanup(func() { readXFRMInterfaceFn = previous })

	state := &ikeEngineState{log: log}
	if _, refused := state.installHolds(dataplane.Get(), cfg); len(refused) > 0 {
		t.Fatalf("the kernel refuses a hold: %v", refused)
	}
	t.Cleanup(func() { state.pruneHolds(dataplane.Get(), nil) })
	if len(state.holds) != 1 {
		t.Fatalf("the configuration has %d holds, want the one of the policy-based peer", len(state.holds))
	}
	if err := state.installXFRMInterfaceEntries(dataplane.Get(), state.planXFRMInterfaceEntries(cfg)); err != nil {
		t.Fatalf("install the entries of the XFRM interface: %v", err)
	}
	t.Cleanup(func() { state.pruneXFRMInterfaceEntries(dataplane.Get(), newXFRMInterfacePlan()) })
	if err := installUnmatched(dataplane.Get(), cfg.Unmatched, log); err != nil {
		t.Fatalf("set the final entries to %v: %v", cfg.Unmatched, err)
	}

	want := func(step string, child *ChildSA) {
		t.Helper()
		var before, carried, wantCarried uint64
		if child != nil {
			before, wantCarried = holdCarried(t, child), 1
		}
		blocked := sadSelStat(t, holdStatOutBlock)
		// A policy that drops a packet of Ze itself answers its sender with an error.
		sendErr := send()
		entered := routedSeen(t, inside, traffic.source, traffic.target)
		// An absent packet is waited for, so the counters are read after the packet.
		open := routedSeen(t, outside, traffic.source, traffic.target)
		if child != nil {
			carried = holdCarried(t, child) - before
		}
		t.Logf("%s: in the interface=%v, carried=%d, in the clear=%v, %s +%d, send error=%v",
			step, entered, carried, open, holdStatOutBlock, sadSelStat(t, holdStatOutBlock)-blocked, sendErr)
		if !entered {
			t.Errorf("%s: the packet did not reach the XFRM interface (send error: %v): an entry before it dropped the packet", step, sendErr)
		}
		if carried != wantCarried {
			t.Errorf("%s: the route-based tunnel carried %d packets, want %d", step, carried, wantCarried)
		}
		if open {
			t.Errorf("%s: the packet left in the clear", step)
		}
	}
	want("the route-based tunnel is not up yet", nil)
	_, child := answeredTunnel(t, &routed, icmpForwardIfID, traffic.local, traffic.remote)
	want("the route-based tunnel is up", child)
	removeChildSA(child, dataplane.Get(), log)
	want("the route-based tunnel is down again", nil)
}
