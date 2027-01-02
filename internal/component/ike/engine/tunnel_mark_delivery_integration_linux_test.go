//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the delivery entry, which a Child SA with an if_id does not have
// Related: every_address_lab_integration_linux_test.go -- the lab, the places where a packet is seen, and the table
// Related: tunnel_every_address_integration_linux_test.go -- TestAllTrafficOfALANThroughATunnel, the defect that this measures a repair for
// Related: hub_selector_pairs_integration_linux_test.go -- hubRekey, the rekey that Ze starts
// Related: mobike.go -- migrateMobikePair, the move of a Child SA

package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// deliverMark is the mark "brought by a tunnel" of this lab, and its own mask. No mark of
	// Ze has the bit (iprule.FreeMarkBits). The product has not chosen its bit yet.
	deliverMark = 1 << 17

	// deliverTable is the routing table that a marked packet takes in the steps with a rule.
	deliverTable    = 4242
	deliverRuleRank = 100

	deliverRekeySPI = 0x5a6b7c8d
	// deliverMovedLocal is the address of Ze that the tunnel moves to.
	deliverMovedLocal = "192.0.2.101"

	deliverNFTTable = "zedeliver"
	// deliverUnseen is the reading of a hook that did not see the packet.
	deliverUnseen = "packet not seen"
)

// deliverFamily is the lab of one address family inside the tunnel.
type deliverFamily struct {
	name string
	ipv6 bool
	// every is the prefix of every address, and lan the network of the LAN.
	every, lan string
	// far is the host behind the tunnel, host the one on the LAN, and router the one on the WAN.
	far, host, router string
	// toHost is the packet that the defect drops.
	toHost, toInternet, toZe, forged, fromZe, fromHost *everyPacket
}

var deliverFamilies = [...]deliverFamily{
	{
		name: "IPv4", every: forwardAnyNet, lan: everyLANPrefix,
		far: sadSelInnerRemote, host: fragmentHostAddress, router: espPolPeerOuter,
		toHost:     &everyFarToHost,
		toInternet: &everyPacket{"brought by the tunnel, for the Internet", everyFromFar, sadSelInnerRemote, everyInternet, everyUnspecified},
		toZe:       &everyFarToZe, forged: &everyForgedToHost, fromZe: &everyZeToHost, fromHost: &everyHostToFar,
	},
	{
		name: "IPv6", ipv6: true, every: everyAnyNet6, lan: fragmentIPv6HostPrefix,
		far: fragmentIPv6PeerAddress, host: fragmentIPv6HostAddress, router: fragmentIPv6PeerAddress,
		toHost:     &everyFarToHost6,
		toInternet: &everyPacket{"IPv6, brought by the tunnel, for the Internet", everyFromFar, fragmentIPv6PeerAddress, "2001:db8:99::9", everyUnspecified},
		toZe:       &everyFarToZe6, forged: &everyForgedToHost6, fromZe: &everyZeToHost6, fromHost: &everyHostToFar6,
	},
}

func (f *deliverFamily) netlinkFamily() int {
	if f.ipv6 {
		return netlink.FAMILY_V6
	}
	return netlink.FAMILY_V4
}

// matches answers the nftables expressions for the packets of the family whose IP header has
// address at octet at.
func (f *deliverFamily) matches(at uint32, address []byte) []expr.Any {
	proto := byte(unix.NFPROTO_IPV4)
	if f.ipv6 {
		proto = unix.NFPROTO_IPV6
	}
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{proto}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: at, Len: uint32(len(address))},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: address},
	}
}

// fromFar matches the packets of the host behind the tunnel.
func (f *deliverFamily) fromFar() []expr.Any {
	if f.ipv6 {
		return f.matches(8, net.ParseIP(f.far).To16())
	}
	return f.matches(12, net.ParseIP(f.far).To4())
}

