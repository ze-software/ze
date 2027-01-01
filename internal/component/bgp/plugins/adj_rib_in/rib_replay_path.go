// Design: docs/architecture/plugin/rib-storage-design.md -- validation-triggered replay
// RFC: standards/rfc/short/draft-ietf-sidrops-aspa-verification.md -- Section 5.7 re-evaluation
package adj_rib_in

import (
	"bytes"
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayPathCommandPrefix opens every refusal of request bgp adj-rib-in
// replay path, so the problem names the command as it is typed.
const replayPathCommandPrefix = "request bgp adj-rib-in replay path: "

// fixReplayPathUsage is the command form every replay path refusal names as
// its fix: the seven values in the order the handler reads them.
const fixReplayPathUsage = "ze request bgp adj-rib-in replay path <destination> <source> <family> <prefix> <path-id> <peer-owner> <connection-id>"

// replayPathRefusal builds the operator error for one value of request bgp
// adj-rib-in replay path: problem names what is wrong with it, value is the
// word typed for it, and cause, when not nil, is the parse error kept as
// evidence.
func replayPathRefusal(cause error, problem, value, why string) *opererr.Error {
	var text textbuf.Buffer
	text.Str(replayPathCommandPrefix).Str(problem).Str(` "`).Str(value).Byte('"')
	return opererr.Wrap(cause, text.String(), why, fixReplayPathUsage)
}

// replayPathCommand answers ribevents.ReplayPathCommand: the current state of
// one source path for a destination after its validation changed, as a
// ribevents.ReplayPage of at most one route. Unlike peer-up replay it includes
// ineligible paths: the reactor gate converts them into withdrawals, and
// preserves eligible announcements. Missing paths carry an explicit withdrawal.
// It names no receipt and no message, because the store keeps no record of a path it
// removed: the caller names the session (nameRemovedPath in bgp-rs and bgp-rr).
//
// The store answers and relays nothing. The caller (bgp-rr, bgp-rs) relays the
// route under its own name, because the destination's `send [ update ]` grant
// is the caller's and the operator gives this store none: a relay sent here
// would be judged on this store's grant and refused toward a peer that
// attached only the caller (ribevents.ReplayRoutesCommand).
func (r *AdjRIBInManager) replayPathCommand(args []string) (string, any, error) {
	if len(args) != 7 {
		var problem textbuf.Buffer
		problem.Str(replayPathCommandPrefix).Str("takes seven values, got ").Int(int64(len(args)))
		return statusError, nil, opererr.New(problem.String(),
			"The store answers one source path, named by its destination, source, family, prefix, path ID, peer owner and connection ID, in that order.",
			fixReplayPathUsage)
	}
	destination, err := netip.ParseAddr(args[0])
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid destination address", args[0],
			"The destination must be the IPv4 or IPv6 address of the peer the path is answered for.")
	}
	source, err := netip.ParseAddr(args[1])
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid source address", args[1],
			"The source must be the IPv4 or IPv6 address of the peer that sent the path.")
	}
	fam, ok := family.LookupFamily(args[2])
	if !ok {
		return statusError, nil, replayPathRefusal(nil, "unknown family", args[2],
			"The family must be a registered address family, such as ipv4/unicast.")
	}
	if !isSimplePrefixFamily(fam) {
		return statusError, nil, replayPathRefusal(nil, "family is not a simple prefix family:", args[2],
			"The store answers one path only for a family whose routes are keyed by a plain prefix, such as ipv4/unicast or ipv6/unicast.")
	}
	prefix, err := netip.ParsePrefix(args[3])
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid prefix", args[3],
			"The prefix must be an IP prefix, such as 10.0.0.0/24.")
	}
	pathID, err := strconv.ParseUint(args[4], 10, 32)
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid path ID", args[4],
			"The path ID must be a number from 0 to 4294967295, and 0 when the session negotiated no ADD-PATH.")
	}
	owner, err := strconv.ParseUint(args[5], 10, 64)
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid peer owner", args[5],
			"The peer owner must be the unsigned number the validation change named for the source.")
	}
	connection, err := strconv.ParseUint(args[6], 10, 64)
	if err != nil {
		return statusError, nil, replayPathRefusal(err, "invalid connection ID", args[6],
			"The connection ID must be the unsigned number the validation change named for the source.")
	}
	if owner == 0 {
		return statusError, nil, replayPathRefusal(nil, "peer owner names no source:", args[5],
			"The store keys a received path by the owner of its source, so the peer-owner of the validation change is required.")
	}
	if connection == 0 {
		return statusError, nil, replayPathRefusal(nil, "connection ID names no connection:", args[6],
			"The store keys a received path by the connection that carried it, so the connection-id of the validation change is required.")
	}
	original := receivedPeerOf(source, owner, connection)
	if destination == source {
		return statusDone, ribevents.ReplayPage{NetworkInstance: r.networkInstance, Routes: []rpc.StoredRoute{}}, nil
	}
	key := compactRouteKey{Fam: fam, Prefix: prefix, PathID: uint32(pathID)}
	route := rpc.StoredRoute{
		SourcePeer: args[1], SourceNetworkInstance: r.networkInstance, SourceOwner: owner, SourceConnectionID: connection, Family: args[2], PathID: uint32(pathID),
		NLRI: prefixToWire(fam, args[3]), NLRIFraming: rpc.NLRIFramingPrefixOnly,
		Withdraw: true,
	}
	r.mu.RLock()
	stored, held := r.heldRouteLocked(original, key)
	if held {
		held = stored.connectionID == connection
	}
	if held {
		// The answer is read after the lock is released, so it owns its bytes. One
		// that cannot be read carries none, and the relay refuses it by name.
		route.NLRI = nil
		attributes, nextHop, readErr := stored.octets()
		if readErr != nil {
			r.reportUnreadableLocked(args[1], &stored.routeFacts, "not replayed", readErr)
		} else {
			route.Attr, route.NextHop, route.NLRI = bytes.Clone(attributes), bytes.Clone(nextHop), stored.appendNLRI(nil)
		}
		route.MsgID = stored.messageID
		route.SourceOwner = stored.owner
		route.SourceReceipt = stored.receipt
		route.SourceConnectionID = stored.connectionID
		route.SourcePolicyEpoch = stored.policyEpoch
		route.Withdraw = false
		if stored.importFiltered || r.sourcePolicyDeniedLocked(stored.owner, stored.policyEpoch) {
			// RFC 7947 Section 2.1 / RFC 8212 Section 3: a policy-denied path is answered as withdrawn.
			route = rpc.StoredRoute{SourcePeer: route.SourcePeer, SourceNetworkInstance: r.networkInstance, SourceOwner: route.SourceOwner, SourceReceipt: route.SourceReceipt, SourceConnectionID: route.SourceConnectionID, Family: route.Family, PathID: route.PathID,
				NLRI: route.NLRI, NLRIFraming: route.NLRIFraming, Withdraw: true}
		}
	}
	r.mu.RUnlock()
	return statusDone, ribevents.ReplayPage{NetworkInstance: r.networkInstance, Routes: []rpc.StoredRoute{route}}, nil
}

