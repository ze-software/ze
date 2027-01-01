// VALIDATES: nothing by itself. It holds the stand-in for VPP that the takeover tests share,
// and the answers about bindings that the older fakes of this package lack.
// PREVENTS: a takeover test that passes because its VPP is kinder than the real one. The
// rules below are those of the Facts in docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/feature"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// bindingAnswers answers the two questions about a binding for a fake that only counts
// messages: each interface that was bound and not unbound is listed, and judged.
type bindingAnswers struct{ bound []uint32 }

func (a *bindingAnswers) apply(msg api.Message) {
	m, ok := msg.(*ipsec.IpsecInterfaceAddDelSpd)
	if !ok {
		return
	}
	swIfIndex := uint32(m.SwIfIndex)
	a.bound = slices.DeleteFunc(a.bound, func(have uint32) bool { return have == swIfIndex })
	if m.IsAdd {
		a.bound = append(a.bound, swIfIndex)
	}
}

func (a *bindingAnswers) feature(msg api.Message) (api.RequestCtx, bool) {
	m, ok := msg.(*feature.FeatureIsEnabled)
	if !ok {
		return nil, false
	}
	return featureAnswer{on: slices.Contains(a.bound, uint32(m.SwIfIndex))}, true
}

func (a *bindingAnswers) dump(msg api.Message) (api.MultiRequestCtx, bool) {
	if _, ok := msg.(*ipsec.IpsecSpdInterfaceDump); !ok {
		return nil, false
	}
	return interfaceDump(a.bound), true
}

func interfaceDump(bound []uint32) *capturedMulti {
	answer := &capturedMulti{}
	for _, swIfIndex := range bound {
		answer.fills = append(answer.fills, func(reply api.Message) {
			details, ok := reply.(*ipsec.IpsecSpdInterfaceDetails)
			if !ok {
				panic("an ipsec_spd_interface_dump reply must be ipsec_spd_interface_details")
			}
			details.SwIfIndex = interface_types.InterfaceIndex(swIfIndex)
		})
	}
	return answer
}

type featureAnswer struct {
	on  bool
	err error
}

func (a featureAnswer) ReceiveReply(reply api.Message) error {
	answer, ok := reply.(*feature.FeatureIsEnabledReply)
	if !ok {
		return errors.New("feature_is_enabled is answered with its own reply")
	}
	answer.IsEnabled = a.on
	return a.err
}

// bindingChannel gives a capturingChannel the answers about bindings.
type bindingChannel struct {
	*capturingChannel
	bindings bindingAnswers
}

func (c *bindingChannel) SendRequest(msg api.Message) api.RequestCtx {
	if answer, asked := c.bindings.feature(msg); asked {
		return answer
	}
	answer := c.capturingChannel.SendRequest(msg)
	if captured, ok := answer.(capturedRequest); ok && captured.retval == 0 {
		c.bindings.apply(msg)
	}
	return answer
}

func (c *bindingChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if answer, asked := c.bindings.dump(msg); asked {
		return answer
	}
	return c.capturingChannel.SendMultiRequest(msg)
}

// standInSA is one SA. refs counts its creator and each tunnel entry that names it.
type standInSA struct {
	entry ipsec_types.IpsecSadEntryV3
	refs  int
}

// standInVPP outlives the backends that talk to it, as VPP outlives ze. It embeds
// capturingChannel for the methods of a channel that no test of the takeover uses.
type standInVPP struct {
	capturingChannel
	t       *testing.T
	entries []ipsec_types.IpsecSpdEntryV2
	sas     map[uint32]*standInSA
	bound   map[uint32]uint32
	// dead are the interfaces that were made again: VPP lists the binding and judges nothing.
	dead map[uint32]bool
	// changes are the messages that changed something, and refuses the answer to one that
	// must not.
	changes []api.Message
	refuses func(api.Message) int32
	// silent makes VPP give no answer to one question.
	silent func(api.Message) bool
	// loses makes VPP carry a message out and its answer get lost.
	loses func(api.Message) bool
	// check runs after each change.
	check func()
	// killAfter ends the client after that many more changes, when it is above 0.
	killAfter int
}