// toLAN matches the packets for the network of the LAN, whose prefix ends at a whole octet.
func (f *deliverFamily) toLAN(t *testing.T) []expr.Any {
	t.Helper()
	lan := mustCIDRNet(t, f.lan)
	ones, _ := lan.Mask.Size()
	at := uint32(16)
	if f.ipv6 {
		at = 24
	}
	return f.matches(at, lan.IP[:ones/8])
}

// deliverLab is the lab with one route-based tunnel that is up, under `unmatched discard`.
// Its methods MUST run on the locked thread of the lab, in the namespace of Ze.
type deliverLab struct {
	*everyLab
	family *deliverFamily
	// nft holds the namespace of Ze alone, for the nftables helpers.
	nft   *espPolLab
	sa    *SA
	child *ChildSA
}

func newDeliverLab(t *testing.T, f *deliverFamily, policies map[string]ipsec.SPDPolicy) *deliverLab {
	t.Helper()
	d := &deliverLab{everyLab: newEveryLab(t, f.ipv6), family: f}
	here, err := netns.Get()
	if err != nil {
		t.Fatalf("read the namespace of Ze: %v", err)
	}
	t.Cleanup(func() {
		if err := here.Close(); err != nil {
			t.Errorf("close the handle on the namespace of Ze: %v", err)
		}
	})
	d.nft = &espPolLab{ze: here}
	d.control(t, []everyRow{f.fromHost.reads(everyWAN), f.fromZe.reads(everyLAN), f.forged.reads(everyLAN)})

	d.routeBased(t)
	if f.ipv6 {
		fragmentIPv6Enable(t, icmpForwardXFRMLink)
		// The far host is on the network of the WAN link, so it needs a route of its own.
		if err := netlink.RouteAdd(&netlink.Route{
			LinkIndex: espPolLink(t, icmpForwardXFRMLink).Attrs().Index, Scope: netlink.SCOPE_LINK,
			Dst: mustCIDRNet(t, f.far+"/128"),
		}); err != nil {
			t.Fatalf("route the far host into the XFRM interface: %v", err)
		}
	}
	peer := holdPeer(t, "head-office", espPolPeerOuter, f.every, f.every, everyPeerRank)
	peer.VTIBind = icmpForwardXFRMLink
	cfg := &ipsec.IPsecConfig{
		Unmatched: dataplane.SPActionDiscard, Policies: policies,
		Peers: map[string]ipsec.SiteToSitePeer{peer.Name: peer},
	}
	if err := verifySPDOrder(cfg); err != nil {
		t.Errorf("a commit refuses this configuration: %v", err)
	}
	d.configure(t, cfg)
	sa, child := answeredTunnel(t, &peer, icmpForwardIfID, f.every, f.every)
	d.sa = sa
	d.adopt(t, child)
	return d
}

// adopt makes child the pair that the far end uses.
func (d *deliverLab) adopt(t *testing.T, child *ChildSA) {
	t.Helper()
	d.child = child
	t.Cleanup(func() {
		// A rekey removed the pair before it.
		if d.child == child {
			removeChildSA(child, dataplane.Get(), slogutil.DiscardLogger())
		}
	})
	d.inbound = newEveryESP(t, child.LocalAddr, child.InboundSPI)
	d.outbound = newEveryESP(t, child.RemoteAddr, child.OutboundSPI)
}

func (d *deliverLab) inboundState(t *testing.T) *netlink.XfrmState {
	t.Helper()
	state, err := netlink.XfrmStateGet(&netlink.XfrmState{
		Dst: d.child.LocalAddr, Spi: int(d.child.InboundSPI), Proto: netlink.XFRM_PROTO_ESP,
	})
	if err != nil {
		t.Fatalf("read back the inbound SA: %v", err)
	}
	return state
}

// readMark reads from the kernel the mark that the inbound SA sets, and nil for none.
func (d *deliverLab) readMark(t *testing.T, step string) *netlink.XfrmMark {
	t.Helper()
	state := d.inboundState(t)
	t.Logf("%s: the kernel holds the inbound SA %#x to %v with if_id %d, output mark %s",
		step, state.Spi, state.Dst, state.Ifid, deliverMarkText(state.OutputMark))
	return state.OutputMark
}