func (r *AdjRIBInManager) replayFlowSpecsTo(targetPeer netip.Addr, input rpc.RelayStoredRouteInput) error {
	var routes []rpc.StoredRoute
	for _, key := range ribevents.FlowSpecRoutes() {
		if normalizeAdjRIBInInstance(key.NetworkInstance) != r.networkInstance {
			continue
		}
		if key.Peer == targetPeer {
			continue
		}
		path, present := ribevents.LookupFlowSpecPath(key)
		if !present {
			continue
		}
		routes = append(routes, rpc.StoredRoute{
			SourcePeer: key.Peer.String(), SourceNetworkInstance: r.networkInstance, SourceOwner: key.PeerOwner, SourceReceipt: path.SourceReceipt, SourceConnectionID: key.ConnectionID, Family: key.Family.String(),
			PathID: key.PathID, MsgID: path.MsgID, NLRIFraming: rpc.NLRIFramingPrefixOnly,
			SourcePolicyEpoch: path.SourcePolicyEpoch,
			NLRI:              []byte(key.NLRI), Attr: path.Attributes,
			InitialUpdate: true, // peer-up replay: passes the destination's replay fence
		})
	}
	r.mu.RLock()
	up := r.peerUp[targetPeer]
	r.mu.RUnlock()
	if !up {
		return nil
	}
	if input.NetworkInstance == "" {
		input.NetworkInstance = r.networkInstance
	}
	input.Routes = routes
	return r.relayRoutesTo(input)
}
