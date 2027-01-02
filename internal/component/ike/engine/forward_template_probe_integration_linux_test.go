//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Facts: what an optional template in FWD accepts
// Related: child.go -- childOutboundForwardPolicy, the producer of the entry that this rewrites
// Related: forward_entry_integration_linux_test.go -- the same lab, with the entry as Ze installs it
// Related: hub_selector_pairs_integration_linux_test.go -- hubSpoke, the other tunnel
// Related: tunnel_hold_carry_integration_linux_test.go -- holdCarried, the packet counter of an outbound SA
// Related: rfc4301_forward_icmp_integration_linux_test.go -- icmpForwardHostCapture and icmpForwardChild, the lab and the first tunnel
// Related: rfc4301_transit_delivery_integration_linux_test.go -- the peer that sends in the clear through Ze
// Related: rfc4301_ipv6_scope_fragment_context_integration_linux_test.go -- ipv6ScopeFragmentSend, IPv6 inside the ESP of an IPv4 tunnel

package engine

import (
	"encoding/binary"
	"net"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// The selector of the other tunnel. Its remote half leaves out forwardTemplateFarHost,
	// which the first tunnel covers.
	forwardTemplateLocal  = "10.1.0.0/16"
	forwardTemplateRemote = "10.2.0.0/25"
	// forwardTemplateRank is the policy-priority of the other tunnel. Its forward entry
	// stands one rank behind that, and both are before the first tunnel.
	forwardTemplateRank = 1000

	// forwardTemplateStray is a source that only the other tunnel covers.
	forwardTemplateStray = "10.1.5.5"
	// forwardTemplateFarHost is a destination that only the first tunnel covers.
	forwardTemplateFarHost = "10.2.0.200"

	// The same two tunnels with IPv6 inside. The outer addresses stay IPv4. The first tunnel
	// brings forwardTemplateSource6, and only the other tunnel covers forwardTemplateStray6.
	forwardTemplateFirstLocal6  = "2001:db8:2::/64"
	forwardTemplateFirstRemote6 = "2001:db8:1::/64"
	forwardTemplateLocal6       = "2001:db8:1::/48"
	forwardTemplateRemote6      = "2001:db8:2::/65"
	forwardTemplateSource6      = "2001:db8:1::5"
	forwardTemplateStray6       = "2001:db8:1:5::5"
	forwardTemplateHost6        = "2001:db8:2::2"
	forwardTemplateRouter6      = "2001:db8:2::fe"
)

// forwardTemplateFate is by how much one packet moved each counter that can name its fate.
type forwardTemplateFate struct {
	// carried counts the packets that the outbound SA of the other tunnel encrypted.
	carried uint64
	// template and state are XfrmInTmplMismatch and XfrmInStateMismatch.
	template, state int
}

// forwardTemplateLab is the netns lab with both tunnels up. Its methods MUST run on the
// locked thread of the lab, in the namespace of Ze.
type forwardTemplateLab struct {
	// sender makes the packets inside the first tunnel.
	sender *espPolSender
	other  *ChildSA
	// family, local and remote are the selector of the other tunnel, as netlink lists it.
	family        int
	local, remote string
	// send sends one UDP packet from source to target, inside the first tunnel or in the clear.
	send func(t *testing.T, source, target string, sealed bool)
}

// forwardTemplateRow is one packet, and its fate without and with the template.
type forwardTemplateRow struct {
	name             string
	source, target   string
	sealed           bool
	without, changed forwardTemplateFate
}

// newForwardTemplateLab is the lab of the probe: the first tunnel of newHoldLab, at 2000, and
// the other tunnel at forwardTemplateRank.
func newForwardTemplateLab(t *testing.T) *forwardTemplateLab {
	t.Helper()
	other := hubSpoke{name: "other", outer: holdOtherOuter, local: forwardTemplateLocal, remote: forwardTemplateRemote, priority: forwardTemplateRank}
	return newForwardLab(t, func() *ChildSA { return icmpForwardChild(t, 0, true) }, &other, sadSelInnerRemote, forwardTemplateStray)
}