// errKilled ends a backend in the middle of its work (standInVPP.killAfter).
var errKilled = errors.New("the client is gone")

func newStandInVPP(t *testing.T) *standInVPP {
	t.Helper()
	return &standInVPP{t: t, sas: map[uint32]*standInSA{}, bound: map[uint32]uint32{}, dead: map[uint32]bool{}}
}

// standInBackend answers a new ze beside v. Interface "wan0" is number 3 and "wan1" 4.
func standInBackend(v *standInVPP) *vppBackend {
	return &vppBackend{
		ch: v, log: slogutil.DiscardLogger(),
		resolveVPPIndex: func(name string) (uint32, error) {
			switch name {
			case "wan0":
				return 3, nil
			case "wan1":
				return 4, nil
			}
			return 0, errors.New("no interface " + name)
		},
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
		},
	}
}

// The features that judge packets by the SPD, and the arc of each.
var standInFeatureArcs = map[string]string{
	"ipsec4-input-feature":  "ip4-unicast",
	"ipsec6-input-feature":  "ip6-unicast",
	"ipsec4-output-feature": "ip4-output",
	"ipsec6-output-feature": "ip6-output",
}

func (v *standInVPP) SendRequest(msg api.Message) api.RequestCtx {
	if ask, ok := msg.(*feature.FeatureIsEnabled); ok {
		if v.silent != nil && v.silent(msg) {
			return featureAnswer{err: errors.New("no answer")}
		}
		// VPP answers yes for a name that it does not know, so a wrong name would pass unseen.
		if arc, known := standInFeatureArcs[ask.FeatureName]; !known || arc != ask.ArcName {
			v.t.Errorf("Ze asks about feature %q on arc %q, which IPsec does not have", ask.FeatureName, ask.ArcName)
		}
		swIfIndex := uint32(ask.SwIfIndex)
		_, listed := v.bound[swIfIndex]
		outbound := ask.ArcName == "ip4-output" || ask.ArcName == "ip6-output"
		// The false yes: VPP answers it for an interface that never had an SPD.
		return featureAnswer{on: !v.dead[swIfIndex] && (listed || outbound)}
	}
	if v.killAfter < 0 {
		return errRequestCtx{err: errKilled}
	}
	retval := int32(0)
	if v.refuses != nil {
		retval = v.refuses(msg)
	}
	if retval == 0 {
		retval = v.change(msg)
	}
	if retval != 0 {
		return capturedRequest{retval: retval}
	}
	v.changes = append(v.changes, msg)
	if v.check != nil {
		v.check()
	}
	if v.killAfter > 0 {
		v.killAfter--
		if v.killAfter == 0 {
			v.killAfter = -1
		}
	}
	if v.loses != nil && v.loses(msg) {
		return errRequestCtx{err: errors.New("no answer in time")}
	}
	return capturedRequest{}
}