// deliverMarkText names a mark and its mask, and the absence of one.
func deliverMarkText(mark *netlink.XfrmMark) string {
	if mark == nil {
		return "none"
	}
	return mark.String()
}

// setMark installs the inbound SA again as the kernel holds it, with the mark that it sets, or
// with none for nil. It deletes and adds, so the SA has its mark from the start, as one that the
// product installs would.
func (d *deliverLab) setMark(t *testing.T, step string, mark *netlink.XfrmMark) {
	t.Helper()
	state := d.inboundState(t)
	if err := netlink.XfrmStateDel(&netlink.XfrmState{Dst: state.Dst, Spi: state.Spi, Proto: state.Proto}); err != nil {
		t.Fatalf("%s: take the inbound SA out: %v", step, err)
	}
	state.OutputMark = mark
	if state.AFUnspec {
		// This SA has no selector, and the library would give the empty one a family.
		state.Selector = nil
	}
	want := deliverMarkText(mark)
	if err := netlink.XfrmStateAdd(state); err != nil {
		t.Fatalf("%s: the kernel refuses the inbound SA with if_id %d and output mark %s: %v", step, state.Ifid, want, err)
	}
	if got := deliverMarkText(d.readMark(t, step)); got != want {
		t.Fatalf("%s: the inbound SA sets the mark %s, want %s", step, got, want)
	}
}

func deliverMarkOnly() *netlink.XfrmMark {
	return &netlink.XfrmMark{Value: deliverMark, Mask: deliverMark}
}

// entry is the delivery entry under test: OUT at if_id 0, from every address to the LAN, for a
// packet with the mark, at the rank of the delivery entry of a policy-based tunnel. ifIndex is
// the interface that the packet has to leave by, and 0 for every one.
func (d *deliverLab) entry(t *testing.T, ifIndex int) *netlink.XfrmPolicy {
	t.Helper()
	return &netlink.XfrmPolicy{
		Src: mustCIDRNet(t, d.family.every), Dst: mustCIDRNet(t, d.family.lan),
		Dir: netlink.XFRM_DIR_OUT, Action: netlink.XFRM_POLICY_ALLOW,
		Priority: dataplane.PriorityTunnelDelivery, Ifindex: ifIndex, Mark: deliverMarkOnly(),
	}
}

func deliverPutEntry(t *testing.T, step string, entry *netlink.XfrmPolicy) {
	t.Helper()
	if err := netlink.XfrmPolicyAdd(entry); err != nil {
		t.Fatalf("%s: the kernel refuses the delivery entry: %v", step, err)
	}
	got, err := netlink.XfrmPolicyGet(entry)
	if err != nil {
		t.Fatalf("%s: read back the delivery entry: %v", step, err)
	}
	t.Logf("%s: the kernel holds the entry %v to %v, out of interface %d, if_id %d, mark %s, priority %d",
		step, got.Src, got.Dst, got.Ifindex, got.Ifid, deliverMarkText(got.Mark), got.Priority)
	if got.Ifindex != entry.Ifindex {
		t.Errorf("%s: the entry names the interface %d, want %d", step, got.Ifindex, entry.Ifindex)
	}
	if deliverMarkText(got.Mark) != deliverMarkText(entry.Mark) {
		t.Errorf("%s: the entry names the mark %s, want %s", step, deliverMarkText(got.Mark), deliverMarkText(entry.Mark))
	}
}

func deliverTakeEntry(t *testing.T, step string, entry *netlink.XfrmPolicy) {
	t.Helper()
	if err := netlink.XfrmPolicyDel(entry); err != nil {
		t.Fatalf("%s: take the delivery entry out: %v", step, err)
	}
}

