//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: a narrowed tunnel, a rekey and an unnamed tunnel
// Related: tunnel_hold.go -- installHolds, the producer of the holds
// Related: ts_narrow.go -- recordInitiatorSelectors, which adopts what the far end answered
// Related: tunnel_hold_route_based_integration_linux_test.go -- answeredTunnel, for a tunnel of a route
// Related: tunnel_hold_carry_integration_linux_test.go -- holdWay and holdCarried, what became of a packet
// Related: hub_selector_pairs_integration_linux_test.go -- hubRekey, the rekey that Ze starts
// Related: forward_template_probe_integration_linux_test.go -- forwardFirst, the tunnel that brings packets
// Related: rfc4301_fragment_forward_integration_linux_test.go -- fragmentForwardPeers, the host behind Ze and the outside

package engine

import (
	"encoding/binary"
	"errors"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// outsideBringer is the network of the spoke whose tunnel is up and brings packets, and
	// outsideBringerHost a host there.
	outsideBringer     = "10.3.0.0/16"
	outsideBringerHost = "10.3.0.5"

	// outsideLowerHalf is the half of forwardSpokeA that the far end agreed to. It holds
	// sadSelInnerRemote, and outsideUpperHost is in the other half.
	outsideLowerHalf = "10.1.0.0/17"
	outsideUpperHost = "10.1.200.5"

	// outsideFloodMax bounds the packets of one flood, and outsideFloodSome is how many have to
	// pass before and after the step that the flood covers.
	outsideFloodMax  = 40000
	outsideFloodSome = 50
	// outsideFloodBuffer holds every frame of a flood, so the capture loses none.
	outsideFloodBuffer = 64 << 20
	// outsideQuiet is how long the outside link is silent once every packet of a flood left.
	outsideQuiet = 500 * time.Millisecond
)

// outsidePacket is one UDP packet for the network of spoke-a. sealed says that the tunnel
// that is up brings it. Otherwise the host behind Ze sends it.
type outsidePacket struct {
	name           string
	source, target string
	sealed         bool
}

var (
	outsideBroughtLower = outsidePacket{"brought by another tunnel, for the lower half", outsideBringerHost, sadSelInnerRemote, true}
	outsideBroughtUpper = outsidePacket{"brought by another tunnel, for the upper half", outsideBringerHost, outsideUpperHost, true}
	outsideBehindLower  = outsidePacket{"of a host behind Ze, for the lower half", fragmentHostAddress, sadSelInnerRemote, false}
	outsideBehindUpper  = outsidePacket{"of a host behind Ze, for the upper half", fragmentHostAddress, outsideUpperHost, false}
)

// outsideLab is the netns lab seen from the outside link of Ze. One tunnel is up and brings
// packets from outsideBringer. A host behind Ze sends too. What leaves in the clear for
// spoke-a takes the default route of Ze, and outside captures it there. Its methods MUST run
// on the locked thread of the lab, in the namespace of Ze.
type outsideLab struct {
	brought *espPolSender
	behind  *ipv4.RawConn
	outside int
	state   *ikeEngineState
	id      uint16
}

// newOutsideLab builds the lab. rank is the policy-priority of the tunnel that brings
// packets, and id the first IPv4 identification of the test.
func newOutsideLab(t *testing.T, rank uint32, id uint16) *outsideLab {
	t.Helper()
	lab := newEspPolLab(t)
	behind, outside := fragmentForwardPeers(t, lab)
	espPolSPD(t)
	brought := newEspPolSender(t, lab, forwardFirst(t, forwardHubSide, outsideBringer, rank))

	// Nobody answers at the far end of the second tunnel. A neighbor entry puts its ESP on the
	// link all the same, where the capture reads it.
	lab.enter(t, lab.peer)
	mac := espPolLink(t, espPolPeerLink).Attrs().HardwareAddr
	lab.enter(t, lab.ze)
	if err := netlink.NeighAdd(&netlink.Neigh{
		LinkIndex: espPolLink(t, espPolZeLink).Attrs().Index, Family: unix.AF_INET,
		State: netlink.NUD_PERMANENT, IP: net.ParseIP(holdOtherOuter), HardwareAddr: mac,
	}); err != nil {
		t.Fatalf("give Ze a neighbor entry for the far end of the second tunnel: %v", err)
	}
	return &outsideLab{
		brought: brought, behind: behind, outside: outside,
		state: &ikeEngineState{log: slogutil.DiscardLogger()}, id: id,
	}
}

