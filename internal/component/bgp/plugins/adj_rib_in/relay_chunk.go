// Design: docs/architecture/api/process-protocol.md — plugin->engine RPC framing
// RFC: standards/rfc/short/rfc4271.md -- Section 4, the 4096-octet ceiling on one UPDATE
// RFC: standards/rfc/short/rfc8654.md -- Section 3, the extended 65535-octet ceiling
// Overview: rib.go — relayRoutes, which walks a peer-up replay through this chunker
// Related: rib_commands.go — the replay command whose relay this bounds

package adj_rib_in

import (
	"encoding/base64"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayFrameReserve is what relayChunkBudget leaves free inside
// rpc.MaxMessageSize for the parts of a relay frame that are not routes.
// Those are the JSON-RPC envelope, the method name, the destination address,
// and the brackets around the routes array. They cost a few hundred bytes
// today. The reserve is two orders of magnitude above that, so a field added
// to rpc.RelayStoredRouteInput cannot push a chunk over the ceiling.
const relayFrameReserve = 4096

// relayChunkBudget is the serialized size one relay call MUST stay under.
const relayChunkBudget = rpc.MaxMessageSize - relayFrameReserve

// relayRouteJSONFixed is what one route costs in the serialized routes array
// with every string value empty.
//
// The derivation, for the widest form of each non-string field:
//
//	{"source-peer":"","source-owner":"18446744073709551615","source-receipt":"18446744073709551615","source-connection-id":"18446744073709551615","family":"","attr":"","next-hop":"","nlri":"","msg-id":18446744073709551615,"source-policy-epoch":18446744073709551615,"withdraw":true,"initial-update":true,"validation-change":true,"path-id":4294967295,"nlri-framing":"source-wire"},
//
// The widest encoded route plus its comma costs 375 bytes, and the bound keeps
// three bytes of slack.
// TestRelayRouteJSONMaxBoundsMarshal pins the number against encoding/json, so a
// field added to rpc.StoredRoute reddens a test rather than losing a chunk.
const relayRouteJSONFixed = 378

// relayInstanceJSONFixed is what the source network instance of a route of a VRF
// adds with an empty name. A route of the default instance leaves the member out.
const relayInstanceJSONFixed = len(`"source-network-instance":"",`)

// relayRouteJSONMax reports how many bytes one route adds to the serialized
// rpc.RelayStoredRouteInput.
//
// An upper bound, never an estimate. The chunker exists to stay under a ceiling
// the framing REFUSES. A bound that reads low loses the whole chunk
// (ai/rules/evidence.md).
//
// A string field encodes to its own byte length: it carries an IP address, a
// family name or an instance name, and JSON escapes none of those. A bytes field
// encodes to padded base64.
func relayRouteJSONMax(route *rpc.StoredRoute) int {
	octets := relayRouteJSONFixed +
		len(route.SourcePeer) + len(route.Family) +
		base64.StdEncoding.EncodedLen(len(route.Attr)) +
		base64.StdEncoding.EncodedLen(len(route.NextHop)) +
		base64.StdEncoding.EncodedLen(len(route.NLRI))
	if route.SourceNetworkInstance != "" {
		octets += relayInstanceJSONFixed + len(route.SourceNetworkInstance)
	}
	return octets
}

// relayChunkEnd returns the exclusive end of the chunk that starts at start.
// Caller MUST pass a start inside routes.
//
// The bound is BYTES, because bytes are what the transport refuses.
// WriteMessage (pkg/plugin/rpc/framing.go) rejects a message above
// rpc.MaxMessageSize and does not split one. An oversized chunk therefore
// loses every route in it at once.
//
// A route COUNT bounds nothing here. Base64 makes an attribute block a third
// longer, so a 4096-route chunk serializes to about 22 MB for a table whose
// routes carry a 4 KiB block, which large communities or a long AS_PATH reach.
//
// The count did not bound the engine's reconstruction buffers either.
// RelayStoredRoute (internal/component/bgp/reactor/reactor_api_relay.go)
// releases each route's cache entry before it builds the next one. The retains
// that outlive the call are the per-destination writes, and the chunk size
// never governed those.
//
// A chunk always carries at least one route, so the walk in relayRoutes always
// advances. That escape cannot fire on a real route. RFC 4271 Section 4 caps an
// UPDATE at 4096 octets and RFC 8654 Section 3 at 65535, so one route's
// attribute and NLRI base64 together reach 87384 characters at the very most.
// That is less than a hundredth of the budget.
func relayChunkEnd(routes []rpc.StoredRoute, start, budget int) int {
	used := relayRouteJSONMax(&routes[start])
	for end := start + 1; end < len(routes); end++ {
		cost := relayRouteJSONMax(&routes[end])
		if used+cost > budget {
			return end
		}
		used += cost
	}
	return len(routes)
}