// newForwardLab builds the lab of newHoldLab with the tunnels that first and other bring up,
// and with the peer's senders in the clear, one for each address of inClear. It repeats the calls
// of newHoldLab because a holdLab does not hand out the namespaces, and the senders are made in
// the peer's.
func newForwardLab(t *testing.T, first func() *ChildSA, other *hubSpoke, inClear ...string) *forwardTemplateLab {
	t.Helper()
	lab := newEspPolLab(t)
	// The host makes 10.2.0.0/24 a network behind Ze. What happens to a packet is read from
	// counters, so the capture itself is not.
	icmpForwardHostCapture(t, lab)
	espPolSPD(t)
	sender := newEspPolSender(t, lab, first())

	lab.enter(t, lab.peer)
	if err := netlink.RouteAdd(&netlink.Route{
		LinkIndex: espPolLink(t, espPolPeerLink).Attrs().Index,
		Dst:       mustCIDRNet(t, "10.2.0.0/24"), Gw: net.ParseIP(espPolZeOuter),
	}); err != nil {
		t.Fatalf("route what the peer sends in the clear through Ze: %v", err)
	}
	senders := make(map[string]*ipv4.RawConn, len(inClear))
	for _, source := range inClear {
		espPolAddr(t, "lo", source+"/32")
		senders[source] = fragmentRawSender(t, source)
	}
	lab.enter(t, lab.ze)

	id := uint16(0x7f00)
	return &forwardTemplateLab{
		sender: sender, other: forwardOther(t, other),
		family: netlink.FAMILY_V4, local: other.local, remote: other.remote,
		send: func(t *testing.T, source, target string, sealed bool) {
			t.Helper()
			id++
			packet := sadSelIPv4(source, sadSelProtoUDP, sadSelUDP(sadSelPort))
			copy(packet[16:20], net.ParseIP(target).To4())
			fragmentPacketID(packet, id)
			if sealed {
				sender.sendEncap(t, packet)
				return
			}
			fragmentSend(t, senders[source], packet)
		},
	}
}

// forwardOther brings the tunnel of spoke up until the test ends.
func forwardOther(t *testing.T, spoke *hubSpoke) *ChildSA {
	t.Helper()
	log := slogutil.DiscardLogger()
	_, other := spoke.up(t, "the tunnel of "+spoke.name, newInnerSelectorRegistry(), log)
	t.Cleanup(func() { removeChildSA(other, dataplane.Get(), log) })
	return other
}

// newForwardTemplateLab6 is newForwardTemplateLab with IPv6 inside both tunnels.
//
// The link of the protected host gives Ze a route to the host's network. Ze has no neighbor
// entry for the host, so a packet that Ze handed on in the clear would wait there, and its
// fate would be zero.
func newForwardTemplateLab6(t *testing.T) *forwardTemplateLab {
	t.Helper()
	lab := newEspPolLab(t)
	icmpForwardHostCapture(t, lab)
	fragmentIPv6Enable(t, espPolZeLink)
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/all/forwarding", []byte("1"), 0o600); err != nil {
		t.Fatalf("make Ze's namespace an IPv6 router: %v", err)
	}
	mhBoundaryAddress(t, icmpForwardRouterLink, forwardTemplateRouter6+"/64")
	awaitIPv6LocalRoute(t, icmpForwardRouterLink, forwardTemplateRouter6)
	zeMAC := espPolLink(t, espPolZeLink).Attrs().HardwareAddr
	espPolSPD(t)
	sender := newEspPolSender(t, lab, forwardFirst(t, forwardTemplateFirstLocal6, forwardTemplateFirstRemote6, dataplane.PriorityChildSA))

	lab.enter(t, lab.peer)
	fragmentIPv6Enable(t, espPolPeerLink)
	mhBoundaryAddress(t, "lo", forwardTemplateStray6+"/128")
	awaitIPv6LocalRoute(t, "lo", forwardTemplateStray6)
	// The host is on the peer's link for the peer, at the link address of Ze. So Ze gets the
	// packet and forwards it, and the lab needs no IPv6 address on that link.
	peerLink := espPolLink(t, espPolPeerLink).Attrs().Index
	if err := netlink.RouteAdd(&netlink.Route{LinkIndex: peerLink, Dst: mustCIDRNet(t, forwardTemplateFirstLocal6)}); err != nil {
		t.Fatalf("route what the peer sends in the clear to Ze: %v", err)
	}
	if err := netlink.NeighAdd(&netlink.Neigh{
		LinkIndex: peerLink, Family: unix.AF_INET6,
		State: netlink.NUD_PERMANENT, IP: net.ParseIP(forwardTemplateHost6), HardwareAddr: zeMAC,
	}); err != nil {
		t.Fatalf("give the peer the link address of Ze for the protected host: %v", err)
	}
	plain := fragmentIPv6RawSender(t)
	lab.enter(t, lab.ze)

	other := hubSpoke{name: "other", outer: holdOtherOuter, local: forwardTemplateLocal6, remote: forwardTemplateRemote6, priority: forwardTemplateRank}
	return &forwardTemplateLab{
		sender: sender, other: forwardOther(t, &other),
		family: netlink.FAMILY_V6, local: forwardTemplateLocal6, remote: forwardTemplateRemote6,
		send: func(t *testing.T, source, target string, sealed bool) {
			t.Helper()
			packet := forwardTemplatePacket6(source, target)
			if sealed {
				ipv6ScopeFragmentSend(t, sender, packet)
				return
			}
			to := &unix.SockaddrInet6{}
			copy(to.Addr[:], net.ParseIP(target).To16())
			if err := unix.Sendto(plain, packet, 0, to); err != nil {
				t.Fatalf("send the peer's IPv6 packet in the clear: %v", err)
			}
		},
	}
}

