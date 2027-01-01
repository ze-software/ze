// Design: docs/architecture/core-design.md -- Policy Filter Chain: a refresh of a received route runs the forwarding transformation over the input it first read
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: replay_input.go -- the announce rail's half, for a route the originate gate judged
// Related: reactor_api_relay.go -- relayRoutesToPeers, the stored relay this replay reuses
// Related: relay_original_source.go -- originalRelayFacts, the source checks every relayed route passes
// Related: source_connection.go -- originalReceipt, which names the held source session
package reactor

import (
	"context"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errReplayInputNextHop = errors.New("replay export input: it names no next hop for the replayed family, or its MP next-hop field belongs to another family or is cut short; reconcile the sent record of the route")
	errReplayInputBlock   = errors.New("replay export input: a forward-rail replay must carry the input attribute block itself; reconcile the sent record of the route")
	errReplayMetadata     = errors.New("replay export input: pre-policy-meta holds a key that is not registered route metadata, or a value of another type than its key holds; reconcile the sent record of the route")
)

// replaysForwardInput reports whether batch restates a held received route
// through the forwarding transformation rather than the announce rail.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that
// peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its
// outbound route filtering policy." A received route's outbound policy is the
// forwarding transformation of its source (forwardUpdateCore): the AS_PATH
// intent, the reflection and route-server rules, MED and LOCAL_PREF handling,
// next-hop:auto and the export chain. The originate gate never judged the
// route, so a replay through it produces another route than the first send.
//
// Two forward-rail replays stay on the announce rail and its sent view:
//   - a stale level: the LLGR readvertise rail owns that batch.
//   - an initial replay: it installs a route on a new session under the
//     peer-up receipt, and restates no held advertisement.
func replaysForwardInput(batch *bgptypes.NLRIBatch) bool {
	if batch.PrePolicy.Rail != wireu.PrePolicyRailForward {
		return false
	}
	if batch.Stale != 0 {
		return false
	}
	return batch.InitialReplay == 0
}

// replayForwardInput relays batch, a refresh of received routes one sent
// receipt holds, to the destinations sel names, and never writes on the
// announce rail. The route is rebuilt in its received shape from the recorded
// export input (the attribute block, the raw MP next-hop field, the route
// metadata) and forwarded under the facts of the session it was received on.
//
// The request grants nothing. The source session is the one the engine issued
// for the stored owner and connection (sourceReceiptStore.originalReceipt),
// and the relay then applies its own checks: the source address and import
// epoch (originalRelayFacts), a live source generation or, on a bound request,
// the caller's own lease, and the final write's fences. Every write is fenced
// on batch.SentOwnerMessage (forwardSourceInfo.fenceHeld), so it replaces or
// removes only the advertisement the destination still holds.
//
// A replay whose provenance is missing, or names a source session the engine
// does not hold, is refused and writes nothing.
func (a *reactorAPIAdapter) replayForwardInput(ctx context.Context, sel *selector.Selector, batch *bgptypes.NLRIBatch, sender plugin.Sender, output *rpc.UpdateRouteOutput) error {
	if batch.SentOwnerMessage == 0 {
		return errAdjOutProvenance
	}
	if !batch.ReplaySource.Named() {
		return errRelayOriginalSource
	}
	receipt, err := sourceReceipts.originalReceipt(batch.ReplaySource.Owner, batch.ReplaySource.ConnectionID)
	if err != nil {
		return err
	}
	metadata, err := replayPolicyMetadata(batch.PrePolicyMeta)
	if err != nil {
		return err
	}
	routes, err := replayStoredRoutes(batch, receipt)
	if err != nil {
		return err
	}
	// A request bound to one destination session relays under the lease of
	// the process that sent it, as relay-stored-route does.
	var bound *boundForwardRequest
	if owner, _ := sender.Destination(); owner != 0 {
		producer, producerErr := plugin.OriginProducerFromContext(ctx)
		if producerErr != nil {
			return producerErr
		}
		bound, err = newBoundForwardRequest(ctx, sender, producer)
		if err != nil {
			return err
		}
	}
	inst := canonicalInstance(command.InstanceFromContext(ctx))
	a.r.mu.RLock()
	peers, permErr := a.getMatchingPeersSelInInstance(inst, sel, announceOrigin(sender))
	if batch.DestinationOwner != 0 {
		peers = slices.DeleteFunc(peers, func(peer *Peer) bool { return peer.sourceOwner != batch.DestinationOwner })
	}
	a.r.mu.RUnlock()
	if permErr != nil {
		return permErr
	}
	if len(peers) == 0 {
		return route.ErrNoPeersMatch
	}
	// A sent receipt names an advertisement of a live session: a destination
	// with none holds nothing to restate, as on the announce rail.
	held := make([]*Peer, 0, len(peers))
	for _, peer := range peers {
		if peer.currentSession() == nil {
			continue
		}
		if peer.State() != PeerStateEstablished {
			continue
		}
		held = append(held, peer)
	}
	if len(held) != 0 {
		replay := relayReplay{heldReceipt: batch.SentOwnerMessage, metadata: metadata, refresh: refreshAllowance(batch.ReplayFilters)}
		if err := a.relayRoutesToPeersInInstance(ctx, inst, sel, held, routes, sender, bound, replay); err != nil {
			return err
		}
	}
	if bound != nil {
		if bound.expectedSkipped.Load() {
			return errHeldRouteSkipped
		}
		if bound.sourceEnded.Load() {
			return errHeldRouteEnded
		}
	}
	output.Announced = uint32(len(batch.NLRIs)) //nolint:gosec // bounded parsed native batch
	return nil
}

