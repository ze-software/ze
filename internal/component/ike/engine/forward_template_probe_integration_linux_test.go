//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Facts: what an optional template in FWD accepts
// Related: child.go -- childOutboundForwardPolicy, the producer of the entry that this rewrites
// Related: hub_selector_pairs_integration_linux_test.go -- hubSpoke, the other tunnel
// Related: tunnel_hold_carry_integration_linux_test.go -- holdCarried, the packet counter of an outbound SA
// Related: rfc4301_forward_icmp_integration_linux_test.go -- icmpForwardHostCapture and icmpForwardChild, the lab and the first tunnel
// Related: rfc4301_transit_delivery_integration_linux_test.go -- the peer that sends in the clear through Ze

package engine

import (
	"net"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/net/ipv4"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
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
	sender *espPolSender
	// clear holds the peer's senders of packets in the clear, by source address.
	clear map[string]*ipv4.RawConn
	other *ChildSA
	id    uint16
}

// newForwardTemplateLab builds the lab of newHoldLab, with the other tunnel and with the
// peer's senders in the clear. It repeats the calls of newHoldLab because a holdLab does not
// hand out the namespaces, and the senders are made in the peer's.
func newForwardTemplateLab(t *testing.T) *forwardTemplateLab {
	t.Helper()
	lab := newEspPolLab(t)
	// The host makes 10.2.0.0/24 a network behind Ze. What happens to a packet is read from
	// counters, so the capture itself is not.
	icmpForwardHostCapture(t, lab)
	espPolSPD(t)
	sender := newEspPolSender(t, lab, icmpForwardChild(t, 0, true))

	lab.enter(t, lab.peer)
	if err := netlink.RouteAdd(&netlink.Route{
		LinkIndex: espPolLink(t, espPolPeerLink).Attrs().Index,
		Dst:       mustCIDRNet(t, "10.2.0.0/24"), Gw: net.ParseIP(espPolZeOuter),
	}); err != nil {
		t.Fatalf("route what the peer sends in the clear through Ze: %v", err)
	}
	senders := make(map[string]*ipv4.RawConn, 2)
	for _, source := range []string{sadSelInnerRemote, forwardTemplateStray} {
		espPolAddr(t, "lo", source+"/32")
		senders[source] = fragmentRawSender(t, source)
	}
	lab.enter(t, lab.ze)

	log := slogutil.DiscardLogger()
	spoke := hubSpoke{name: "other", outer: holdOtherOuter, local: forwardTemplateLocal, remote: forwardTemplateRemote, priority: forwardTemplateRank}
	_, other := spoke.up(t, "the other tunnel", newInnerSelectorRegistry(), log)
	t.Cleanup(func() { removeChildSA(other, dataplane.Get(), log) })
	return &forwardTemplateLab{sender: sender, clear: senders, other: other, id: 0x7f00}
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
	l.id++
	packet := sadSelIPv4(source, sadSelProtoUDP, sadSelUDP(sadSelPort))
	copy(packet[16:20], net.ParseIP(target).To4())
	fragmentPacketID(packet, l.id)

	before := l.counters(t)
	if sealed {
		l.sender.sendEncap(t, packet)
	} else {
		fragmentSend(t, l.clear[source], packet)
	}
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

// forwardTemplateEntries answers the forward entries that the kernel holds on the selector
// of the other tunnel. The kernel keeps at most one.
func forwardTemplateEntries(t *testing.T) []netlink.XfrmPolicy {
	t.Helper()
	policies, err := netlink.XfrmPolicyList(netlink.FAMILY_V4)
	if err != nil {
		t.Fatalf("read back the SPD: %v", err)
	}
	var found []netlink.XfrmPolicy
	for i := range policies {
		p := &policies[i]
		if p.Dir == netlink.XFRM_DIR_FWD && p.Src.String() == forwardTemplateLocal && p.Dst.String() == forwardTemplateRemote {
			found = append(found, *p)
		}
	}
	return found
}

// forwardTemplateEntry answers the one forward entry of the other tunnel, and fails the test
// unless it is an allow at its rank with the given number of templates.
func forwardTemplateEntry(t *testing.T, step string, templates int) *netlink.XfrmPolicy {
	t.Helper()
	entries := forwardTemplateEntries(t)
	if len(entries) != 1 {
		t.Fatalf("%s: the kernel holds %d forward entries from %s to %s, want 1",
			step, len(entries), forwardTemplateLocal, forwardTemplateRemote)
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
// On a hub the forward entry of one tunnel names the packets that go into it. It has no
// template. When it ranks before the forward entry of the tunnel that brought a packet, the
// kernel refuses the packet there (XfrmInTmplMismatch), and it never reaches the other tunnel.
//
// Method: the netns lab under `unmatched discard`. The first tunnel is at 2000 and brings UDP
// from 10.1.0.0/24 to 10.2.0.0/24, port 5000. The other tunnel is at 1000, from 10.1.0.0/16
// to 10.2.0.0/25, so its forward entry ranks first, at 1001. Each row sends one packet with
// the entry as Ze installs it, and one after XfrmPolicyUpdate gave that entry one template:
// ESP, tunnel mode, optional, with no address and no reqid.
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
	rows := []struct {
		name           string
		source, target string
		sealed         bool
		today, changed forwardTemplateFate
	}{
		{"1: brought by the first tunnel, for the other one", sadSelInnerRemote, icmpForwardHost, true, noTemplate, intoOther},
		{"2: in the clear, for the other tunnel", forwardTemplateStray, icmpForwardHost, false, intoOther, intoOther},
		{"3: in the clear, in the selector of the first tunnel", sadSelInnerRemote, forwardTemplateFarHost, false, noTemplate, noTemplate},
		{"4: inside the first tunnel, from outside its selector", forwardTemplateStray, icmpForwardHost, true, wrongSA, wrongSA},
	}

	// These rows stay on the locked thread of the lab, so there is no t.Run.
	const today = "the entry as Ze installs it"
	entry := forwardTemplateEntry(t, today, 0)
	for _, row := range rows {
		got := lab.fate(t, row.source, row.target, row.sealed)
		t.Logf("%s, row %s: %+v", today, row.name, got)
		if got != row.today {
			t.Errorf("%s, row %s: the packet moved %+v, want %+v", today, row.name, got, row.today)
		}
	}

	const changed = "the entry with an optional template"
	entry.Tmpls = []netlink.XfrmPolicyTmpl{{Proto: netlink.XFRM_PROTO_ESP, Mode: netlink.XFRM_MODE_TUNNEL, Optional: 1}}
	if err := netlink.XfrmPolicyUpdate(entry); err != nil {
		t.Fatalf("give the forward entry of the other tunnel one optional template: %v", err)
	}
	listed := forwardTemplateEntry(t, changed, 1).Tmpls[0]
	if listed.Proto != netlink.XFRM_PROTO_ESP || listed.Mode != netlink.XFRM_MODE_TUNNEL || listed.Optional != 1 {
		t.Errorf("%s: it is listed with %s, optional %d, want ESP in tunnel mode, optional 1", changed, listed, listed.Optional)
	}
	if listed.Reqid != 0 || listed.Spi != 0 || !listed.Src.IsUnspecified() || !listed.Dst.IsUnspecified() {
		t.Errorf("%s: it is listed with %s, want no address, no SPI and no reqid", changed, listed)
	}
	for _, row := range rows {
		got := lab.fate(t, row.source, row.target, row.sealed)
		t.Logf("%s, row %s: %+v", changed, row.name, got)
		if got != row.changed {
			t.Errorf("%s, row %s: the packet moved %+v, want %+v", changed, row.name, got, row.changed)
		}
	}

	if err := netlink.XfrmPolicyDel(&netlink.XfrmPolicy{Src: entry.Src, Dst: entry.Dst, Dir: entry.Dir}); err != nil {
		t.Fatalf("delete %s by its selector: %v", changed, err)
	}
	if left := forwardTemplateEntries(t); len(left) != 0 {
		t.Errorf("after the delete by selector the kernel still holds %+v", left)
	}
}