// steerToWAN gives a packet with the mark a route out of the WAN link, as a policy route of an
// operator would. The router on the WAN takes what is for the LAN host there.
func (d *deliverLab) steerToWAN(t *testing.T) {
	t.Helper()
	family, wan := d.family.netlinkFamily(), espPolLink(t, espPolZeLink).Attrs().Index
	neighbors, err := netlink.NeighList(wan, family)
	if err != nil {
		t.Fatalf("list the neighbors of Ze on the WAN: %v", err)
	}
	var routerMAC net.HardwareAddr
	for i := range neighbors {
		if neighbors[i].IP.Equal(net.ParseIP(d.family.router)) {
			routerMAC = neighbors[i].HardwareAddr
		}
	}
	if len(routerMAC) == 0 {
		t.Fatalf("Ze has no link address for %s on the WAN", d.family.router)
	}
	if err := netlink.NeighSet(&netlink.Neigh{
		LinkIndex: wan, Family: family, State: netlink.NUD_PERMANENT,
		IP: net.ParseIP(d.family.host), HardwareAddr: routerMAC,
	}); err != nil {
		t.Fatalf("give Ze a link address on the WAN for the LAN host: %v", err)
	}
	if err := netlink.RouteAdd(&netlink.Route{
		LinkIndex: wan, Scope: netlink.SCOPE_LINK, Table: deliverTable, Dst: mustCIDRNet(t, d.family.every),
	}); err != nil {
		t.Fatalf("add the route of the marked packets: %v", err)
	}
	if err := netlink.RuleAdd(d.steerRule()); err != nil {
		t.Fatalf("add the routing rule for the mark: %v", err)
	}
}

func (d *deliverLab) steerRule() *netlink.Rule {
	mask := uint32(deliverMark)
	rule := netlink.NewRule()
	rule.Family, rule.Priority, rule.Table = d.family.netlinkFamily(), deliverRuleRank, deliverTable
	rule.Mark, rule.Mask = deliverMark, &mask
	return rule
}

// deliverHook is one place where nftables reads the mark of a packet.
type deliverHook struct {
	name     string
	hook     *nftables.ChainHook
	priority *nftables.ChainPriority
}

var deliverHooks = [...]deliverHook{
	{"prerouting", nftables.ChainHookPrerouting, nftables.ChainPriorityMangle},
	{"forward", nftables.ChainHookForward, nftables.ChainPriorityFilter},
	{"postrouting", nftables.ChainHookPostrouting, nftables.ChainPriorityFilter},
}