// forwardFirst brings up the tunnel whose packets the peer makes, from local to remote at
// rank. It is icmpForwardChild with another pair of networks: ESP in UDP with the key that
// newEspPolSender reads, for UDP to port sadSelPort of a host in local.
func forwardFirst(t *testing.T, local, remote string, rank uint32) *ChildSA {
	t.Helper()
	natt := mbTransport(t, net.JoinHostPort(espPolZeOuter, "4500"), true)
	if err := transport.EnableESPInUDP(natt.Conn()); err != nil {
		t.Fatalf("enable the gateway's ESP-in-UDP receiver: %v", err)
	}
	sa := testSA()
	sa.IsInitiator = true
	sa.PeerCfg.PolicyPriority = rank
	sa.ChildInboundSPI, sa.ChildOutboundSPI = 0x6f060001, 0x6f060002
	sa.bindSockets(nil, natt)
	sa.floatToNATTPort()
	sa.NATDetected = false
	sa.peerEndpoint = &net.UDPAddr{IP: net.ParseIP(espPolPeerOuter), Port: transport.NATTPort}
	sa.NegotiatedTSi = mustCIDRNet(t, local)
	sa.NegotiatedTSr = mustCIDRNet(t, remote)
	sa.NegotiatedPairs = []tsPair{{
		I: tsSelector{Net: sa.NegotiatedTSi, Port: ipsec.PortSelector{Form: ipsec.PortSingle, Port: sadSelPort}, Proto: sadSelProtoUDP},
		R: tsSelector{Net: sa.NegotiatedTSr, Port: ipsec.AnyPort(), Proto: sadSelProtoUDP},
	}}
	group := ipsec.ESPGroup{Name: "forward-template-gcm", Lifetime: 3600, PFS: ipsec.PFSDisable,
		Proposals: []ipsec.ESPProposal{{Number: 1, Encryption: ipsec.EncryptionAES256GCM}}}
	child, err := createFirstChildSA(sa, group, espPolZeOuter, espPolPeerOuter, 0, dataplane.Get(), slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("bring the first tunnel up from %s to %s: %v", local, remote, err)
	}
	t.Cleanup(child.Clear)
	t.Cleanup(func() { removeChildSA(child, dataplane.Get(), slogutil.DiscardLogger()) })
	if !child.ESPInstalled {
		t.Fatalf("the first tunnel, from %s to %s, was not installed", local, remote)
	}
	return child
}

// forwardTemplatePacket6 is the IPv6 form of the packet of sadSelIPv4: version 6 at octet 0,
// payload length at 4, next header at 6, hop limit at 7, source at 8 and destination at 24.
// The UDP checksum stays 0, which a host refuses. No host reads it: Ze only forwards.
func forwardTemplatePacket6(source, target string) []byte {
	payload := sadSelUDP(sadSelPort)
	packet := make([]byte, 40, 40+len(payload))
	packet[0], packet[6], packet[7] = 0x60, sadSelProtoUDP, 64
	binary.BigEndian.PutUint16(packet[4:6], uint16(len(payload)))
	copy(packet[8:24], net.ParseIP(source).To16())
	copy(packet[24:40], net.ParseIP(target).To16())
	return append(packet, payload...)
}

// counters reads the three counters now.
func (l *forwardTemplateLab) counters(t *testing.T) forwardTemplateFate {
	t.Helper()
	return forwardTemplateFate{
		carried:  holdCarried(t, l.other),
		template: sadSelStat(t, transitDeliveryStatTmplMismatch),
		state:    sadSelStat(t, sadSelStatStateMismatch),
	}
}

// fate sends one UDP packet from source to target, inside the first tunnel or in the clear,
// and answers what it moved. It waits until one counter moved, at most fragmentCaptureWait:
// a mismatch drops the packet, and the SA counts it after both checks, so the first move is
// the whole answer. A zero fate says that none of the three took the packet.
func (l *forwardTemplateLab) fate(t *testing.T, source, target string, sealed bool) forwardTemplateFate {
	t.Helper()
	return l.fateOf(t, func() { l.send(t, source, target, sealed) })
}

