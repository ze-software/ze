// Design: docs/architecture/api/process-protocol.md -- Update-route command and admission results: a replay bound to the destination Session it read
// Related: rib_replay_destination.go -- replayDestination, sendReplay
package rib

import (
	"net/netip"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// uncapturedDestination answers the destination at address with no captured
// owner or Session: the unbound form a replay keeps for a peer the RIB holds
// no Session for.
func uncapturedDestination(address string) replayDestination {
	return replayDestination{peer: netip.MustParseAddr(address)}
}

// TestLegacyRefreshOfRetainedSourceIsBound stores a route forwarded from a
// source whose routes are retained and whose session is down, toward a
// destination that is not an ordinary one, then reads every update-route
// request the legacy ROUTE-REFRESH replay and `clear bgp rib out` issue.
//
// The RIB's replay reads only the destination's Adj-RIB-Out, never the
// source's state, so the source is put in the state `request bgp rib
// retain-routes` and its DOWN leave it in: retained, not up, its sent copy at
// stale level 0 because no mark-stale has run.
//
// VALIDATES: RFC 2918 Section 4 -- each replayed route command is bound to
// the destination owner and Session the RIB captured, under the selector of
// that same capture, with a live deadline: the engine reaches a retained
// source's lease only through a bound request.
// PREVENTS: an unbound replay, which the engine refuses for want of a live
// source, so the destination is never re-sent a route its Adj-RIB-Out holds.
func TestLegacyRefreshOfRetainedSourceIsBound(t *testing.T) {
	const (
		destinationOwner   uint64 = 1
		destinationSession uint64 = 2252
		sourceOwner        uint64 = 3
	)
	forward := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	source := bgptypes.ReplaySource{Peer: "10.0.0.9", Owner: sourceOwner, ConnectionID: 41, Message: 77}
	destination := netip.MustParseAddr(prePolicyDestination)

	for transport, structured := range mpHopTransports() {
		t.Run(transport, func(t *testing.T) {
			r := newMPHopRIB(t)
			sendPrePolicy(t, r, structured, 10, forward)
			stampReplaySource(r, source)

			r.peerMu.Lock()
			r.peerUp[destinationOwner] = true
			meta := r.peerMeta[destinationOwner]
			if meta == nil {
				meta = &peerMetadata{}
				r.peerMeta[destinationOwner] = meta
			}
			meta.Address, meta.Session = destination, destinationSession
			meta.refreshOwner, meta.refreshSession, meta.refreshOrdinary = destinationOwner, destinationSession, false
			r.retainedPeers[sourceOwner] = true
			r.peerUp[sourceOwner] = false
			routes := r.collectRibOutRoutes(destinationOwner, family.IPv4Unicast)
			r.peerMu.Unlock()
			if len(routes) != 2 {
				t.Fatalf("the destination holds %d routes, want 2", len(routes))
			}
			for _, route := range routes {
				if route.StaleLevel != 0 {
					t.Fatalf("route %s is at stale level %d, want 0: no mark-stale ran", route.Prefix, route.StaleLevel)
				}
			}

			var inputs []rpc.UpdateRouteInput
			r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
				inputs = append(inputs, input)
				return nil
			}
			r.updateHook = func(string, map[string]any) {}
			r.dispatchHook = func(string) {}
			requireBound := func(t *testing.T, replay string, want int) {
				t.Helper()
				if len(inputs) != want {
					t.Fatalf("%s issued %d route requests, want %d", replay, len(inputs), want)
				}
				for _, input := range inputs {
					if input.PeerSelector != prePolicyDestination {
						t.Fatalf("%s request selects %q, want the captured %s", replay, input.PeerSelector, prePolicyDestination)
					}
					if input.DestinationOwner != destinationOwner || input.DestinationSession != destinationSession {
						t.Fatalf("%s request is bound to owner %d session %d, want owner %d session %d",
							replay, input.DestinationOwner, input.DestinationSession, destinationOwner, destinationSession)
					}
					if input.DeadlineMS <= 0 {
						t.Fatalf("%s bound request carries no deadline", replay)
					}
					if input.Meta[metaKeyReplay] != true {
						t.Fatalf("%s request does not say it restates a held route: %v", replay, input.Meta)
					}
				}
			}

			r.handleRefreshStructured(&rpc.StructuredEvent{
				PeerAddress: prePolicyDestination, PeerOwner: destinationOwner,
				DestinationSession: destinationSession,
				RawMessage:         &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
			})
			requireBound(t, "the legacy refresh", 2)

			inputs = nil
			r.outboundResend(prePolicyDestination, "")
			requireBound(t, "clear bgp rib out", 1)
		})
	}
}
