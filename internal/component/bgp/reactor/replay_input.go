// Design: docs/architecture/core-design.md -- Policy Filter Chain: a replay runs export policy over the input it first read
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: reactor_api_batch.go -- announceNLRIBatch and buildBatchAnnounceUpdate, which build from the input
// Related: sent_prepolicy.go -- capturePrePolicy, which records the input on the first send
package reactor

import (
	"net/netip"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// replaysExportInput reports whether the announce rail builds batch over its
// recorded export input rather than over the sent view in batch.Wire.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy." The originate gate runs that policy on
// every write of this rail (Session.writeUpdateGated), so the rail must hand it
// what the first send handed it. Handing it the sent view applies every edit a
// second time: a prepend member doubles on each refresh.
//
// A refresh of a received route never reaches this rail: its forward-rail
// input is relayed through the forwarding transformation of its source
// (replaysForwardInput, replay_forward.go), which is the producer that judged
// it. Three replays that do reach this rail keep the sent view, each for a
// reason of its own:
//   - no recorded input (the zero rail): the route was sent before its writer
//     recorded one, and it replays as it did then. Refusing that replay is a
//     later step of plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md.
//   - a forward-rail input under a stale level or an initial replay: the two
//     batches replaysForwardInput leaves here. This gate did not judge their
//     first send, so it is handed what was sent, never the received input.
//   - a stale level: the LLGR readvertise rail owns that batch, and its
//     opted-member-only run reads the sent view by design.
func replaysExportInput(batch *bgptypes.NLRIBatch) bool {
	if batch.PrePolicy.Rail != wireu.PrePolicyRailAnnounce {
		return false
	}
	return batch.Stale == 0
}

// replayInputWire answers the attribute block the announce rail builds batch
// over: the recorded export input when replaysExportInput says so, labeled
// with the AS_PATH width the input was recorded in, and batch.Wire otherwise.
//
// The width is the recorded one, never the API default: `update hex` labels
// every block four-octet (bgpctx.APIContextID), which misreads the AS_PATH of
// an input recorded toward a two-octet destination. The answer borrows the
// batch's input bytes, which the batch owns.
func replayInputWire(batch *bgptypes.NLRIBatch) *attribute.AttributesWire {
	if !replaysExportInput(batch) {
		return batch.Wire
	}
	return attribute.NewAttributesWire(batch.PrePolicy.Attributes,
		fwdContextIDWithASN4(bgpctx.APIContextID, batch.PrePolicy.ASN4))
}

// replayInputNextHop answers the next hop the announce rail resolves for
// batch. A replay over the export input of a legacy IPv4 unicast section
// restates the NEXT_HOP that input carries, which is the originator's choice
// before export policy; the command's own next hop is the sent one, after it.
//
// Every other batch keeps the next hop its command named: a batch that does
// not replay its input, a family whose next hop travels in MP_REACH_NLRI
// (restated verbatim by replayInputMPNextHop), and an input with no four-octet
// NEXT_HOP to read.
func replayInputNextHop(batch *bgptypes.NLRIBatch) bgptypes.RouteNextHop {
	if !replaysExportInput(batch) {
		return batch.NextHop
	}
	if batch.Family != family.IPv4Unicast {
		return batch.NextHop
	}
	if len(batch.PrePolicy.MPNextHop) != 0 {
		return batch.NextHop
	}
	_, _, value, found := attribute.AttrFind(batch.PrePolicy.Attributes, attribute.AttrNextHop)
	if !found {
		return batch.NextHop
	}
	// RFC 4271 Section 5.1.3: NEXT_HOP is one IPv4 address.
	if len(value) != 4 {
		return batch.NextHop
	}
	return bgptypes.NewNextHopExplicit(netip.AddrFrom4([4]byte(value)))
}

// replayInputMPNextHop answers the recorded MP_REACH_NLRI next-hop field
// (AFI(2) + SAFI(1) + NH_Len(1) + NextHop(N)) when the announce rail builds
// batch over its export input and the input carried an MP section.
//
// present is false when the batch does not replay its export input or recorded
// no MP next-hop field (a legacy IPv4 unicast section). A non-empty field that
// is truncated, whose length octet disagrees with its size, or whose AFI/SAFI
// disagrees with batch.Family is refused with errReplayInputNextHop rather than
// falling back to the command's single displayed address.
func replayInputMPNextHop(batch *bgptypes.NLRIBatch) (field []byte, present bool, err error) {
	if !replaysExportInput(batch) {
		return nil, false, nil
	}
	field = batch.PrePolicy.MPNextHop
	if len(field) == 0 {
		return nil, false, nil
	}
	if len(field) < 4 {
		return nil, false, errReplayInputNextHop
	}
	if field[0] != byte(batch.Family.AFI>>8) {
		return nil, false, errReplayInputNextHop
	}
	if field[1] != byte(batch.Family.AFI) {
		return nil, false, errReplayInputNextHop
	}
	if field[2] != byte(batch.Family.SAFI) {
		return nil, false, errReplayInputNextHop
	}
	if int(field[3]) != len(field)-4 {
		return nil, false, errReplayInputNextHop
	}
	return field, true, nil
}

// rawMPReachNLRI writes an MP_REACH_NLRI attribute value from a validated
// recorded pre-policy MP next-hop field followed by the reserved zero octet
// and the batch's NLRI bytes. It restates exact raw next-hop octets (16-octet
// global IPv6, 32-octet global plus link-local IPv6, VPN next hops with route
// distinguisher, and valid zero-length FlowSpec next hops) without lossy
// address reconstruction.
//
// RFC 4760 Section 3 wire format:
//
//	+---------------------------------------------------------+
//	| Address Family Identifier (2 octets)     [off+0..off+1] |
//	+---------------------------------------------------------+
//	| Subsequent Address Family Identifier (1) [off+2]        |
//	+---------------------------------------------------------+
//	| Length of Next Hop Network Address (1)   [off+3]        |
//	+---------------------------------------------------------+
//	| Network Address of Next Hop (NH_Len)     [off+4..+N]    |
//	+---------------------------------------------------------+
//	| Reserved (1 octet, MUST be set to 0)     [off+4+N]      |
//	+---------------------------------------------------------+
//	| Network Layer Reachability Info (var)    [off+5+N..]    |
//	+---------------------------------------------------------+
type rawMPReachNLRI struct {
	field []byte
	nlri  []byte
}

func (r rawMPReachNLRI) Code() attribute.AttributeCode   { return attribute.AttrMPReachNLRI }
func (r rawMPReachNLRI) Flags() attribute.AttributeFlags { return attribute.FlagOptional }
func (r rawMPReachNLRI) Len() int                        { return len(r.field) + 1 + len(r.nlri) }

func (r rawMPReachNLRI) WriteTo(buf []byte, off int) int {
	pos := off + copy(buf[off:], r.field)
	// RFC 4760 Section 3: "Reserved: A 1-octet field that MUST be set to 0"
	buf[pos] = 0
	pos++
	pos += copy(buf[pos:], r.nlri)
	return pos - off
}

func (r rawMPReachNLRI) WriteToWithContext(buf []byte, off int, _, _ *bgpctx.EncodingContext) int {
	return r.WriteTo(buf, off)
}