// fateOf is fate for the one packet that send sends.
func (l *forwardTemplateLab) fateOf(t *testing.T, send func()) forwardTemplateFate {
	t.Helper()
	before := l.counters(t)
	send()
	deadline := time.Now().Add(fragmentCaptureWait)
	for {
		now := l.counters(t)
		moved := forwardTemplateFate{
			carried:  now.carried - before.carried,
			template: now.template - before.template,
			state:    now.state - before.state,
		}
		if moved != (forwardTemplateFate{}) {
			return moved
		}
		if !time.Now().Before(deadline) {
			return moved
		}
		// sleep(poll-interval): the loop returns when a counter of the kernel moved.
		time.Sleep(10 * time.Millisecond)
	}
}

// entries answers the forward entries that the kernel holds on the selector of the other
// tunnel. The kernel keeps at most one.
func (l *forwardTemplateLab) entries(t *testing.T) []netlink.XfrmPolicy {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(l.family)
	if err != nil {
		t.Fatalf("read back the SPD: %v", err)
	}
	var found []netlink.XfrmPolicy
	for i := range policies {
		p := &policies[i]
		if p.Dir == netlink.XFRM_DIR_FWD && p.Src.String() == l.local && p.Dst.String() == l.remote {
			found = append(found, *p)
		}
	}
	return found
}

// entry answers the one forward entry of the other tunnel, and fails the test unless it is an
// allow at its rank with the given number of templates.
func (l *forwardTemplateLab) entry(t *testing.T, step string, templates int) *netlink.XfrmPolicy {
	t.Helper()
	entries := l.entries(t)
	if len(entries) != 1 {
		t.Fatalf("%s: the kernel holds %d forward entries from %s to %s, want 1",
			step, len(entries), l.local, l.remote)
	}
	entry := &entries[0]
	if entry.Action != netlink.XFRM_POLICY_ALLOW || entry.Priority != forwardTemplateRank+1 {
		t.Fatalf("%s: the forward entry is %s at rank %d, want %s at rank %d",
			step, entry.Action, entry.Priority, netlink.XFRM_POLICY_ALLOW, forwardTemplateRank+1)
	}
	if len(entry.Tmpls) != templates {
		t.Fatalf("%s: the forward entry has %d templates, want %d: %+v", step, len(entry.Tmpls), templates, entry.Tmpls)
	}
	return entry
}

// TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought asks the kernel, with
// packets, whether the forward entry of one tunnel passes what another tunnel brought when
// the entry has one optional template, and whether it admits anything else for that.
//
// On a hub the forward entry of one tunnel names the packets that go into it. Without a
// template, and when it ranks before the forward entry of the tunnel that brought a packet, the
// kernel refuses the packet there (XfrmInTmplMismatch), and it never reaches the other tunnel.
//
// Method: the netns lab under `unmatched discard`. The first tunnel is at 2000 and brings UDP
// from 10.1.0.0/24 to 10.2.0.0/24, port 5000. The other tunnel is at 1000, from 10.1.0.0/16
// to 10.2.0.0/25, so its forward entry ranks first, at 1001. Each row sends one packet after
// XfrmPolicyUpdate took the template of that entry away, and one after it gave the entry one
// template: ESP, tunnel mode, optional, with no address and no reqid. The first half is the
// control: it shows what the kernel does without the template that Ze installs.
//
//  1. What the first tunnel brought for the other one is refused, and then goes into it.
//  2. A packet in the clear that only the other tunnel names goes into it both times.
//  3. A packet in the clear that only the first tunnel names is refused both times.
//  4. A packet inside the first tunnel from a source that this tunnel did not negotiate is
//     refused by its SA (XfrmInStateMismatch) both times, although the entry names it.
//
// The changed entry has to be listed with its optional template, and a delete that names the
// selector alone has to remove it.
//
// MUTATION: Optional 0 in the template refuses the packet of row 2 (XfrmInTmplMismatch).
//
//ze:guest-root
func TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought(t *testing.T) {
	lab := newForwardTemplateLab(t)
	intoOther := forwardTemplateFate{carried: 1}
	noTemplate := forwardTemplateFate{template: 1}
	wrongSA := forwardTemplateFate{state: 1}
	lab.run(t, []forwardTemplateRow{
		{"1: brought by the first tunnel, for the other one", sadSelInnerRemote, icmpForwardHost, true, noTemplate, intoOther},
		{"2: in the clear, for the other tunnel", forwardTemplateStray, icmpForwardHost, false, intoOther, intoOther},
		{"3: in the clear, in the selector of the first tunnel", sadSelInnerRemote, forwardTemplateFarHost, false, noTemplate, noTemplate},
		{"4: inside the first tunnel, from outside its selector", forwardTemplateStray, icmpForwardHost, true, wrongSA, wrongSA},
	})
}