func (v *standInVPP) change(msg api.Message) int32 {
	switch m := msg.(type) {
	case *ipsec.IpsecSpdAddDel:
		held := slices.Contains(v.spds, m.SpdID)
		if m.IsAdd {
			if held {
				return int32(api.ENTRY_ALREADY_EXISTS)
			}
			v.spds = append(v.spds, m.SpdID)
			return 0
		}
		if !held {
			return int32(api.NO_SUCH_ENTRY)
		}
		v.spds = slices.DeleteFunc(v.spds, func(id uint32) bool { return id == m.SpdID })
		for swIfIndex, id := range v.bound {
			if id == m.SpdID {
				delete(v.bound, swIfIndex)
			}
		}
		// The SA that an entry named keeps the reference of that entry.
		v.entries = slices.DeleteFunc(v.entries, func(e ipsec_types.IpsecSpdEntryV2) bool { return e.SpdID == m.SpdID })
	case *ipsec.IpsecInterfaceAddDelSpd:
		swIfIndex := uint32(m.SwIfIndex)
		if m.IsAdd {
			if _, listed := v.bound[swIfIndex]; listed {
				return int32(api.SYSCALL_ERROR_2)
			}
			v.bound[swIfIndex] = m.SpdID
			delete(v.dead, swIfIndex)
			return 0
		}
		if v.bound[swIfIndex] != m.SpdID {
			v.t.Errorf("an unbind names SPD %d, and interface %d has %d", m.SpdID, swIfIndex, v.bound[swIfIndex])
		}
		delete(v.bound, swIfIndex)
	case *ipsec.IpsecSpdEntryAddDelV2:
		return v.changeEntry(m)
	case *ipsec.IpsecSadEntryAddDelV3:
		held := v.sas[m.Entry.SadID]
		if m.IsAdd {
			if held != nil {
				return int32(api.ENTRY_ALREADY_EXISTS)
			}
			v.sas[m.Entry.SadID] = &standInSA{entry: m.Entry, refs: 1}
			return 0
		}
		if held == nil {
			return int32(api.NO_SUCH_ENTRY)
		}
		for i := range v.entries {
			if v.entries[i].Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT && v.entries[i].SaID == m.Entry.SadID {
				v.t.Errorf("SA %d got a delete while an entry of SPD %d names it", m.Entry.SadID, v.entries[i].SpdID)
			}
		}
		v.release(m.Entry.SadID)
	}
	return 0
}

func (v *standInVPP) changeEntry(m *ipsec.IpsecSpdEntryAddDelV2) int32 {
	protects := m.Entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT
	if m.IsAdd {
		if protects {
			if v.sas[m.Entry.SaID] == nil {
				return int32(api.SYSCALL_ERROR_1)
			}
			v.sas[m.Entry.SaID].refs++
		}
		v.entries = append(v.entries, m.Entry)
		return 0
	}
	at := slices.Index(v.entries, m.Entry)
	if at < 0 {
		return int32(api.NO_SUCH_ENTRY)
	}
	v.entries = slices.Delete(v.entries, at, at+1)
	if protects {
		v.release(m.Entry.SaID)
	}
	return 0
}

func (v *standInVPP) release(id uint32) {
	sa := v.sas[id]
	if sa == nil {
		return
	}
	sa.refs--
	if sa.refs == 0 {
		delete(v.sas, id)
	}
}

func (v *standInVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if v.killAfter < 0 {
		return &capturedMulti{err: errKilled}
	}
	if v.silent != nil && v.silent(msg) {
		return &capturedMulti{err: errors.New("no answer")}
	}
	answer := &capturedMulti{}
	switch m := msg.(type) {
	case *ipsec.IpsecSpdInterfaceDump:
		var bound []uint32
		for swIfIndex := range v.bound {
			bound = append(bound, swIfIndex)
		}
		return interfaceDump(bound)
	case *ipsec.IpsecSpdsDump:
		for _, id := range v.spds {
			answer.fills = append(answer.fills, func(reply api.Message) {
				if details, ok := reply.(*ipsec.IpsecSpdsDetails); ok {
					details.SpdID = id
				}
			})
		}
	case *ipsec.IpsecSpdDump:
		for _, entry := range v.entries {
			if entry.SpdID != m.SpdID {
				continue
			}
			// VPP drops the address family.
			dumped := ipsec_types.IpsecSpdEntry(vppSPDEntryAsDumped(entry))
			answer.fills = append(answer.fills, func(reply api.Message) {
				if details, ok := reply.(*ipsec.IpsecSpdDetails); ok {
					details.Entry = dumped
				}
			})
		}
	case *ipsec.IpsecSaV3Dump, *ipsec.IpsecSaV5Dump:
		for id, sa := range v.sas {
			answer.fills = append(answer.fills, func(reply api.Message) {
				switch details := reply.(type) {
				case *ipsec.IpsecSaV3Details:
					details.Entry.SadID = id
				case *ipsec.IpsecSaV5Details:
					details.Entry.SadID = id
					details.Entry.Flags = sa.entry.Flags
					details.Entry.Tunnel = sa.entry.Tunnel
				}
			})
		}
	default:
		v.t.Fatalf("the stand-in has no answer to %s", msg.GetMessageName())
	}
	return answer
}

