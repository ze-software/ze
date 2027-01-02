// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- The holds: what a commit says
// Related: tunnel_hold_commit.go -- deliveredDiscards and tunnelWarnings, the other judgements on a discard
// Related: spd_order.go -- spdOrderRefusals, which runs discardBetweenTunnelsRefusals at every commit door
// Related: child.go -- childOutboundForwardPolicy, the entry that passes what one tunnel brings for another
// RFC: standards/rfc/short/rfc4301.md -- Section 4.4.1, the order of the SPD entries

package engine

import (
	"cmp"
	"maps"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The codes of the warnings about a discard between two tunnels, and about one behind both.
const (
	warnCodeDiscardBetween = "ipsec-discard-between-tunnels"
	warnCodeDiscardBehind  = "ipsec-discard-behind-tunnels"
)

// judgedTunnel is a policy-based peer as an operator discard meets it. brings is what its
// tunnel brings, and takes is what goes into it, each with two halves of one network as that
// network. forward is the part of takes that has a forward entry in FWD.
type judgedTunnel struct {
	*namedPeer
	brings, takes, forward []dataplane.SPParams
}

// discardJudge is what the judgements of all discards of one configuration share. An entry
// is compared with each tunnel, and never with each pair of tunnels.
type discardJudge struct {
	// tunnels starts with the one that is tried first.
	tunnels []*judgedTunnel
	// held has the selector of each entry of a tunnel in OUT and FWD.
	held map[spdSelector]struct{}
	// discards has the halves of every operator discard. orders has the order of every entry,
	// and each order that reorder named.
	discards []dataplane.SPParams
	orders   map[int]struct{}
}

func newDiscardJudge(cfg *ipsec.IPsecConfig) *discardJudge {
	peers := policyBasedPeers(cfg)
	slices.SortStableFunc(peers, func(a, b *namedPeer) int { return cmp.Compare(a.rank(), b.rank()) })
	j := &discardJudge{held: make(map[spdSelector]struct{}, 3*len(peers)), orders: make(map[int]struct{}, len(cfg.Policies))}
	for name := range cfg.Policies {
		j.orders[int(cfg.Policies[name].Order)] = struct{}{}
		if cfg.Policies[name].Action == dataplane.SPActionDiscard {
			j.discards = append(j.discards, forwardedHalves(cfg.Policies[name])...)
		}
	}
	inFWD := func(sp dataplane.SPParams) spdSelector {
		sp.Dir = dataplane.SADirFwd
		return selectorOf(&sp)
	}
	for _, peer := range peers {
		for i := range peer.brought {
			j.held[inFWD(peer.brought[i])] = struct{}{}
		}
	}
	// The kernel has one entry for each selector. When one tunnel brings exactly what another
	// one takes, the inbound entry of the first has the place of the forward entry.
	for _, peer := range peers {
		t := &judgedTunnel{namedPeer: peer, brings: joinHalves(peer.brought), takes: joinHalves(peer.carried)}
		for i := range peer.carried {
			j.held[selectorOf(&peer.carried[i])] = struct{}{}
			if _, taken := j.held[inFWD(peer.carried[i])]; !taken {
				j.held[inFWD(peer.carried[i])] = struct{}{}
				t.forward = append(t.forward, peer.carried[i])
			}
		}
		j.tunnels = append(j.tunnels, t)
	}
	return j
}

// forwardedHalves answers the policies of an operator entry that decide forwarded traffic:
// the out half in OUT, and the in half in FWD. Both stand at the order of the entry.
func forwardedHalves(policy ipsec.SPDPolicy) []dataplane.SPParams {
	return slices.DeleteFunc(spdJudgedPolicies(policy, false), func(sp dataplane.SPParams) bool {
		return sp.Dir == dataplane.SADirIn
	})
}

// joinHalves answers selectors with each two halves of one network as that network, because
// an operator can write it either way.
func joinHalves(selectors []dataplane.SPParams) []dataplane.SPParams {
	joined := slices.Clone(selectors)
	for i := 1; i < len(joined); i++ {
		for k := range i {
			if whole, halves := wholeOf(joined[k], joined[i]); halves {
				joined[k] = whole
				joined = slices.Delete(joined, i, i+1)
				i = 0
				break
			}
		}
	}
	return joined
}

// wholeOf answers the selector that a and b make up, and whether they are its two halves or
// both the whole of it.
func wholeOf(a, b dataplane.SPParams) (dataplane.SPParams, bool) {
	if selectorOf(&a) == selectorOf(&b) {
		return a, true
	}
	left, right := &a.Src, &b.Src
	if samePrefix(a.Src, b.Src) {
		left, right = &a.Dst, &b.Dst
	}
	bits, size := (*left).Mask.Size()
	if bits == 0 {
		return a, false
	}
	if other, _ := (*right).Mask.Size(); other != bits {
		return a, false
	}
	mask := net.CIDRMask(bits-1, size)
	*left, *right = &net.IPNet{IP: (*left).IP.Mask(mask), Mask: mask}, &net.IPNet{IP: (*right).IP.Mask(mask), Mask: mask}
	return a, selectorOf(&a) == selectorOf(&b)
}

// meeting answers the tunnels that bring or take a packet of halves, the first one first.
func (j *discardJudge) meeting(halves []dataplane.SPParams) []*judgedTunnel {
	return slices.DeleteFunc(slices.Clone(j.tunnels), func(t *judgedTunnel) bool {
		return !slices.ContainsFunc(halves, func(half dataplane.SPParams) bool {
			return meetsAny(half, t.brings) || meetsAny(half, t.takes)
		})
	})
}

// reorder answers the commands that give entry an order before each of tunnels. It is the last
// one that no entry has and that reorder did not name before, so that two entries of one
// commit are not told the same. When none is free it is 2, which another entry can have, and
// the tunnels with the ranks 1 and 2 make room for it.
func (j *discardJudge) reorder(entry string, tunnels []*judgedTunnel) string {
	set := "set vpn ipsec policy " + entry + " order "
	for order := tunnels[0].rank() - 1; order > 0; order-- {
		if _, taken := j.orders[order]; !taken {
			j.orders[order] = struct{}{}
			return set + strconv.Itoa(order)
		}
	}
	var steps []string
	for _, t := range tunnels {
		if t.rank() > 2 {
			break
		}
		_, room := orderBefore(t.name, 1)
		steps = append(steps, room...)
	}
	return strings.Join(append(steps, set+"2"), "; ")
}

// passage says what a tunnel does with packets that a discard names before it is tried.
type passage struct{ brings, takes bool }

// outrankedDiscard is an operator discard with an order behind a tunnel that it meets, so
// packets that it names pass before it is tried.
type outrankedDiscard struct {
	entry string
	order int
	// bringing and carrying are set when the discard names nothing but what the tunnel of the
	// one brings for the other. back says that it does not stop the other direction either.
	bringing, carrying *judgedTunnel
	back               bool
	// between says that a tunnel stands behind the discard too.
	between bool
	// first is the first tunnel before the discard, does is its part, and more counts the others.
	first *judgedTunnel
	does  passage
	more  int
	// reorder is the commands for an order before every tunnel that the discard meets.
	reorder string
}

// outrankedDiscards answers each such discard of cfg that a commit speaks about, by name. A
// wide one behind every tunnel is not in it: that is where an operator writes what to do with
// the packets that no tunnel takes.
func outrankedDiscards(cfg *ipsec.IPsecConfig, j *discardJudge) []outrankedDiscard {
	out := make([]outrankedDiscard, 0, len(cfg.Policies))
	for _, name := range slices.Sorted(maps.Keys(cfg.Policies)) {
		policy := cfg.Policies[name]
		if policy.Action != dataplane.SPActionDiscard {
			continue
		}
		if d, found := j.outranked(name, policy); found {
			out = append(out, d)
		}
	}
	return out
}

// outranked judges one discard, and answers whether a commit speaks about it.
func (j *discardJudge) outranked(name string, policy ipsec.SPDPolicy) (outrankedDiscard, bool) {
	d := outrankedDiscard{entry: name, order: int(policy.Order)}
	halves := forwardedHalves(policy)
	met := j.meeting(halves)
	if len(met) < 2 {
		return d, false
	}
	outHalves := slices.DeleteFunc(halves, func(sp dataplane.SPParams) bool { return sp.Dir != dataplane.SADirOut })
	passages := make([]passage, len(met))
	narrow := true
	for _, pair := range policy.EffectivePairs() {
		one := policy
		one.Pairs = []ipsec.SPDPrefixPair{pair}
		inside := false
		own := forwardedHalves(one)
		for i := range own {
			// The out half then drops what passes the in half, and is judged itself.
			if own[i].Dir == dataplane.SADirFwd && coversAny(outHalves, &own[i]) {
				continue
			}
			inside = j.judgeHalf(&d, &own[i], met, passages) || inside
		}
		narrow = narrow && inside
	}
	for i, t := range met {
		if passages[i] == (passage{}) {
			continue
		}
		if d.first == nil {
			d.first, d.does = t, passages[i]
			continue
		}
		d.more++
	}
	if d.first == nil {
		return d, false
	}
	if !narrow {
		d.bringing, d.carrying = nil, nil
		d.between = met[len(met)-1].rank() > d.order
	}
	d.reorder = j.reorder(name, met)
	return d, narrow || d.between
}

// judgeHalf adds to passages what each of met brings or takes of half before half is tried. It
// adds nothing when nothing that one tunnel brings can go into another one, and when half or
// an earlier discard stops it. It answers whether half names nothing but what one tunnel of
// met brings for another, and keeps in d the two whose packets leave first.
//
// An out half is tried in OUT, where the tunnel that takes a packet has its entry. An in half
// is tried in FWD, which has the forward entry of that tunnel (childOutboundForwardPolicy) and
// the inbound entry of the one that brings the packet.
func (j *discardJudge) judgeHalf(d *outrankedDiscard, half *dataplane.SPParams, met []*judgedTunnel, passages []passage) bool {
	// The entry is refused for that, with its own way out (spdPeerSelectorRefusal).
	if _, same := j.held[selectorOf(half)]; same {
		return false
	}
	inFWD := half.Dir == dataplane.SADirFwd
	// The first rank that takes a packet of half, by the lookup in which it does.
	first := map[dataplane.SADir]int{dataplane.SADirOut: math.MaxInt, dataplane.SADirFwd: math.MaxInt}
	try := func(dir dataplane.SADir, t *judgedTunnel) { first[dir] = min(first[dir], t.rank()) }
	here := make([]passage, len(met))
	// bring and take have the tunnels that name packets of half, and bringAll and takeAll those
	// that name all of them.
	var bring, take, bringAll, takeAll []*judgedTunnel
	for i, t := range met {
		if meetsAny(*half, t.brings) {
			bring = append(bring, t)
			try(dataplane.SADirFwd, t)
			here[i].brings = inFWD
		}
		if meetsAny(*half, t.takes) {
			take = append(take, t)
			try(dataplane.SADirOut, t)
			here[i].takes = !inFWD
		}
		if meetsAny(*half, t.forward) {
			try(dataplane.SADirFwd, t)
			here[i].takes = true
		}
		if t.unnamed() {
			continue
		}
		if coversAny(t.brings, half) {
			bringAll = append(bringAll, t)
		}
		if coversAny(t.takes, half) {
			takeAll = append(takeAll, t)
		}
	}
	if x, _ := twoOf(bring, take); x == nil {
		return false
	}
	if first[half.Dir] >= d.order {
		return false
	}
	if slices.ContainsFunc(j.discards, func(sp dataplane.SPParams) bool {
		return sp.Priority < first[sp.Dir] && selectorCovers(&sp, half)
	}) {
		return false
	}
	for i, t := range met {
		if t.rank() < d.order {
			passages[i].brings = passages[i].brings || here[i].brings
			passages[i].takes = passages[i].takes || here[i].takes
		}
	}

	x, y := twoOf(bringAll, takeAll)
	if x == nil {
		return false
	}
	tried := y.rank()
	if inFWD {
		tried = x.rank()
		if meetsAny(*half, y.forward) {
			tried = min(tried, y.rank())
		}
	}
	if tried >= d.order {
		return false
	}
	d.between = d.between || max(bringAll[len(bringAll)-1].rank(), takeAll[len(takeAll)-1].rank()) > d.order
	back := x == d.carrying && y == d.bringing
	if d.carrying == nil || y.rank() < d.carrying.rank() {
		d.bringing, d.carrying, d.back = x, y, false
	}
	d.back = d.back || back
	return true
}

// twoOf answers the first of carrying and the first of bringing that are two tunnels, or nil
// twice when there are none.
func twoOf(bringing, carrying []*judgedTunnel) (x, y *judgedTunnel) {
	for _, to := range carrying {
		for _, from := range bringing {
			if from != to {
				return from, to
			}
		}
	}
	return nil, nil
}

func (d *outrankedDiscard) problem() string {
	text := "vpn ipsec policy " + d.entry + " (discard, order " + strconv.Itoa(d.order) + ") does not stop "
	if d.bringing != nil {
		text += "what the tunnel of site-to-site peer " + d.bringing.name + " brings for site-to-site peer " + d.carrying.name
		if d.back {
			text += ", nor the other way round"
		}
		return text
	}
	does := "takes them"
	if d.does.brings {
		does = "brings them"
		if d.does.takes {
			does += " or takes them"
		}
	}
	return text + "the packets that it names when the tunnel of site-to-site peer " + d.first.name + " " + does
}

func (d *outrankedDiscard) why() string {
	rank := func(t *judgedTunnel) string { return t.name + " is " + strconv.Itoa(t.rank()) }
	// The tunnel that the reason starts with, and what it says about it.
	tunnel, text := d.carrying, ", so its tunnel takes these packets before the discard is tried"
	switch {
	case d.bringing == nil:
		tunnel, text = d.first, ", so its tunnel comes before the discard"
		if d.more > 0 {
			text += ". The same is true of " + strconv.Itoa(d.more) + " more"
		}
	case !d.between:
		text = " and that of " + rank(d.bringing) + ", so their tunnels take these packets before the discard is tried"
	case d.carrying.rank() > d.order:
		tunnel = d.bringing
		text = ", so its tunnel lets these packets in before the discard is tried" +
			", and a discard with direction in is not tried again on their way out"
	}
	return "The policy-priority of " + rank(tunnel) + text
}

// discardBetweenTunnelsRefusals answers the refusal of each discard that has no other
// purpose than to stop what one tunnel brings for another, and cannot do it at its order.
//
// RFC 4301 Section 4.4.1: "Thus, a user or administrator MUST be able to order the
// entries to express a desired access control policy." The order here says something else
// than what the operator can have meant, so the commit names the order that says it.
func discardBetweenTunnelsRefusals(cfg *ipsec.IPsecConfig, judge *discardJudge) []*opererr.Error {
	found := outrankedDiscards(cfg, judge)
	refusals := make([]*opererr.Error, 0, len(found))
	for i := range found {
		if found[i].bringing != nil && found[i].between {
			refusals = append(refusals, opererr.New(found[i].problem(), found[i].why(), found[i].reorder))
		}
	}
	return refusals
}

// outrankedDiscardWarnings warns about each other outranked discard that is not in warned.
// One that names nothing but what two tunnels exchange, behind both, can drop a packet while the tunnel that has to
// take it is down. A hold does that too, but behind each bypass of the operator, so the
// message does not say that the entry can go.
func outrankedDiscardWarnings(cfg *ipsec.IPsecConfig, judge *discardJudge, warned map[string]struct{}) []rpc.VerifyWarning {
	found := outrankedDiscards(cfg, judge)
	warnings := make([]rpc.VerifyWarning, 0, len(found))
	for i := range found {
		d := &found[i]
		if _, done := warned[d.entry]; done {
			continue
		}
		code, message := warnCodeDiscardBetween, d.problem()+". "+d.why()+"."
		if d.bringing != nil {
			if d.between {
				continue
			}
			code = warnCodeDiscardBehind
			message += " The discard drops a packet at most while the tunnel that it has to go into is down."
		}
		warnings = append(warnings, rpc.VerifyWarning{
			Code: code, Severity: rpc.VerifyWarningSeverityInfo, Subject: "vpn ipsec policy " + d.entry, Message: message,
			Fix: d.reorder + " (the entry is then tried before the tunnel of each policy-based peer that it meets, " +
				"and stops what it names there, unless an entry of yours with a lower order passes it)",
		})
	}
	return warnings
}