// TestForwardEntryWithAnOptionalTemplatePassesIPv6InsideAnIPv4Tunnel asks the kernel the
// same as rows 1 and 2 of TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought
// for IPv6 inside tunnels whose outer addresses are IPv4. The template has no address, so the
// netlink library writes the family of the selector into it, IPv6, and the SA that brought the
// packet has IPv4 endpoints.
//
// Method: newForwardTemplateLab6 and the steps of the IPv4 test, the listing and the delete by
// selector included. The first tunnel is at 2000 and brings UDP from 2001:db8:1::/64 to
// 2001:db8:2::/64, port 5000. The other tunnel is at 1000, from 2001:db8:1::/48 to
// 2001:db8:2::/65.
//
//  1. What the first tunnel brought for the other one is refused, and then goes into it.
//  2. A packet in the clear that only the other tunnel names goes into it both times.
//
// MUTATION: Optional 0 in the template refuses the packet of row 2 (XfrmInTmplMismatch).
//
//ze:guest-root
func TestForwardEntryWithAnOptionalTemplatePassesIPv6InsideAnIPv4Tunnel(t *testing.T) {
	lab := newForwardTemplateLab6(t)
	intoOther := forwardTemplateFate{carried: 1}
	noTemplate := forwardTemplateFate{template: 1}
	lab.run(t, []forwardTemplateRow{
		{"1: IPv6 brought by the first tunnel, for the other one", forwardTemplateSource6, forwardTemplateHost6, true, noTemplate, intoOther},
		{"2: IPv6 in the clear, for the other tunnel", forwardTemplateStray6, forwardTemplateHost6, false, intoOther, intoOther},
	})
}

// run sends each row with the forward entry of the other tunnel without a template, and again
// with one optional template. It writes both forms with XfrmPolicyUpdate over the entry that Ze
// installed. Then it deletes the entry by its selector.
func (l *forwardTemplateLab) run(t *testing.T, rows []forwardTemplateRow) {
	t.Helper()
	// These rows stay on the locked thread of the lab, so there is no t.Run.
	entry := l.entry(t, "the entry as Ze installs it", 1)
	const without = "the entry without a template"
	entry.Tmpls = nil
	if err := netlink.XfrmPolicyUpdate(entry); err != nil {
		t.Fatalf("take the template of the forward entry of the other tunnel away: %v", err)
	}
	entry = l.entry(t, without, 0)
	for i := range rows {
		row := &rows[i]
		got := l.fate(t, row.source, row.target, row.sealed)
		t.Logf("%s, row %s: %+v", without, row.name, got)
		if got != row.without {
			t.Errorf("%s, row %s: the packet moved %+v, want %+v", without, row.name, got, row.without)
		}
	}

	const changed = "the entry with an optional template"
	entry.Tmpls = []netlink.XfrmPolicyTmpl{{Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Optional: 1}}
	if err := netlink.XfrmPolicyUpdate(entry); err != nil {
		t.Fatalf("give the forward entry of the other tunnel one optional template: %v", err)
	}
	listed := l.entry(t, changed, 1).Tmpls[0]
	if listed.Proto != netlink.XFRM_PROTO_ESP || listed.Mode != netlink.XFRM_MODE_TUNNEL || listed.Optional != 1 {
		t.Errorf("%s: it is listed with %s, optional %d, want ESP in tunnel mode, optional 1", changed, listed, listed.Optional)
	}
	if listed.Reqid != 0 || listed.Spi != 0 || !listed.Src.IsUnspecified() || !listed.Dst.IsUnspecified() {
		t.Errorf("%s: it is listed with %s, want no address, no SPI and no reqid", changed, listed)
	}
	for i := range rows {
		row := &rows[i]
		got := l.fate(t, row.source, row.target, row.sealed)
		t.Logf("%s, row %s: %+v", changed, row.name, got)
		if got != row.changed {
			t.Errorf("%s, row %s: the packet moved %+v, want %+v", changed, row.name, got, row.changed)
		}
	}

	if err := netlink.XfrmPolicyDel(&netlink.XfrmPolicy{Src: entry.Src, Dst: entry.Dst, Dir: entry.Dir}); err != nil {
		t.Fatalf("delete %s by its selector: %v", changed, err)
	}
	if left := l.entries(t); len(left) != 0 {
		t.Errorf("after the delete by selector the kernel still holds %+v", left)
	}
}