// addSA puts an SA in that no client of the test made.
func (v *standInVPP) addSA(id uint32) {
	v.sas[id] = &standInSA{entry: ipsec_types.IpsecSadEntryV3{SadID: id}, refs: 1}
}

// standInPacket is one packet in clear on the WAN interface, by its two ends.
type standInPacket struct {
	out      bool
	src, dst string
	proto    uint8
}

// judge answers what VPP does with p on interface swIfIndex: the entry of the highest
// priority decides. Of two with the same one, outbound the one added last, and inbound the one
// that drops.
func (v *standInVPP) judge(swIfIndex uint32, p standInPacket) string {
	spdID, listed := v.bound[swIfIndex]
	if !listed || v.dead[swIfIndex] {
		return "not judged"
	}
	local, remote := p.src, p.dst
	if !p.out {
		local, remote = p.dst, p.src
	}
	var best *ipsec_types.IpsecSpdEntryV2
	for i := range v.entries {
		entry := &v.entries[i]
		if entry.SpdID != spdID || entry.IsOutbound != p.out {
			continue
		}
		if entry.Protocol != vppAnyProtocol && entry.Protocol != p.proto {
			continue
		}
		if !inStandInRange(local, entry.LocalAddressStart, entry.LocalAddressStop) || !inStandInRange(remote, entry.RemoteAddressStart, entry.RemoteAddressStop) {
			continue
		}
		switch {
		case best == nil, entry.Priority > best.Priority:
			best = entry
		case entry.Priority == best.Priority && (p.out || entry.Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD):
			best = entry
		}
	}
	if best == nil {
		return "no match"
	}
	return vppActionWord(best.Policy)
}

func inStandInRange(ip string, start, stop ip_types.Address) bool {
	addr := netip.MustParseAddr(ip)
	first, _ := netip.AddrFromSlice(vppAddressBytes(start))
	last, _ := netip.AddrFromSlice(vppAddressBytes(stop))
	return addr.BitLen() == first.BitLen() && first.Compare(addr) <= 0 && addr.Compare(last) <= 0
}

// count answers how many entries of Ze's SPD match.
func (v *standInVPP) count(match func(*ipsec_types.IpsecSpdEntryV2) bool) int {
	n := 0
	for i := range v.entries {
		if v.entries[i].SpdID == VPPSPDID && match(&v.entries[i]) {
			n++
		}
	}
	return n
}

func isTunnelEntry(e *ipsec_types.IpsecSpdEntryV2) bool {
	return e.Policy == ipsec_types.IPSEC_API_SPD_ACTION_PROTECT
}

// standInDropOrder is the order of each operator entry that drops in the takeover tests. No
// peer of them has it as its rank, so it tells such an entry from a hold.
const standInDropOrder = 3500

// isHoldEntry names the entries that drop and are neither a final nor an operator entry.
func isHoldEntry(e *ipsec_types.IpsecSpdEntryV2) bool {
	if e.Policy != ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
		return false
	}
	return !isVPPFinalEntry(e) && e.Priority != vppPriority(standInDropOrder)
}

func standInNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	_, prefix, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	return prefix
}

// standInPeer is a peer with one selector, in and out.
func standInPeer(t *testing.T, name, address string, priority int, local, remote string) HeldPeer {
	t.Helper()
	peer := HeldPeer{Name: name}
	if address != "" {
		peer.Remote = netip.MustParseAddr(address)
	}
	l, r := standInNet(t, local), standInNet(t, remote)
	peer.Policies = []SPParams{
		{Dir: SADirOut, Src: l, Dst: r, Priority: priority},
		{Dir: SADirIn, Src: r, Dst: l, Priority: priority},
	}
	return peer
}