// record sends the packet that the tunnel brings for the LAN host once, and compares with want
// the marks that nftables reads on it at each of deliverHooks. When it arrives on the LAN, its
// octets have to be those that the far end sealed, with one hop less.
func (d *deliverLab) record(t *testing.T, step string, want [len(deliverHooks)]string) {
	t.Helper()
	conn := espPolNFT(t, d.nft)
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: deliverNFTTable})
	sets := make([]*nftables.Set, 0, len(deliverHooks))
	for _, hook := range deliverHooks {
		chain := conn.AddChain(&nftables.Chain{
			Name: hook.name, Table: table, Type: nftables.ChainTypeFilter, Hooknum: hook.hook, Priority: hook.priority,
		})
		set := &nftables.Set{
			Table: table, Name: hook.name + "_marks", KeyType: nftables.TypeMark,
			KeyByteOrder: binaryutil.NativeEndian, Dynamic: true, Size: 64,
		}
		if err := conn.AddSet(set, nil); err != nil {
			t.Fatalf("%s: add the set of the marks at %s: %v", step, hook.name, err)
		}
		conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: append(d.family.fromFar(),
			&expr.Meta{Key: expr.MetaKeyMARK, Register: 1},
			&expr.Dynset{SrcRegKey: 1, SetName: set.Name, SetID: set.ID, Operation: unix.NFT_DYNSET_OP_ADD},
		)})
		sets = append(sets, set)
	}
	if err := conn.Flush(); err != nil {
		t.Fatalf("%s: commit the table that reads the marks: %v", step, err)
	}

	capture := transitEgressCapture(t, espPolLink(t, fragmentRouterLink).Attrs().Index)
	fate := d.fate(t, d.family.toHost)
	arrived := d.lastOnLAN(t, capture)

	for i, hook := range deliverHooks {
		elements, err := conn.GetSetElements(sets[i])
		if err != nil {
			t.Fatalf("%s: read the marks at %s: %v", step, hook.name, err)
		}
		marks := make([]string, 0, len(elements))
		for j := range elements {
			if len(elements[j].Key) != 4 {
				t.Fatalf("%s: a mark at %s has %d octets, want 4", step, hook.name, len(elements[j].Key))
			}
			marks = append(marks, fmt.Sprintf("%#x", binary.NativeEndian.Uint32(elements[j].Key)))
		}
		got := strings.Join(marks, " and ")
		if got == "" {
			got = deliverUnseen
		}
		t.Logf("%s: %s: the mark at %s: %s", step, d.family.toHost.name, hook.name, got)
		if got != want[i] {
			t.Errorf("%s: the mark at %s: %s, want %s", step, hook.name, got, want[i])
		}
	}
	conn.DelTable(table)
	if err := conn.Flush(); err != nil {
		t.Fatalf("%s: remove the table that reads the marks: %v", step, err)
	}
	if !fate.went(everyLAN) {
		t.Logf("%s: the packet was %s, so there are no octets to compare (counters: %s)", step, fate.seen(), fate.counters())
		return
	}
	sent := d.lastSent()
	t.Logf("%s: sealed, with one hop less: %x", step, sent)
	t.Logf("%s: on the LAN:                %x", step, arrived)
	if !bytes.Equal(sent, arrived) {
		t.Errorf("%s: what reached the LAN is not what the far end sealed", step)
	}
}

// lastToken is the token of the last packet, as everyLab.send writes it.
func (d *deliverLab) lastToken() []byte {
	return fmt.Appendf(nil, "ze-every-address-%04d", d.sent)
}

// lastSent is the last packet for the LAN host, after one hop.
func (d *deliverLab) lastSent() []byte {
	packet := everyUDP(d.family.toHost.source, d.family.toHost.target, d.lastToken())
	if d.family.ipv6 {
		packet[7]--
		return packet
	}
	packet[8]--
	fragmentPacketID(packet, binary.BigEndian.Uint16(packet[4:6]))
	return packet
}

// lastOnLAN answers the last packet that the lab sent, as Ze put it on the LAN, and nil when it
// is not among the first 256 frames that capture holds.
func (d *deliverLab) lastOnLAN(t *testing.T, capture int) []byte {
	t.Helper()
	token := d.lastToken()
	buf := make([]byte, 65535)
	for range 256 {
		n, from, err := unix.Recvfrom(capture, buf, unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) {
			return nil
		}
		if err != nil {
			t.Fatalf("read the capture on the LAN: %v", err)
		}
		if !everyOutgoing(from) {
			continue
		}
		if bytes.Contains(buf[:n], token) {
			return slices.Clone(buf[:n])
		}
	}
	return nil
}

// move moves the tunnel to deliverMovedLocal with the code that a MOBIKE answer runs, which
// sends XFRM_MSG_MIGRATE_STATE. The IKE exchange before it is not part of this lab.
func (d *deliverLab) move(t *testing.T) {
	t.Helper()
	dp := dataplane.Get()
	if _, ok := dp.(dataplane.TunnelMigrator); !ok {
		t.Fatal("this kernel cannot move an SA, so what a MOBIKE move does to the mark is not measured here")
	}
	espPolAddr(t, espPolZeLink, deliverMovedLocal+"/32")
	local := &net.UDPAddr{IP: net.ParseIP(deliverMovedLocal), Port: transport.NATTPort}
	// A moved inbound SA takes ESP in UDP, which needs the NAT-T socket of Ze.
	natt := mbTransport(t, local.String(), true)
	if err := transport.EnableESPInUDP(natt.Conn()); err != nil {
		t.Fatalf("make the NAT-T socket take ESP in UDP: %v", err)
	}
	d.sa.peerEndpoint = &net.UDPAddr{IP: net.ParseIP(espPolPeerOuter), Port: transport.NATTPort}
	if err := (&PeerSession{}).migrateMobikePair(d.sa, d.child, childMigratedPolicies(d.child), dp, local); err != nil {
		t.Fatalf("move the tunnel to %s: %v", deliverMovedLocal, err)
	}

	raw, err := d.far.SyscallConn()
	if err != nil {
		t.Fatalf("reach the socket of the far end: %v", err)
	}
	var setErr error
	if err := raw.Control(func(fd uintptr) {
		setErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_HDRINCL, 1)
	}); err != nil {
		t.Fatalf("reach the socket of the far end: %v", err)
	}
	if setErr != nil {
		t.Fatalf("let the far end write its IP headers, so it can send ESP in UDP: %v", setErr)
	}
}

