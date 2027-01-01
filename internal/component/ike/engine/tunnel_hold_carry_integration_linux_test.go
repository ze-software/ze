//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: what still passes while a tunnel is down
// Related: tunnel_hold.go -- installHolds and pruneHolds, the producers of the holds
// Related: tunnel_hold_integration_linux_test.go -- the packets that a hold drops
// Related: hub_selector_pairs_integration_linux_test.go -- hubSpoke, the second tunnel
// Related: rfc4301_transit_delivery_integration_linux_test.go -- transitDeliveryPacket and transitDeliveryArrived, the packet and its arrival
// Related: rfc4301_forward_icmp_integration_linux_test.go -- icmpForwardChild, the tunnel that brings the packet, and the forged ICMP error

package engine

import (
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// holdOtherOuter is the far end of the second tunnel. Nothing answers there: what the
// tunnel carries is read from the packet counter of its own outbound SA.
const holdOtherOuter = "192.0.2.3"

// holdWay is what became of a packet that one tunnel brought.
type holdWay uint8

const (
	holdWayUnspecified holdWay = iota
	holdWayDropped
	holdWayDelivered
	holdWayOtherTunnel
)

func (w holdWay) String() string {
	switch w {
	case holdWayUnspecified:
		return "unspecified"
	case holdWayDropped:
		return "dropped"
	case holdWayDelivered:
		return "delivered in the clear"
	case holdWayOtherTunnel:
		return "sent into the other tunnel"
	}
	return "unknown"
}

// holdLab is the netns lab with one tunnel up at policy-priority 2000. That tunnel brings
// UDP from 10.1.0.5 to the protected host 10.2.0.2, and its delivery entry would pass it.
type holdLab struct {
	capture int
	sender  *espPolSender
	state   *ikeEngineState
	id      uint16
}

// newHoldLab builds the lab under `unmatched discard`. id is the first IPv4 identification
// that the packets of the test carry.
func newHoldLab(t *testing.T, id uint16) *holdLab {
	t.Helper()
	lab := newEspPolLab(t)
	capture := icmpForwardHostCapture(t, lab)
	espPolSPD(t)
	sender := newEspPolSender(t, lab, icmpForwardChild(t, 0, true))
	lab.enter(t, lab.ze)
	return &holdLab{capture: capture, sender: sender, state: &ikeEngineState{log: slogutil.DiscardLogger()}, id: id}
}

// hold installs the holds of cfg, and fails the test when the kernel refuses one.
func (l *holdLab) hold(t *testing.T, step string, cfg *ipsec.IPsecConfig) {
	t.Helper()
	if _, refused := l.state.installHolds(dataplane.Get(), cfg); len(refused) > 0 {
		t.Fatalf("%s: the kernel refuses a hold: %v", step, refused)
	}
}

// holdCarried answers how many packets the outbound SA of child encrypted.
func holdCarried(t *testing.T, child *ChildSA) uint64 {
	t.Helper()
	state, err := netlink.XfrmStateGet(&netlink.XfrmState{
		Dst: child.RemoteAddr, Spi: int(child.OutboundSPI), Proto: netlink.XFRM_PROTO_ESP,
	})
	if err != nil {
		t.Fatalf("read the outbound SA %#x of %s: %v", child.OutboundSPI, child.Owner, err)
	}
	return state.Statistics.Packets
}

// want sends one packet through the tunnel that is up, and requires that it goes way and no
// other. other is the second tunnel, and nil while that is down.
func (l *holdLab) want(t *testing.T, step string, other *ChildSA, way holdWay) {
	t.Helper()
	l.id++
	var before, carried, wantCarried uint64
	if other != nil {
		before = holdCarried(t, other)
	}
	if way == holdWayOtherTunnel {
		wantCarried = 1
	}
	blockedBefore := sadSelStat(t, holdStatOutBlock)
	mismatchBefore := sadSelStat(t, transitDeliveryStatTmplMismatch)
	l.sender.sendEncap(t, transitDeliveryPacket(l.id))
	// An absent packet is waited for, so every counter below is read after the packet.
	arrived := transitDeliveryArrived(t, l.capture, l.id)
	if other != nil {
		carried = holdCarried(t, other) - before
	}
	blocked := sadSelStat(t, holdStatOutBlock) - blockedBefore
	mismatch := sadSelStat(t, transitDeliveryStatTmplMismatch) - mismatchBefore
	t.Logf("%s: arrived=%v, packets in the other tunnel=%d, %s +%d, %s +%d",
		step, arrived, carried, holdStatOutBlock, blocked, transitDeliveryStatTmplMismatch, mismatch)
	if arrived != (way == holdWayDelivered) {
		t.Errorf("%s: the packet reached the host in the clear: %v, want it %s", step, arrived, way)
	}
	if carried != wantCarried {
		t.Errorf("%s: the other tunnel carried %d packets, want %d: the packet has to be %s (%s +%d, %s +%d)",
			step, carried, wantCarried, way, holdStatOutBlock, blocked, transitDeliveryStatTmplMismatch, mismatch)
	}
	// The catch-all drops the neighbor discovery of the links too, so it can rise by more.
	if way == holdWayDropped && blocked < 1 {
		t.Errorf("%s: %s did not rise: something else dropped the packet", step, holdStatOutBlock)
	}
}

// TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown proves, with packets on a real
// kernel, that what one tunnel brings for the network of a second tunnel that is down goes
// into a third tunnel that also covers that network, and is dropped once the third is down.
//
// Method: the lab of newHoldLab. The tunnel that is down names 10.1.0.0/16 to 10.2.0.0/16 at
// 2000. The backup is a Child SA of the production creator at 3000, once with a half of that
// network and once with exactly its selector. With one selector the kernel holds one policy,
// so there the backup has to take the place of the hold and give it back. Each step reads the
// ingress of the host and the packet counter of the backup's outbound SA.
//
// MUTATION: dataplane.PriorityTunnelDelivery at 2001, its earlier rank, puts the delivery
// entry before the backup, and the packet reaches the host in the clear in every step.
//
//ze:guest-root
func TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown(t *testing.T) {
	lab := newHoldLab(t, 0x7e00)
	log := slogutil.DiscardLogger()
	for _, remote := range []string{"10.2.0.0/17", "10.2.0.0/16"} {
		backup := hubSpoke{name: "backup", outer: holdOtherOuter, local: "10.1.0.0/16", remote: remote, priority: 3000}
		cfg := holdLabConfig(t, "10.1.0.0/16", "10.2.0.0/16", 2000)
		cfg.Peers[backup.name] = holdPeer(t, backup.name, backup.outer, backup.local, backup.remote, backup.priority)
		step := "a backup for " + remote
		lab.hold(t, step, cfg)
		lab.want(t, step+", not up yet", nil, holdWayDropped)
		_, child := backup.up(t, step, newInnerSelectorRegistry(), log)
		lab.want(t, step+", up", child, holdWayOtherTunnel)
		removeChildSA(child, dataplane.Get(), log)
		lab.want(t, step+", down again", nil, holdWayDropped)
		lab.state.pruneHolds(dataplane.Get(), nil)
	}
}

// TestHeadOfficeTakesWhatASpokeSendsToTheLAN proves, with packets on a real kernel, that what
// a spoke sends to the LAN of the hub goes to a head office whose remote side covers that LAN,
// or is dropped while the head office is down, and that the `bypass` which the commit names
// delivers it in both states.
//
// Method: the lab of newHoldLab, where the tunnel that is up is the spoke and 10.2.0.0/24 the
// LAN. The head office has 0.0.0.0/0 to 10.0.0.0/8 at 3000, behind the spoke. The entry is the
// one of coveredLocalWarnings: direction out, from the spoke to the LAN, with an order before
// both.
//
// MUTATION: dataplane.PriorityTunnelDelivery at 2001, its earlier rank, delivers the packet
// with no `bypass`. Leaving the `bypass` out fails the two last steps.
//
//ze:guest-root
func TestHeadOfficeTakesWhatASpokeSendsToTheLAN(t *testing.T) {
	lab := newHoldLab(t, 0x7e40)
	log := slogutil.DiscardLogger()
	office := hubSpoke{name: "head-office", outer: holdOtherOuter, local: "0.0.0.0/0", remote: "10.0.0.0/8", priority: 3000}
	lab.hold(t, office.name, &ipsec.IPsecConfig{Peers: map[string]ipsec.SiteToSitePeer{
		office.name: holdPeer(t, office.name, office.outer, office.local, office.remote, office.priority),
	}})
	t.Cleanup(func() { lab.state.pruneHolds(dataplane.Get(), nil) })
	lab.want(t, "the head office is down", nil, holdWayDropped)
	_, child := office.up(t, office.name, newInnerSelectorRegistry(), log)
	lab.want(t, "the head office is up", child, holdWayOtherTunnel)

	const spokeToLAN = "spoke-to-lan"
	entries := map[string]ipsec.SPDPolicy{spokeToLAN: {
		Name: spokeToLAN, Action: dataplane.SPActionBypass, Order: 1500, Direction: ipsec.SPDDirOut,
		LocalPrefix: mustCIDRNet(t, "10.1.0.0/24"), LocalPort: ipsec.AnyPort(),
		RemotePrefix: mustCIDRNet(t, "10.2.0.0/24"), RemotePort: ipsec.AnyPort(),
	}}
	if err := reconcileForTest(dataplane.Get(), nil, entries, log); err != nil {
		t.Fatalf("install the bypass that the commit names: %v", err)
	}
	t.Cleanup(func() { removeSPDPolicies(dataplane.Get(), entries, log) })
	lab.want(t, "the head office is up, with the bypass", child, holdWayDelivered)
	removeChildSA(child, dataplane.Get(), log)
	lab.want(t, "the head office is down, with the bypass", nil, holdWayDelivered)
}

// TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother proves, with packets on a real kernel, what
// happens to an ICMP error that one tunnel brings when its own addresses are in the hold of a
// tunnel that is down: it never leaves in the clear. It goes into the tunnel that carries the
// return traffic of the packet it quotes, and is dropped when there is none.
//
// RFC 4301 Section 6.2: "If no SA exists that would carry the outbound ICMP message in
// question, and if no SPD entry would allow carriage of this outbound ICMP error message, then
// an IPsec implementation MUST map the message to the SA that would carry the return traffic
// associated with the packet that triggered the ICMP error message." A hold allows nothing, so
// it stops no such mapping.
//
// Method: the lab of newHoldLab. A router 10.9.9.9 answers, through the tunnel that is up, a
// datagram of 10.2.0.2 with an ICMP error. An operator `bypass` with `direction in` lets it
// pass, and its gate stands behind the holds.
//
//  1. With no hold the error reaches the host, so the lab lets it pass.
//  2. With the hold 10.9.0.0/16 to 10.2.0.0/16 it does not, and a UDP control after it does.
//  3. With a third tunnel up, which carries 10.1.0.0/24 to 10.2.0.0/24, the error goes into that one.
//
// TestRFC4301ForwardedICMPErrorUnderOperatorDiscardMapsToReturnSA proves the mapping past a
// `discard` of the operator.
//
// MUTATION: dataplane.PriorityTunnelHold at PriorityUnmatched - 1 puts the hold behind the
// gate, and the error reaches the host in step 2. ICMPErrorReturn left out of childPairPolicy
// leaves the counter of step 3 at rest.
//
//ze:guest-root
func TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother(t *testing.T) {
	lab := newHoldLab(t, 0x7e80)
	log := slogutil.DiscardLogger()
	entries := map[string]ipsec.SPDPolicy{icmpForwardDecision: {
		Name: icmpForwardDecision, Action: dataplane.SPActionBypass, Order: 900, Direction: ipsec.SPDDirIn,
		LocalPrefix: mustCIDRNet(t, "10.2.0.0/24"), LocalPort: ipsec.AnyPort(),
		RemotePrefix: mustCIDRNet(t, icmpForwardForged+"/32"), RemotePort: ipsec.AnyPort(),
	}}
	if err := reconcileForTest(dataplane.Get(), nil, entries, log); err != nil {
		t.Fatalf("install the operator entry that lets the error pass: %v", err)
	}
	t.Cleanup(func() { removeSPDPolicies(dataplane.Get(), entries, log) })

	passed := icmpForwardPacket(sadSelInnerRemote, 0x7e81)
	lab.sender.sendEncap(t, passed)
	lab.sender.sendEncap(t, icmpForwardControl(0x7e82))
	if !icmpForwardObserve(t, lab.capture, passed, 0x7e82, true) {
		t.Fatal("with no hold the ICMP error did not reach the host, so this lab cannot judge a hold")
	}

	lab.hold(t, "the tunnel that is down", holdLabConfig(t, "10.9.0.0/16", "10.2.0.0/16", 2000))
	t.Cleanup(func() { lab.state.pruneHolds(dataplane.Get(), nil) })
	held := icmpForwardPacket(sadSelInnerRemote, 0x7e83)
	blocked := sadSelStat(t, holdStatOutBlock)
	lab.sender.sendEncap(t, held)
	lab.sender.sendEncap(t, icmpForwardControl(0x7e84))
	if icmpForwardObserve(t, lab.capture, held, 0x7e84, false) {
		t.Error("the ICMP error reached the host in the clear past the hold that names its addresses")
	}
	if sadSelStat(t, holdStatOutBlock) == blocked {
		t.Errorf("%s did not rise: something else dropped the ICMP error", holdStatOutBlock)
	}

	back := hubSpoke{name: "return", outer: holdOtherOuter, local: "10.1.0.0/24", remote: "10.2.0.0/24", priority: 3000}
	_, child := back.up(t, "the tunnel of the return traffic", newInnerSelectorRegistry(), log)
	t.Cleanup(func() { removeChildSA(child, dataplane.Get(), log) })
	carried := holdCarried(t, child)
	lab.sender.sendEncap(t, icmpForwardPacket(sadSelInnerRemote, 0x7e85))
	awaitForwardKernelCounter(t, "packets in the tunnel of the return traffic", carried+1,
		func(t *testing.T) uint64 { return holdCarried(t, child) })
}