// standInTunnel brings the tunnel of a peer up on b, as the engine does, and answers its
// policies.
func standInTunnel(t *testing.T, b *vppBackend, address string, spi uint32, priority int, local, remote string) []SPParams {
	t.Helper()
	sas := []SAParams{
		testSA(spi, address, "192.0.2.1", SADirIn),
		testSA(spi+1, "192.0.2.1", address, SADirOut),
	}
	for i := range sas {
		if err := b.InstallSA(sas[i]); err != nil {
			t.Fatalf("SA: %v", err)
		}
	}
	in := testProtectSP(remote, local, address, "192.0.2.1", SADirIn, spi)
	out := testProtectSP(local, remote, "192.0.2.1", address, SADirOut, spi+1)
	in.Priority, out.Priority = priority, priority
	policies := []SPParams{in, out}
	for i := range policies {
		if err := b.InstallPolicy(policies[i]); err != nil {
			t.Fatalf("tunnel entry: %v", err)
		}
	}
	return policies
}

// standInOperator is an operator entry that lets one direction pass.
func standInOperator(t *testing.T, order int, src, dst string, proto uint8) SPParams {
	t.Helper()
	return SPParams{Dir: SADirOut, Src: standInNet(t, src), Dst: standInNet(t, dst), UpperProto: proto,
		Action: SPActionBypass, Role: PolicyRoleOperator, Priority: order}
}

// standInDrop is the operator entry that drops everything one direction has left.
func standInDrop(t *testing.T) SPParams {
	t.Helper()
	drop := standInOperator(t, standInDropOrder, "0.0.0.0/0", "0.0.0.0/0", 0)
	drop.Action = SPActionDiscard
	return drop
}

// standInStart is what the engine asks for at a start, up to the peers. It answers the first
// refusal that makes the takeover wait.
func standInStart(t *testing.T, b *vppBackend, wan string, finals SPAction, peers []HeldPeer, operator ...SPParams) (OldRules, error) {
	t.Helper()
	bindErr, _ := b.BindPolicyInterface(wan, testFinals(t, finals), true)
	if _, err := b.HoldTunnels(peers, operator); err != nil {
		return OldRules{}, errors.Join(bindErr, err)
	}
	for i := range operator {
		if err := b.InstallPolicy(operator[i]); err != nil {
			return OldRules{}, err
		}
	}
	outcome := b.SettleOldRules()
	return outcome, errors.Join(bindErr, b.ReleaseOldInterfaces())
}

// leaveBehind puts the rules of a ze in v that is then gone: the final entries, operator
// entries, and one tunnel to 198.51.100.1 for 10.1.0.0/24 and 10.2.0.0/24 at priority.
func leaveBehind(t *testing.T, v *standInVPP, finals SPAction, priority int, operator ...SPParams) {
	t.Helper()
	b := standInBackend(v)
	if _, err := standInStart(t, b, "wan0", finals, nil, operator...); err != nil {
		t.Fatalf("the first ze: %v", err)
	}
	standInTunnel(t, b, "198.51.100.1", 0x100, priority, "10.1.0.0/24", "10.2.0.0/24")
	v.changes = nil
}

// The traffic of that tunnel.
var standInProtected = []standInPacket{
	{out: true, src: "10.1.0.5", dst: "10.2.0.5", proto: 1},
	{out: false, src: "10.2.0.5", dst: "10.1.0.5", proto: 1},
}

// neverClear fails the test when a change lets a packet of packets pass in the clear.
func (v *standInVPP) neverClear(swIfIndex uint32, packets []standInPacket) {
	v.check = func() {
		v.t.Helper()
		for _, p := range packets {
			switch got := v.judge(swIfIndex, p); got {
			case "protect", "discard":
			default:
				v.t.Errorf("after change %d (%T): %+v meets %q", len(v.changes), v.changes[len(v.changes)-1], p, got)
			}
		}
	}
}