// deliversMoved sends the packet for the LAN host through the moved tunnel, as ESP in UDP, and
// requires that it arrives. move MUST have run.
func (d *deliverLab) deliversMoved(t *testing.T, step string) {
	t.Helper()
	p := d.family.toHost
	next := byte(sadSelProtoIPv4)
	if d.family.ipv6 {
		next = unix.IPPROTO_IPV6
	}
	d.sent++
	mark := &everyMark{source: net.ParseIP(p.source), target: net.ParseIP(p.target), token: d.lastToken()}
	esp := d.inbound.seal(next, everyUDP(p.source, p.target, mark.token))
	segment := binary.BigEndian.AppendUint16(nil, transport.NATTPort)
	segment = binary.BigEndian.AppendUint16(segment, transport.NATTPort)
	segment = binary.BigEndian.AppendUint16(segment, uint16(8+len(esp)))
	segment = append(append(segment, 0, 0), esp...)
	packet := sadSelIPv4(espPolPeerOuter, sadSelProtoUDP, segment)
	copy(packet[16:20], net.ParseIP(deliverMovedLocal).To4())
	fragmentPacketID(packet, 0x6e01)

	before := everyCounters(t)
	_, err := d.far.WriteToIP(packet, &net.IPAddr{IP: net.ParseIP(deliverMovedLocal)})
	f := &everyFate{places: make(map[everyPlace]bool), moved: make(map[string]int), sendErr: err}
	// The loop is bounded by fragmentCaptureWait.
	for end := time.Now().Add(fragmentCaptureWait); time.Now().Before(end); {
		d.look(t, mark, f)
	}
	for name, n := range everyCounters(t) {
		if n != before[name] {
			f.moved[name] = n - before[name]
		}
	}
	t.Logf("%s: %s: seen %s, expected %s, counters: %s, send error: %v",
		step, p.name, f.seen(), everyLAN, f.counters(), f.sendErr)
	if !f.went(everyLAN) {
		t.Errorf("%s: %s: it was %s, want it %s (counters: %s; send error: %v)",
			step, p.name, f.seen(), everyLAN, f.counters(), f.sendErr)
	}
}