// unmatched sets `vpn ipsec unmatched` with the producer that an apply calls.
func (l *outsideLab) unmatched(t *testing.T, action dataplane.SPAction) {
	t.Helper()
	if err := installUnmatched(dataplane.Get(), action, slogutil.DiscardLogger()); err != nil {
		t.Fatalf("set the final entries to %v: %v", action, err)
	}
}

// configure installs the holds of a configuration with the one peer, until the test ends.
func (l *outsideLab) configure(t *testing.T, peer *ipsec.SiteToSitePeer) {
	t.Helper()
	cfg := &ipsec.IPsecConfig{Peers: map[string]ipsec.SiteToSitePeer{peer.Name: *peer}}
	if _, refused := l.state.installHolds(dataplane.Get(), cfg); len(refused) > 0 {
		t.Fatalf("the kernel refuses a hold of %s: %v", peer.Name, refused)
	}
	t.Cleanup(func() { l.state.pruneHolds(dataplane.Get(), nil) })
}

// answeredTunnel brings the tunnel of peer up at if_id ifID, as an IKE_AUTH exchange does that
// Ze started and whose responder answered local to remote. Ze proposes what the configuration
// of peer says, and installs what recordInitiatorSelectors made of the answer.
func answeredTunnel(t *testing.T, peer *ipsec.SiteToSitePeer, ifID uint32, local, remote string) (*SA, *ChildSA) {
	t.Helper()
	sa := testSA()
	sa.PeerName, sa.PeerCfg, sa.IsInitiator = peer.Name, *peer, true
	sa.innerSelectors = newInnerSelectorRegistry()
	if _, _, err := proposeChildTSPayloadsChecked(sa); err != nil {
		t.Fatalf("propose the selectors of %s: %v", peer.Name, err)
	}
	if err := recordInitiatorSelectors(sa,
		tsPayload(t, wire.PayloadTypeTSi, local), tsPayload(t, wire.PayloadTypeTSr, remote), nil); err != nil {
		t.Fatalf("adopt the answer of %s, %s to %s: %v", peer.Name, local, remote, err)
	}
	child, err := createFirstChildSA(sa, testESPGroup(), espPolZeOuter, peer.RemoteAddress, ifID, dataplane.Get(), slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("the tunnel of %s does not come up: %v", peer.Name, err)
	}
	t.Cleanup(child.Clear)
	if !child.ESPInstalled {
		t.Fatalf("the Child SA of %s was not installed into XFRM", peer.Name)
	}
	return sa, child
}

// bytes is the packet as it is on the wire, without the tunnel.
func (p *outsidePacket) bytes(id uint16) []byte {
	return transitEntryPacket(p.source, p.target, sadSelPort, id)
}