// replayStoredRoutes answers batch as the stored routes the relay rebuilds:
// one per NLRI, sharing the input block, the raw next hop and the source, so
// the relay coalesces them into the message shape the source sent. The routes
// borrow the block and the next hop from batch, which MUST outlive them.
//
// A source that used ADD-PATH names its own Path Identifier for the route
// (RFC 7911 Section 3), which the relay writes in front of each NLRI. A source
// recorded without one leaves the framing unrecorded, so a source session
// whose context does frame identifiers refuses the relay rather than state an
// identifier nothing recorded.
func replayStoredRoutes(batch *bgptypes.NLRIBatch, receipt uint64) ([]rpc.StoredRoute, error) {
	input := &batch.PrePolicy
	if !input.AttributesDistinct {
		return nil, errReplayInputBlock
	}
	nextHop, err := replayRawNextHop(input, batch.Family)
	if err != nil {
		return nil, err
	}
	source := &batch.ReplaySource
	framing := rpc.NLRIFramingUnrecorded
	if source.AddPath {
		framing = rpc.NLRIFramingPrefixOnly
	}
	shared := rpc.StoredRoute{
		SourcePeer: source.Peer, SourceOwner: source.Owner, SourceReceipt: receipt,
		SourceConnectionID: source.ConnectionID, Family: batch.Family.String(),
		Attr: input.Attributes, NextHop: nextHop,
		MsgID: source.Message, SourcePolicyEpoch: batch.SourcePolicyEpoch,
		PathID: source.Path, NLRIFraming: framing,
	}
	octets := 0
	for _, item := range batch.NLRIs {
		octets += item.Len()
	}
	routes := make([]rpc.StoredRoute, len(batch.NLRIs))
	// One allocation for the batch. Each route keeps its own octets of it.
	payload := make([]byte, octets)
	off := 0
	for i, item := range batch.NLRIs {
		// The payload alone: the command's own Path Identifier is the one the
		// destination was sent, never the source's.
		written := item.WriteTo(payload, off)
		routes[i] = shared
		routes[i].NLRI = payload[off : off+written : off+written]
		off += written
	}
	return routes, nil
}

// replayRawNextHop answers the next-hop octets the first send's input carried
// for fam, exactly as received: the octets of the recorded MP next-hop field
// (AFI, SAFI, length, next hop; RFC 4760 Section 3) when the route traveled
// in MP_REACH_NLRI, and the value of the input's NEXT_HOP attribute for a
// legacy section. A two-address IPv6 next hop and a VPN next hop with its
// route distinguisher are restated whole, which no parsed address could do.
func replayRawNextHop(input *wireu.PrePolicyInput, fam family.Family) ([]byte, error) {
	field := input.MPNextHop
	if len(field) == 0 {
		// No MP field is a legacy section (RFC 4271 Section 4.3), which only
		// IPv4 unicast has: another family's next hop was never recorded.
		if fam != family.IPv4Unicast {
			return nil, errReplayInputNextHop
		}
		_, _, value, found := attribute.AttrFind(input.Attributes, attribute.AttrNextHop)
		if !found {
			return nil, errReplayInputNextHop
		}
		return value, nil
	}
	if len(field) < 4 {
		return nil, errReplayInputNextHop
	}
	if field[0] != byte(fam.AFI>>8) {
		return nil, errReplayInputNextHop
	}
	if field[1] != byte(fam.AFI) {
		return nil, errReplayInputNextHop
	}
	if field[2] != byte(fam.SAFI) {
		return nil, errReplayInputNextHop
	}
	if int(field[3]) != len(field)-4 {
		return nil, errReplayInputNextHop
	}
	return field[4:], nil
}

// replayPolicyMetadata answers the route metadata the relay's export chain
// reads: the registered policy metadata of the first send (pre-policy-meta),
// each value in the Go type its key holds, with the rebuilt and replay
// markers. A JSON transport delivers an octet as a float64, which a filter
// reading a uint8 would take for an absent key.
//
// The rebuilt marker stays: the stored input holds the registered metadata
// only, so an egress step that needs another ingress annotation recovers it
// (filterapi.MetaKeyRebuilt). The replay marker tells bgp-rib the sent event
// restates an advertisement it already holds.
//
// The map is built once per request and MUST NOT be written afterwards:
// every destination's chain and sent event share it.
func replayPolicyMetadata(recorded map[string]any) (map[string]any, error) {
	metadata := make(map[string]any, len(recorded)+2)
	for name, value := range recorded {
		field, registered := policyview.MetadataNamed(name)
		if !registered {
			return nil, errReplayMetadata
		}
		typed, ok := replayMetadataValue(field.Kind(), value)
		if !ok {
			return nil, errReplayMetadata
		}
		metadata[name] = typed
	}
	metadata[filterapi.MetaKeyRebuilt] = true
	metadata[metaKeyReplay] = true
	return metadata, nil
}

// replayMetadataValue answers value as the Go type kind names, and false for
// a value of another type or outside the kind's range.
func replayMetadataValue(kind policyview.MetadataKind, value any) (any, bool) {
	switch kind {
	case policyview.MetadataText:
		text, ok := value.(string)
		return text, ok
	case policyview.MetadataFlag:
		flag, ok := value.(bool)
		return flag, ok
	case policyview.MetadataOctet:
		if octet, ok := value.(uint8); ok {
			return octet, true
		}
		number, ok := value.(float64)
		if !ok {
			return nil, false
		}
		if number < 0 {
			return nil, false
		}
		if number > 255 {
			return nil, false
		}
		if number != float64(uint8(number)) {
			return nil, false
		}
		return uint8(number), true
	case policyview.MetadataUnspecified:
		return nil, false
	}
	return nil, false
}
