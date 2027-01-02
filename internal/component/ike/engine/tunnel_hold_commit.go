// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: what a commit says
// Related: tunnel_hold.go -- trafficOf and tunnelHolds, the traffic these judgements read
// Related: discard_between_tunnels.go -- discardJudge, and a discard that stands between two tunnels
// Related: spd_order.go -- spdOrderRefusals, which runs deliveredDiscardRefusals at every commit door
// Related: register.go -- OnConfigVerifyWithContext, which answers tunnelWarnings, and the ipsec-tunnel-unnamed check
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the order of the SPD entries

package engine

import (
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The codes of the warnings of an accepted commit. The unnamed tunnel has the code of its
// doctor check (codeDoctorIPsecTunnelUnnamed).
const (
	warnCodeDiscardDelivered = "ipsec-discard-drops-delivered"
	warnCodePeerCoversLocal  = "ipsec-peer-covers-local-network"
)

// namedPeer is one policy-based peer with what the configuration sends through its tunnel.
type namedPeer struct {
	name    string
	peer    ipsec.SiteToSitePeer
	traffic []peerTraffic
	// brought and carried have what the tunnel brings and what goes into it, one of each for
	// each of traffic.
	brought, carried []dataplane.SPParams
}

func (p *namedPeer) rank() int { return int(p.peer.PolicyPriority) }

// unnamed reports whether a selector of the peer does not tell which hosts are behind its
// tunnel.
func (p *namedPeer) unnamed() bool {
	return slices.ContainsFunc(p.traffic, func(t peerTraffic) bool { return !t.named })
}

// policyBasedPeers answers the policy-based peers of cfg by name. VPP answers none: it has
// no delivery entry and no hold, so none of the judgements below applies there.
func policyBasedPeers(cfg *ipsec.IPsecConfig) []*namedPeer {
	if cfg.Backend == backendVPP {
		return nil
	}
	var out []*namedPeer
	for _, name := range slices.Sorted(maps.Keys(cfg.Peers)) {
		p := &namedPeer{name: name, peer: cfg.Peers[name]}
		p.traffic = trafficOf(cfg, &p.peer)
		for i := range p.traffic {
			p.brought, p.carried = append(p.brought, p.traffic[i].delivered()), append(p.carried, p.traffic[i].outbound())
		}
		if len(p.traffic) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// deliveredDiscard is an operator discard that stops packets a tunnel brought before they
// reach the hosts behind this router: it is tried after the tunnels and before the
// delivery entry of the peer.
type deliveredDiscard struct {
	entry string
	order uint32
	peer  *namedPeer
	// brought is the traffic of the peer that the discard meets.
	brought peerTraffic
	// reorder is the commands for an order before every tunnel that brings or takes packets
	// that the entry names.
	reorder string
}

// deliveredDiscards answers each pair of a discard and a peer, once. A discard of an order
// before the peer is the operator's choice. One for which a hold names every packet is not
// judged here, because that traffic belongs to a tunnel and not to the hosts behind this
// router. outrankedDiscardWarnings judges it when it is what two tunnels exchange.
func deliveredDiscards(cfg *ipsec.IPsecConfig, judge *discardJudge) []deliveredDiscard {
	var out []deliveredDiscard
	peers := policyBasedPeers(cfg)
	holds := tunnelHolds(cfg)
	for _, entry := range slices.Sorted(maps.Keys(cfg.Policies)) {
		policy := cfg.Policies[entry]
		if policy.Action != dataplane.SPActionDiscard {
			continue
		}
		halves := spdPolicyParams(policy)
		halves = slices.DeleteFunc(halves, func(sp dataplane.SPParams) bool {
			if sp.Dir != dataplane.SADirOut {
				return true
			}
			return slices.ContainsFunc(holds, func(hold dataplane.SPParams) bool { return selectorCovers(&hold, &sp) })
		})
		var reorder string
		for _, peer := range peers {
			if policy.Order <= peer.peer.PolicyPriority {
				continue
			}
			for i := range peer.traffic {
				if !meetsAny(peer.brought[i], halves) {
					continue
				}
				if reorder == "" {
					reorder = judge.reorder(entry, judge.meeting(forwardedHalves(policy)))
				}
				out = append(out, deliveredDiscard{entry: entry, order: policy.Order, peer: peer, brought: peer.traffic[i], reorder: reorder})
				break
			}
		}
	}
	return out
}

// meetsAny reports whether one packet can match sp and one of others. It compares no
// direction, so the caller hands it the policies of the lookup that it asks about.
func meetsAny(sp dataplane.SPParams, others []dataplane.SPParams) bool {
	for i := range others {
		if selectorsMeet(&sp, &others[i]) {
			return true
		}
	}
	return false
}

// selectorsMeet reports whether one packet can match both, by the rule of
// dataplane.PolicySelectorsOverlap for two selectors at if_id 0. It compares no direction, and
// it builds no text, because a commit asks it for each discard and each tunnel.
func selectorsMeet(a, b *dataplane.SPParams) bool {
	apart := func(a, b dataplane.PortMatch) bool { return (a.Port^b.Port)&a.Mask&b.Mask != 0 }
	meet := func(a, b *net.IPNet) bool { return netCovers(a, b) || netCovers(b, a) }
	switch {
	case a.UpperProto != 0 && b.UpperProto != 0 && a.UpperProto != b.UpperProto:
		return false
	case apart(a.SrcPort, b.SrcPort), apart(a.DstPort, b.DstPort):
		return false
	default:
		return meet(a.Src, b.Src) && meet(a.Dst, b.Dst)
	}
}

// coversAny reports whether one of outer matches each packet that inner matches.
func coversAny(outer []dataplane.SPParams, inner *dataplane.SPParams) bool {
	return slices.ContainsFunc(outer, func(sp dataplane.SPParams) bool { return selectorCovers(&sp, inner) })
}

// selectorCovers reports whether each packet that inner matches matches outer too. Both are
// at if_id 0 and in one direction.
func selectorCovers(outer, inner *dataplane.SPParams) bool {
	if outer.UpperProto != 0 && outer.UpperProto != inner.UpperProto {
		return false
	}
	if !outer.SrcPort.IsAny() && outer.SrcPort != inner.SrcPort {
		return false
	}
	if !outer.DstPort.IsAny() && outer.DstPort != inner.DstPort {
		return false
	}
	return netCovers(outer.Src, inner.Src) && netCovers(outer.Dst, inner.Dst)
}

// netCovers reports whether inner is a part of outer, or the same prefix.
func netCovers(outer, inner *net.IPNet) bool {
	outerBits, outerSize := outer.Mask.Size()
	innerBits, innerSize := inner.Mask.Size()
	if outerSize != innerSize {
		return false
	}
	return outerBits <= innerBits && outer.Contains(inner.IP)
}

// problem and fix are the two lines that the refusal and the warning about d share.
func (d *deliveredDiscard) problem() string {
	return "vpn ipsec policy " + d.entry + " (discard, order " + strconv.Itoa(int(d.order)) +
		") drops packets that the tunnel of site-to-site peer " + d.peer.name + " brings"
}

func (d *deliveredDiscard) why() string {
	return "The policy-priority of " + d.peer.name + " is " + strconv.Itoa(int(d.peer.peer.PolicyPriority)) +
		", so packets from " + ipNetText(d.brought.remote) + " to " + ipNetText(d.brought.local) +
		" arrive through its tunnel. On their way to the hosts behind this router they then meet the discard"
}

func (d *deliveredDiscard) fix() string {
	return "set vpn ipsec policy " + d.entry + " local prefix <the networks behind this router alone>, or, to drop these packets on purpose, " +
		d.reorder + " (which also stops what the entry names and this router or its hosts send into that tunnel or another one)"
}

// orderBefore answers an order that Ze tries before the peer name, and the step that makes
// room for it when the peer has the first rank, 1.
func orderBefore(name string, priority uint32) (order string, steps []string) {
	if priority > 1 {
		return strconv.Itoa(int(priority) - 1), nil
	}
	return "2", []string{"set vpn ipsec site-to-site peer " + name + " policy-priority 3"}
}

// namesShown is how many peers a warning names before it counts the others.
const namesShown = 3

// fewNames lists names, or the first of them and the count of the others.
func fewNames(names []string) string {
	if len(names) <= namesShown+1 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:namesShown], ", ") + " and " + strconv.Itoa(len(names)-namesShown) + " more"
}

// deliveredDiscardRefusals answers the refusal of each discard that drops what the tunnel of
// a peer brings, when the configuration names the networks of that peer.
func deliveredDiscardRefusals(cfg *ipsec.IPsecConfig, judge *discardJudge) []*opererr.Error {
	var refusals []*opererr.Error
	for _, d := range deliveredDiscards(cfg, judge) {
		if d.peer.unnamed() {
			continue
		}
		refusals = append(refusals, opererr.New(d.problem(), d.why(), d.fix()))
	}
	return refusals
}

// tunnelWarnings answers what an accepted commit tells the operator about the holds and about
// the order of a discard. Each warning is of severity info: the commit goes in.
func tunnelWarnings(cfg *ipsec.IPsecConfig) []rpc.VerifyWarning {
	var warnings []rpc.VerifyWarning
	judge := newDiscardJudge(cfg)
	warned := make(map[string]struct{})
	for _, d := range deliveredDiscards(cfg, judge) {
		if !d.peer.unnamed() {
			continue
		}
		// The order that the first warning names is before every tunnel, so one is enough.
		if _, done := warned[d.entry]; done {
			continue
		}
		warned[d.entry] = struct{}{}
		warnings = append(warnings, rpc.VerifyWarning{
			Code: warnCodeDiscardDelivered, Severity: rpc.VerifyWarningSeverityInfo,
			Subject: "vpn ipsec policy " + d.entry,
			Message: d.problem() + ". " + d.why() + ".", Fix: d.fix(),
		})
	}
	warnings = append(warnings, outrankedDiscardWarnings(cfg, judge, warned)...)
	warnings = append(warnings, coveredLocalWarnings(cfg)...)
	return append(warnings, unnamedTunnelWarnings(cfg)...)
}

// coveredSpoke is a spoke whose packets for a local network go into the tunnel of another
// peer, the head office.
type coveredSpoke struct {
	*namedPeer
	// network is the covered part of what the spoke sends through this router.
	network dataplane.SPParams
	// headNamed says that the head office names its networks. One that does not has no hold,
	// so it takes the packets only while its tunnel is up.
	headNamed bool
}

// coveredLocalWarnings warns about each head office: a peer whose tunnel, or hold, keeps
// spokes away from a network of this router. The remote side of the head office covers that
// network, so what a spoke sends there goes to the head office. It is one warning for each
// head office, however many spokes it has.
//
// It says so only when the head office's remote side covers the spoke's own network too: a
// hub with one selector for each pair of spokes means what it says.
func coveredLocalWarnings(cfg *ipsec.IPsecConfig) []rpc.VerifyWarning {
	var warnings []rpc.VerifyWarning
	peers := policyBasedPeers(cfg)
	for _, head := range peers {
		var spokes []*coveredSpoke
		for _, spoke := range peers {
			if head == spoke {
				continue
			}
			if covered := coveredLocal(cfg, head, spoke); covered != nil {
				spokes = append(spokes, covered)
			}
		}
		if len(spokes) > 0 {
			warnings = append(warnings, coveredLocalWarning(head, spokes))
		}
	}
	return warnings
}

// coveredLocal answers the first selector from spoke to a local network that the traffic of
// head covers, or nil when there is none, or when a bypass of the operator passes it.
func coveredLocal(cfg *ipsec.IPsecConfig, head, spoke *namedPeer) *coveredSpoke {
	for i := range head.traffic {
		covering := head.traffic[i].outbound()
		for j := range spoke.traffic {
			// Nothing says what an unnamed spoke sends.
			if !spoke.traffic[j].named {
				continue
			}
			if !netCovers(head.traffic[i].remote, spoke.traffic[j].remote) {
				continue
			}
			brought := spoke.traffic[j].delivered()
			if !netCovers(covering.Src, brought.Src) {
				continue
			}
			if !dataplane.PolicySelectorsOverlap(covering, brought) {
				continue
			}
			// The part of the spoke's local side that the head office covers.
			if netCovers(brought.Dst, covering.Dst) {
				brought.Dst = covering.Dst
			}
			if passedBefore(cfg, &brought, head, spoke) {
				continue
			}
			return &coveredSpoke{namedPeer: spoke, network: brought, headNamed: head.traffic[i].named}
		}
	}
	// refuse-by-default: guards coveredLocalWarnings -- no network of this router is covered, so there is nothing to warn about
	return nil
}

// passedBefore reports whether the operator passes traffic from spoke before head takes it:
// a bypass in the out direction with an order before head, and a spoke that ranks before
// head, whose inbound entry would drop the packet first. The bypass can name a part of the
// traffic, because only the operator knows which network is behind this router.
func passedBefore(cfg *ipsec.IPsecConfig, brought *dataplane.SPParams, head, spoke *namedPeer) bool {
	if spoke.peer.PolicyPriority >= head.peer.PolicyPriority {
		return false
	}
	for name := range cfg.Policies {
		policy := cfg.Policies[name]
		if policy.Action != dataplane.SPActionBypass {
			continue
		}
		if policy.Order >= head.peer.PolicyPriority {
			continue
		}
		out := slices.DeleteFunc(spdPolicyParams(policy), func(sp dataplane.SPParams) bool { return sp.Dir != dataplane.SADirOut })
		if meetsAny(*brought, out) {
			return true
		}
	}
	return false
}

// coveredLocalWarning is the warning about head. Its commands are those for the first spoke.
// They name no prefix for the network behind this router: Ze knows only the part of two
// selectors that overlaps, and a bypass of that can cover the network of another tunnel.
func coveredLocalWarning(head *namedPeer, spokes []*coveredSpoke) rpc.VerifyWarning {
	first := spokes[0]
	names := make([]string, 0, len(spokes))
	for _, spoke := range spokes {
		names = append(names, spoke.name)
	}
	who := "What site-to-site peer " + first.name + " sends to " + ipNetText(first.network.Dst)
	if len(spokes) > 1 {
		who = "What site-to-site peers " + fewNames(names) + " send to networks behind this router"
	}
	what := " goes into the tunnel of " + head.name + ", and is dropped while that is down, because the remote side of " + head.name +
		" covers it. So a network there that is behind this router is not reached."
	if !first.headNamed {
		what = " goes into the tunnel of " + head.name + " while it is up, because " + head.name +
			" does not say which networks are behind it. So a network there that is behind this router is not reached then."
	}

	before, steps := orderBefore(head.name, head.peer.PolicyPriority)
	entry := "set vpn ipsec policy " + first.name + "-to-local "
	steps = append(steps,
		entry+"action bypass",
		entry+"direction out",
		entry+"local prefix "+ipNetText(first.network.Src),
		entry+"remote prefix <the network behind this router>",
		entry+"order "+before)
	if !head.peer.SkipICMPErrorCheck {
		steps = append(steps, "set vpn ipsec site-to-site peer "+head.name+" icmp-error-check false")
	}
	if first.peer.PolicyPriority >= head.peer.PolicyPriority {
		steps = append(steps, "set vpn ipsec site-to-site peer "+first.name+" policy-priority "+before)
	}
	fix := "if a network there is behind this router: " + strings.Join(steps, "; ") +
		" (the remote prefix must not cover the network of another tunnel, because the entry passes its traffic in the clear)"
	if len(spokes) > 1 {
		fix += "; the same for each other peer that has to reach it"
	}
	return rpc.VerifyWarning{
		Code: warnCodePeerCoversLocal, Severity: rpc.VerifyWarningSeverityInfo,
		Subject: "vpn ipsec site-to-site peer " + head.name,
		Message: who + what, Fix: fix,
	}
}

// unnamedTunnelWarnings warns about each tunnel whose networks the configuration does not
// name, when its traffic can leave in the clear while it is down: another tunnel brings
// some, or `unmatched bypass` passes what this router and its hosts send.
func unnamedTunnelWarnings(cfg *ipsec.IPsecConfig) []rpc.VerifyWarning {
	var warnings []rpc.VerifyWarning
	peers := policyBasedPeers(cfg)
	for _, peer := range peers {
		if !peer.unnamed() {
			continue
		}
		var ways []string
		if others := bringingFor(peers, peer); len(others) > 0 {
			ways = append(ways, "what the tunnel of "+fewNames(others)+" brings for it")
		}
		if cfg.Unmatched == dataplane.SPActionBypass {
			ways = append(ways, "what this router and the hosts behind it send to it, because of `vpn ipsec unmatched bypass`,")
		}
		if len(ways) == 0 {
			continue
		}
		selector := "set vpn ipsec site-to-site peer " + peer.name + " traffic-selector 1 "
		warnings = append(warnings, rpc.VerifyWarning{
			Code: codeDoctorIPsecTunnelUnnamed, Severity: rpc.VerifyWarningSeverityInfo,
			Subject: "vpn ipsec site-to-site peer " + peer.name,
			Message: "The configuration does not say which networks are behind the tunnel of site-to-site peer " + peer.name +
				", so Ze cannot drop its traffic while it is down. Then " + strings.Join(ways, " and ") + " leaves in the clear.",
			Fix: selector + "local prefix <the networks behind this router>; " +
				selector + "remote prefix <the networks behind " + peer.name + ">",
		})
	}
	return warnings
}

// bringingFor answers the names of the peers whose tunnel can bring a packet that belongs
// to an unnamed selector of peer.
func bringingFor(peers []*namedPeer, peer *namedPeer) []string {
	var own []dataplane.SPParams
	for i := range peer.traffic {
		if !peer.traffic[i].named {
			own = append(own, peer.traffic[i].outbound())
		}
	}
	var names []string
	for _, other := range peers {
		if other == peer {
			continue
		}
		if slices.ContainsFunc(other.traffic, func(t peerTraffic) bool { return meetsAny(t.delivered(), own) }) {
			names = append(names, other.name)
		}
	}
	return names
}

// checkIPsecTunnelUnnamed is the doctor form of unnamedTunnelWarnings. It reads the
// configuration alone, so it answers without a daemon.
func checkIPsecTunnelUnnamed(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorIPsecTunnelUnnamed,
			Severity: severityWarning,
			Message: "vpn ipsec: this doctor run holds no parsed configuration, so it cannot say whether each tunnel names its networks; " +
				"the command below prints the running configuration, whose `traffic-selector` entries answer it",
			Fix: fixShowConfigRunning,
		}}
	}
	// refuse-by-default: guards ipsec.ParseIPsecConfig -- the runner reports a missing config before this phase
	if tree == nil {
		return nil
	}
	cfg, err := ipsec.ParseIPsecConfig(tree)
	// refuse-by-default: guards checkIPsecInterface -- it already reports an unparseable vpn ipsec section, with the same tree and in the same phase
	if err != nil {
		return nil
	}
	// refuse-by-default: guards unnamedTunnelWarnings -- ParseIPsecConfig answers a nil config only beside an error
	if cfg == nil {
		return nil
	}
	warnings := unnamedTunnelWarnings(cfg)
	out := make([]rpc.DoctorCheckDiagnostic, 0, len(warnings))
	for i := range warnings {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code: warnings[i].Code, Severity: severityWarning,
			Message: warnings[i].Message, Fix: warnings[i].Fix,
		})
	}
	return out
}