// TestMarkedTunnelPacketsReachTheLAN measures a repair before the product has it. It is phase 1
// of plan/release/fixes/spec-ipsec-route-based-replies-reach-the-lan.md, for A-1, A-2 and A-3.
//
// VALIDATES: under `unmatched discard`, what a route-based tunnel brings for a LAN host reaches
// it when the inbound SA sets a mark and one OUT entry at if_id 0 passes that mark to the network
// of the LAN out of the interface of the LAN. Each of the two alone changes nothing. A forged
// packet from the WAN, a packet of Ze itself, and a marked packet that leaves by another
// interface or for another network stay dropped. A rekeyed SA has to get the mark anew.
// PREVENTS: building the repair on a reading of Linux that nobody ran.
//
// Method: the lab of TestAllTrafficOfALANThroughATunnel, in IPv4 and IPv6. THE MARK OF THE SA AND
// THE ENTRY ARE WRITTEN BY HAND with the netlink library, because neither dataplane.SAParams nor
// dataplane.SPParams has a mark yet. Everything else comes from the producers of Ze. So this test
// says what the kernel does, and not that Ze does it. Each step prints what it saw. A red step is
// a fact about the kernel that the design has to take in, and its expectation MUST NOT be changed
// without the spec.
//
// A routing rule on the mark sends the packet out of the WAN. With an entry that names no
// interface the packet leaves there, which shows that the rule sees the mark, and that the
// interface in the entry is what keeps the packet in.
//
// The last step is the one guess: whether the mark outlives XFRM_MSG_MIGRATE_STATE, which Ze
// sends without it. When it does not, the test writes the mark again and measures that too.
//
//ze:guest-root
func TestMarkedTunnelPacketsReachTheLAN(t *testing.T) {
	for i := range deliverFamilies {
		f := &deliverFamilies[i]
		t.Run(f.name, func(t *testing.T) { runMarkedDelivery(t, f) })
	}
}

func runMarkedDelivery(t *testing.T, f *deliverFamily) {
	t.Helper()
	marked := fmt.Sprintf("%#x", uint32(deliverMark))
	d := newDeliverLab(t, f, nil)
	lan := d.entry(t, espPolLink(t, fragmentRouterLink).Attrs().Index)
	blocked := f.toHost.drops(holdStatOutBlock)
	kept := []everyRow{f.forged.drops(sadSelStatNoPols), f.fromZe.drops(holdStatOutBlock)}
	carried := []everyRow{f.fromHost.works(everyTunnel), f.toZe.works(everyZe)}

	step := f.name + ", 1: nothing new"
	d.readMark(t, step)
	d.measure(t, step, slices.Concat([]everyRow{blocked}, kept, carried))

	step = f.name + ", 2: the SA sets the mark, and there is no entry"
	d.setMark(t, step, deliverMarkOnly())
	d.measure(t, step, []everyRow{blocked})

	step = f.name + ", 3: the SA sets the mark, and the entry passes it"
	deliverPutEntry(t, step, lan)
	d.measure(t, step, slices.Concat([]everyRow{f.toHost.works(everyLAN)}, kept, carried))
	d.record(t, step, [...]string{marked, marked, marked})

	step = f.name + ", 4: a routing rule sends the marked packet out of the WAN"
	d.steerToWAN(t)
	d.measure(t, step, []everyRow{blocked, f.toInternet.drops(holdStatOutBlock)})
	deliverTakeEntry(t, step, lan)

	step = f.name + ", 5: the same rule, and the entry names no interface"
	wide := d.entry(t, 0)
	deliverPutEntry(t, step, wide)
	d.measure(t, step, []everyRow{f.toHost.reads(everyWAN), f.toInternet.drops(holdStatOutBlock)})
	deliverTakeEntry(t, step, wide)
	if err := netlink.RuleDel(d.steerRule()); err != nil {
		t.Fatalf("%s: remove the routing rule: %v", step, err)
	}

	step = f.name + ", 6: the entry is there, and the SA sets no mark"
	deliverPutEntry(t, step, lan)
	d.setMark(t, step, nil)
	d.measure(t, step, []everyRow{blocked})
	d.record(t, step, [...]string{"0x0", deliverUnseen, deliverUnseen})

	step = f.name + ", 7: after a rekey of an SA with the mark"
	d.setMark(t, step+", before it", deliverMarkOnly())
	d.adopt(t, hubRekey(t, step, d.sa, d.child, deliverRekeySPI, slogutil.DiscardLogger()))
	if got := d.readMark(t, step); got != nil {
		t.Errorf("%s: the new SA sets the mark %s, and Ze wrote none", step, got)
	}
	d.measure(t, step, []everyRow{blocked})

	step = f.name + ", 8: the rekeyed SA gets the mark too"
	d.setMark(t, step, deliverMarkOnly())
	d.measure(t, step, []everyRow{f.toHost.works(everyLAN)})

	step = f.name + ", 9: after a move of the SA with the mark"
	d.move(t)
	outlived := d.readMark(t, step) != nil
	d.deliversMoved(t, step)
	if outlived {
		return
	}
	t.Errorf("%s: the moved SA sets no mark any more", step)
	step = f.name + ", 10: the moved SA gets the mark again"
	d.setMark(t, step, deliverMarkOnly())
	d.deliversMoved(t, step)
}