// want sends one packet for spoke-a, and requires that it goes way and no other. other is the
// tunnel of spoke-a, and nil while that is down.
func (l *outsideLab) want(t *testing.T, step string, p *outsidePacket, other *ChildSA, way holdWay) {
	t.Helper()
	l.id++
	refusals := func() int {
		return sadSelStat(t, holdStatOutBlock) + sadSelStat(t, inStepStatPolBlock) + sadSelStat(t, sadSelStatNoPols)
	}
	var before, carried, wantCarried uint64
	if other != nil {
		before = holdCarried(t, other)
	}
	if way == holdWayOtherTunnel {
		wantCarried = 1
	}
	refusedBefore := refusals()
	if p.sealed {
		l.brought.sendEncap(t, p.bytes(l.id))
	} else {
		fragmentSend(t, l.behind, p.bytes(l.id))
	}
	// An absent packet is waited for, so the counters below are read after the packet.
	open := transitEntryArrived(t, l.outside, p.source, p.target, l.id)
	if other != nil {
		carried = holdCarried(t, other) - before
	}
	refused := refusals() - refusedBefore
	t.Logf("%s, a packet %s: in the clear=%v, carried=%d, refused by a policy=%d, %s=%d",
		step, p.name, open, carried, refused, transitDeliveryStatTmplMismatch, sadSelStat(t, transitDeliveryStatTmplMismatch))
	if open != (way == holdWayDelivered) {
		t.Errorf("%s, a packet %s: it left in the clear: %v, want it %s", step, p.name, open, way)
	}
	if carried != wantCarried {
		t.Errorf("%s, a packet %s: the tunnel carried %d packets, want %d: it has to be %s", step, p.name, carried, wantCarried, way)
	}
	if way == holdWayDropped && refused < 1 {
		t.Errorf("%s, a packet %s: no policy refused it, so something else dropped it", step, p.name)
	}
}

// outsideFlood sends packets until the test ends it, while the test changes a tunnel.
type outsideFlood struct {
	sent atomic.Int64
	once sync.Once
	stop chan struct{}
	done chan struct{}
	// err is read only after done is closed.
	err error
}

// flood sends the packets in turn, without a pause. The sockets belong to the namespaces
// they were opened in, so the sender needs no locked thread. Until end, the test MUST NOT send
// through the lab.
func (l *outsideLab) flood(t *testing.T, packets ...*outsidePacket) *outsideFlood {
	t.Helper()
	l.drain(t)
	l.id++
	to := &net.UDPAddr{IP: net.ParseIP(espPolZeOuter), Port: transport.NATTPort}
	sends := make([]func() error, 0, len(packets))
	for _, p := range packets {
		raw := p.bytes(l.id)
		if p.sealed {
			sends = append(sends, func() error {
				_, err := l.brought.encap.WriteToUDP(l.brought.seal(sadSelProtoIPv4, raw), to)
				return err
			})
			continue
		}
		header, err := ipv4.ParseHeader(raw)
		if err != nil {
			t.Fatalf("read the header of a packet %s: %v", p.name, err)
		}
		sends = append(sends, func() error { return l.behind.WriteTo(header, raw[header.Len:], nil) })
	}
	f := &outsideFlood{stop: make(chan struct{}), done: make(chan struct{})}
	t.Cleanup(f.halt)
	go f.run(sends)
	return f
}

func (f *outsideFlood) run(sends []func() error) {
	defer close(f.done)
	for i := range outsideFloodMax {
		select {
		case <-f.stop:
			return
		default: // The test has not ended the flood.
		}
		if err := sends[i%len(sends)](); err != nil {
			f.err = err
			return
		}
		f.sent.Add(1)
	}
	f.err = errors.New("every packet was sent before the test ended the flood")
}

// halt ends the sender and waits for it. A second call does nothing.
func (f *outsideFlood) halt() {
	f.once.Do(func() { close(f.stop) })
	<-f.done
}

// pass waits until outsideFloodSome further packets were sent.
func (f *outsideFlood) pass(t *testing.T, step string) {
	t.Helper()
	target := f.sent.Load() + outsideFloodSome
	deadline := time.Now().Add(fragmentCaptureWait)
	for f.sent.Load() < target {
		if !time.Now().Before(deadline) {
			t.Fatalf("%s: the flood sent %d packets and stands still", step, f.sent.Load())
		}
		// sleep(poll-interval): the loop returns when the count of sent packets reached its target.
		time.Sleep(time.Millisecond)
	}
}

// end stops the flood and answers how many packets it sent.
func (f *outsideFlood) end(t *testing.T, step string) int64 {
	t.Helper()
	f.halt()
	if f.err != nil {
		t.Fatalf("%s: the flood ended early after %d packets: %v", step, f.sent.Load(), f.err)
	}
	return f.sent.Load()
}

// drain reads the outside link until it is silent for outsideQuiet. It answers how many
// packets for spoke-a passed in the clear, and the ESP packets by their SPI. It fails the test
// when the capture lost a frame, because a lost frame can be a clear one.
func (l *outsideLab) drain(t *testing.T) (open int, sealed map[uint32]int) {
	t.Helper()
	spokeA := mustCIDRNet(t, forwardSpokeA)
	sealed = make(map[uint32]int)
	buf := make([]byte, 65535)
	// A flood has one frame for each packet, and the doubled bound leaves room for earlier ones.
	for range 2 * outsideFloodMax {
		poll := []unix.PollFd{{Fd: int32(l.outside), Events: unix.POLLIN}}
		ready, err := unix.Poll(poll, int(outsideQuiet/time.Millisecond))
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Fatalf("wait on the outside link: %v", err)
		}
		if ready == 0 {
			stats, err := unix.GetsockoptTpacketStats(l.outside, unix.SOL_PACKET, unix.PACKET_STATISTICS)
			if err != nil {
				t.Fatalf("ask the capture whether it lost frames: %v", err)
			}
			if stats.Drops != 0 {
				t.Fatalf("the capture of the outside link lost %d frames, so it proves nothing", stats.Drops)
			}
			return open, sealed
		}
		n, _, err := unix.Recvfrom(l.outside, buf, 0)
		if err != nil {
			t.Fatalf("read the outside link: %v", err)
		}
		header, err := ipv4.ParseHeader(buf[:n])
		if err != nil {
			t.Fatalf("parse a frame of the outside link: %v", err)
		}
		switch {
		case spokeA.Contains(header.Dst):
			open++
		case header.Protocol == protoESP && n >= header.Len+4:
			sealed[binary.BigEndian.Uint32(buf[header.Len:header.Len+4])]++
		}
	}
	t.Fatalf("the outside link was not silent after %d frames", 2*outsideFloodMax)
	return open, sealed
}

// TestTunnelThatTheFarEndNarrowed proves, with packets on a real kernel, what happens to the
// traffic of a tunnel whose far end agreed to a part of the configured network alone. What
// the Child SA covers goes through it. The rest is dropped and never leaves in the clear. This
// holds for a packet that another tunnel brings and for one of a host behind Ze, under both
// values of `unmatched`.
//
// Method: the configuration has 10.0.0.0/8 to 10.1.0.0/16, and the answer is 10.1.0.0/17,
// adopted by recordInitiatorSelectors. Each packet is looked for on the outside link, and in the
// counter of the outbound SA. Control: before the peer is configured, under `unmatched bypass`,
// the same four packets are seen there in the clear. Under `unmatched discard` the final entry
// would also drop the packet of the host behind Ze, so the row that the hold alone decides for
// that host is the one under `unmatched bypass`.
//
// MUTATION: tunnelHolds answering nil lets both packets for the upper half out in the clear.
// dataplane.PriorityTunnelHold at PriorityUnmatched - 1 lets out the one that the other tunnel
// brings. recordInitiatorSelectorsIn recording the proposal in the place of the answer sends the
// upper half into the tunnel.
//
//ze:guest-root
func TestTunnelThatTheFarEndNarrowed(t *testing.T) {
	lab := newOutsideLab(t, 2000, 0x5a00)
	lab.unmatched(t, dataplane.SPActionBypass)
	lower := []*outsidePacket{&outsideBroughtLower, &outsideBehindLower}
	upper := []*outsidePacket{&outsideBroughtUpper, &outsideBehindUpper}
	for _, p := range slices.Concat(lower, upper) {
		lab.want(t, "no peer names the packet", p, nil, holdWayDelivered)
	}

	peer := holdPeer(t, "spoke-a", holdOtherOuter, forwardHubSide, forwardSpokeA, 2000)
	lab.configure(t, &peer)
	_, child := answeredTunnel(t, &peer, 0, forwardHubSide, outsideLowerHalf)
	for _, final := range []struct {
		name   string
		action dataplane.SPAction
	}{{"unmatched bypass", dataplane.SPActionBypass}, {"unmatched discard", dataplane.SPActionDiscard}} {
		lab.unmatched(t, final.action)
		for _, p := range lower {
			lab.want(t, final.name, p, child, holdWayOtherTunnel)
		}
		for _, p := range upper {
			lab.want(t, final.name, p, child, holdWayDropped)
		}
	}
	removeChildSA(child, dataplane.Get(), slogutil.DiscardLogger())
}