// dropWANToLAN adds what a firewall term of an operator on `hook forward` does: it drops what
// enters by the WAN for the LAN, and counts it.
func (d *deliverLab) dropWANToLAN(t *testing.T) (*nftables.Table, *nftables.Chain) {
	t.Helper()
	conn := espPolNFT(t, d.nft)
	table := conn.AddTable(&nftables.Table{Family: nftables.TableFamilyINet, Name: deliverNFTTable})
	chain := conn.AddChain(&nftables.Chain{
		Name: "forward", Table: table, Type: nftables.ChainTypeFilter,
		Hooknum: nftables.ChainHookForward, Priority: nftables.ChainPriorityFilter,
	})
	wan := uint32(espPolLink(t, espPolZeLink).Attrs().Index)
	conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: append(d.family.toLAN(t),
		&expr.Meta{Key: expr.MetaKeyIIF, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: binary.NativeEndian.AppendUint32(nil, wan)},
		&expr.Counter{},
		&expr.Verdict{Kind: expr.VerdictDrop},
	)})
	if err := conn.Flush(); err != nil {
		t.Fatalf("add the firewall rule: %v", err)
	}
	return table, chain
}

// TestWorkaroundsForTheAnswersToTheLAN measures what an operator can write today against the
// defect of plan/release/fixes/spec-ipsec-route-based-replies-reach-the-lan.md, in IPv4 and IPv6.
//
// VALIDATES: under `unmatched discard`, a `bypass` with `direction out` from every address to the
// LAN lets the answers of a route-based tunnel arrive, and also a forged packet from the WAN. A
// firewall rule on the forward hook, which drops what enters by the WAN for the LAN, stops the
// forged packet and leaves the answers alone.
// PREVENTS: a guide that names a workaround which opens the LAN, or which does not work.
//
// Method: the lab of TestMarkedTunnelPacketsReachTheLAN, with no mark and no entry by hand. The
// `bypass` goes through the producers of Ze. The firewall rule is written with the nftables
// library and not with the firewall of Ze, and its counter shows that it dropped the packet.
//
//ze:guest-root
func TestWorkaroundsForTheAnswersToTheLAN(t *testing.T) {
	const answers = "answers-to-the-lan"
	for i := range deliverFamilies {
		f := &deliverFamilies[i]
		t.Run(f.name, func(t *testing.T) {
			d := newDeliverLab(t, f, map[string]ipsec.SPDPolicy{
				answers: everyBypass(t, answers, everyAnswersRank, ipsec.SPDDirOut, f.every, f.lan),
			})
			through := []everyRow{f.toHost.works(everyLAN), f.fromHost.works(everyTunnel), f.fromZe.reads(everyLAN)}
			d.measure(t, f.name+", the bypass alone", append(slices.Clone(through), f.forged.reads(everyLAN)))

			step := f.name + ", the bypass and the firewall rule"
			table, chain := d.dropWANToLAN(t)
			d.measure(t, step, through)
			if n := espPolDropped(t, d.nft, table, chain); n != 0 {
				t.Errorf("%s: the firewall rule dropped %d packets that are not forged", step, n)
			}
			// The firewall drops it, so no counter of XFRM has to rise.
			d.measure(t, step, []everyRow{f.forged.drops("")})
			n := espPolDropped(t, d.nft, table, chain)
			t.Logf("%s: the firewall rule dropped %d forged packets", step, n)
			if n != 1 {
				t.Errorf("%s: the firewall rule dropped %d packets, want the forged one alone", step, n)
			}
		})
	}
}