// TestRekeyLetsNoPacketOutInTheClear proves, with a stream of packets on a real kernel, that
// while the Child SA of a tunnel is replaced no packet of the tunnel leaves in the clear, and
// that the replacement carries them and nothing more than the retired one.
//
// Method: `unmatched bypass`, where everything that neither a tunnel nor a hold takes leaves.
// A goroutine sends packets that another tunnel brings and packets of a host behind Ze, before,
// during and after a rekey that Ze starts (applyChildRekeyResponse, then the removal of the
// retired pair). The outside link is read for clear packets and for ESP of each SPI. The tunnel
// has once the configured selector, where the tunnel entry stands in the place of the hold, and
// once the half of it that the far end agreed to. Control: the same stream before the peer is
// configured is counted on the outside link in the clear. A packet can be lost at the change, and
// the test logs how many were. It does not run a rekey that the far end starts.
//
// MUTATION: policiesNotIn ignoring what it has to keep takes the entries of the replacement out with
// those of the retired pair, and the packets after the rekey are dropped and not carried. With
// tunnelHolds answering nil as well, the stream leaves in the clear from there on.
//
//ze:guest-root
func TestRekeyLetsNoPacketOutInTheClear(t *testing.T) {
	lab := newOutsideLab(t, 2000, 0x5b00)
	lab.unmatched(t, dataplane.SPActionBypass)
	if err := unix.SetsockoptInt(lab.outside, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, outsideFloodBuffer); err != nil {
		t.Fatalf("make the buffer of the capture large enough for the stream: %v", err)
	}
	stream := []*outsidePacket{&outsideBroughtLower, &outsideBehindLower}

	const control = "no peer names the packets"
	flood := lab.flood(t, stream...)
	flood.pass(t, control)
	sent := flood.end(t, control)
	if open, _ := lab.drain(t); 2*int64(open) < sent {
		t.Fatalf("%s: %d of %d packets were seen in the clear, want most of them, so this capture cannot judge a rekey", control, open, sent)
	}

	log := slogutil.DiscardLogger()
	peer := holdPeer(t, "spoke-a", holdOtherOuter, forwardHubSide, forwardSpokeA, 2000)
	lab.configure(t, &peer)
	for _, tc := range []struct {
		answered   string
		inboundSPI uint32
		upper      holdWay
	}{
		{outsideLowerHalf, 0x5b5b0001, holdWayDropped},
		{forwardSpokeA, 0x5b5b0002, holdWayOtherTunnel},
	} {
		step := "a tunnel to " + tc.answered
		sa, old := answeredTunnel(t, &peer, 0, forwardHubSide, tc.answered)
		oldSPI := old.OutboundSPI
		flood := lab.flood(t, stream...)
		flood.pass(t, step+", before the rekey")
		before := flood.sent.Load()
		replacement := hubRekey(t, step, sa, old, tc.inboundSPI, log)
		during := flood.sent.Load() - before
		flood.pass(t, step+", after the rekey")
		sent := flood.end(t, step)
		open, sealed := lab.drain(t)

		t.Logf("%s: %d packets sent, %d of them during the rekey, %d in the clear, %d in the retired SA, %d in the new one",
			step, sent, during, open, sealed[oldSPI], sealed[replacement.OutboundSPI])
		if during < 1 {
			t.Errorf("%s: no packet was sent during the rekey, so this run does not judge it", step)
		}
		if open != 0 {
			t.Errorf("%s: %d of %d packets left in the clear", step, open, sent)
		}
		if sealed[oldSPI] < 1 {
			t.Errorf("%s: the retired SA carried no packet", step)
		}
		if sealed[replacement.OutboundSPI] < 1 {
			t.Errorf("%s: the new SA carried no packet", step)
		}

		after := step + ", after the rekey"
		for _, p := range stream {
			lab.want(t, after, p, replacement, holdWayOtherTunnel)
		}
		for _, p := range []*outsidePacket{&outsideBroughtUpper, &outsideBehindUpper} {
			lab.want(t, after, p, replacement, tc.upper)
		}
		removeChildSA(replacement, dataplane.Get(), log)
		for _, p := range stream {
			lab.want(t, step+", down again", p, nil, holdWayDropped)
		}
	}
}

// TestUnnamedTunnelThatIsUp proves, with packets on a real kernel, that the traffic of a peer
// with no traffic-selector goes through its tunnel while that is up, although such a peer has no
// hold, and also when the tunnel that brings the packet has the lower policy-priority.
//
// Method: the unnamed peer is at 2000, and the tunnel that brings packets at 2000 and at 1000.
// Ze proposes every address, and the far end answers with its own network, or with every address.
// Each packet is looked for on the outside link, and in the counter of the outbound SA, under both
// values of `unmatched`. Control: before the peer is configured, under `unmatched bypass`, the
// same packets are seen there in the clear. What happens while the tunnel is down is not asked
// here: its traffic can leave then, and the commit says so.
//
// In the row with every address the host behind Ze is not asked: the inbound entry of that
// tunnel in FWD names its packet too, and drops it. That is a defect, seen on kernel 7.4 on
// 2027-01-02, and plan/release/fixes/spec-ipsec-tunnel-for-every-address-drops-the-lan.md owns it.
//
// MUTATION: dataplane.PriorityTunnelDelivery at 1001, one behind the tunnel that brings the
// packet at 1000, hands it on in the clear. childPolicies leaving the OUT entry out does so for
// the packet of the host as well.
//
//ze:guest-root
func TestUnnamedTunnelThatIsUp(t *testing.T) {
	both := []*outsidePacket{&outsideBroughtLower, &outsideBehindLower}
	for _, tc := range []struct {
		name          string
		bringer       uint32
		local, remote string
		packets       []*outsidePacket
	}{
		{"both at 2000", 2000, forwardHubSide, forwardSpokeA, both},
		{"the other one at 1000", 1000, forwardHubSide, forwardSpokeA, both},
		{"the other one at 1000, every address", 1000, forwardAnyNet, forwardAnyNet, both[:1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newOutsideLab(t, tc.bringer, 0x5c00)
			lab.unmatched(t, dataplane.SPActionBypass)
			for _, p := range tc.packets {
				lab.want(t, "the peer is not configured", p, nil, holdWayDelivered)
			}

			peer := holdPeer(t, "unnamed", holdOtherOuter, "", "", 2000)
			lab.configure(t, &peer)
			if held := len(lab.state.holds); held != 0 {
				t.Errorf("the unnamed peer has %d holds, want none", held)
			}
			_, child := answeredTunnel(t, &peer, 0, tc.local, tc.remote)
			for _, p := range tc.packets {
				lab.want(t, "unmatched bypass", p, child, holdWayOtherTunnel)
			}
			lab.unmatched(t, dataplane.SPActionDiscard)
			for _, p := range tc.packets {
				lab.want(t, "unmatched discard", p, child, holdWayOtherTunnel)
			}
			removeChildSA(child, dataplane.Get(), slogutil.DiscardLogger())
		})
	}
}
