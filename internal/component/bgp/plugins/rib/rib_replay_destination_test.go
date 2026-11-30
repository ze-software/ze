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
			requireBound := func(t *testing.T, replay string, wantRoutes int) {
				t.Helper()
				wantTotal := wantRoutes + 2
				if len(inputs) != wantTotal {
					t.Fatalf("%s issued %d bound requests, want %d (BoRR + %d route(s) + EoRR)", replay, len(inputs), wantTotal, wantRoutes)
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
				}
				if inputs[0].PeerMarker != peerMarkerBoRR || inputs[0].MarkerFamily != family.IPv4Unicast.String() {
					t.Fatalf("%s first request is %+v, want bound BoRR for %s", replay, inputs[0], family.IPv4Unicast)
				}
				last := inputs[len(inputs)-1]
				if last.PeerMarker != peerMarkerEoRR || last.MarkerFamily != family.IPv4Unicast.String() {
					t.Fatalf("%s last request is %+v, want bound EoRR for %s", replay, last, family.IPv4Unicast)
				}
				for _, input := range inputs[1 : len(inputs)-1] {
					if input.PeerMarker != "" {
						t.Fatalf("%s route request unexpectedly carried PeerMarker %q", replay, input.PeerMarker)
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

// TestLegacyRefreshMarkersBoundAndStopOnRetiredSession proves bound BoRR/EoRR
// markers stop a legacy refresh or `clear bgp rib out` as soon as the captured
// destination Session retires, and that the uncaptured zero-session form falls
// back to dispatchPeerAction rather than sending an unbound PeerMarker.
//
// VALIDATES: RFC 7313 Section 4 -- a captured destination Session that ends
// after BoRR receives no subsequent routes and no EoRR; an uncaptured peer
// (session == 0) uses dispatchPeerAction without issuing an unbound PeerMarker.
// PREVENTS: an unbound EoRR leaking onto a replacement Session or same-address
// sibling after the original destination Session drops mid-refresh.
func TestLegacyRefreshMarkersBoundAndStopOnRetiredSession(t *testing.T) {
	const (
		destinationOwner   uint64 = 1
		destinationSession uint64 = 2252
		successorSession   uint64 = 2253
		sourceOwner        uint64 = 3
	)
	forward := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	source := bgptypes.ReplaySource{Peer: "10.0.0.9", Owner: sourceOwner, ConnectionID: 41, Message: 77}
	destination := netip.MustParseAddr(prePolicyDestination)

	setupCaptured := func(t *testing.T) *RIBManager {
		t.Helper()
		r := newMPHopRIB(t)
		sendPrePolicy(t, r, true, 10, forward)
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
		r.peerMu.Unlock()
		return r
	}

	t.Run("legacy refresh stops after BoRR when session replaced", func(t *testing.T) {
		r := setupCaptured(t)
		var inputs []rpc.UpdateRouteInput
		r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
			inputs = append(inputs, input)
			if input.PeerMarker == peerMarkerBoRR {
				r.peerMu.Lock()
				r.peerMeta[destinationOwner].refreshSession = successorSession
				r.peerMu.Unlock()
			}
			return nil
		}
		r.updateHook = func(string, map[string]any) {}
		r.dispatchHook = func(string) {}

		r.handleRefreshStructured(&rpc.StructuredEvent{
			PeerAddress: prePolicyDestination, PeerOwner: destinationOwner,
			DestinationSession: destinationSession,
			RawMessage:         &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
		})
		if len(inputs) != 1 || inputs[0].PeerMarker != peerMarkerBoRR {
			t.Fatalf("expected only bound BoRR before session replacement halted replay, got %+v", inputs)
		}
	})

	t.Run("legacy refresh stops when engine retires session on BoRR", func(t *testing.T) {
		r := setupCaptured(t)
		var inputs []rpc.UpdateRouteInput
		r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
			inputs = append(inputs, input)
			return rpc.ErrTargetSessionRetired
		}
		r.updateHook = func(string, map[string]any) {}
		r.dispatchHook = func(string) {}

		r.handleRefreshStructured(&rpc.StructuredEvent{
			PeerAddress: prePolicyDestination, PeerOwner: destinationOwner,
			DestinationSession: destinationSession,
			RawMessage:         &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
		})
		if len(inputs) != 1 || inputs[0].PeerMarker != peerMarkerBoRR {
			t.Fatalf("expected retired BoRR to abort routes and EoRR, got %+v", inputs)
		}
	})

	t.Run("clear bgp rib out stops when engine retires session on BoRR", func(t *testing.T) {
		r := setupCaptured(t)
		var inputs []rpc.UpdateRouteInput
		r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
			inputs = append(inputs, input)
			return rpc.ErrTargetSessionRetired
		}
		r.updateHook = func(string, map[string]any) {}
		r.dispatchHook = func(string) {}

		result, ok := r.outboundResend(prePolicyDestination, "").(map[string]any)
		if !ok {
			t.Fatalf("outboundResend returned %T, want map[string]any", result)
		}
		if len(inputs) != 1 || inputs[0].PeerMarker != peerMarkerBoRR {
			t.Fatalf("expected retired BoRR to abort clear bgp rib out routes and EoRR, got %+v", inputs)
		}
		if result["resent"] != 0 || result["refused"] != 2 {
			t.Fatalf("outboundResend counts = %v, want resent=0 refused=2", result)
		}
	})

	t.Run("uncaptured zero session keeps unbound dispatchPeerAction", func(t *testing.T) {
		r := newMPHopRIB(t)
		var dispatched []string
		r.dispatchHook = func(command string) { dispatched = append(dispatched, command) }
		r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
			t.Fatalf("uncaptured marker must not call updateRouteRequest: %+v", input)
			return nil
		}
		if err := r.sendRefreshMarker(uncapturedDestination(prePolicyDestination), peerMarkerBoRR, family.IPv4Unicast); err != nil {
			t.Fatalf("sendRefreshMarker returned error: %v", err)
		}
		want := "request peer " + prePolicyDestination + " borr ipv4/unicast"
		if len(dispatched) != 1 || dispatched[0] != want {
			t.Fatalf("dispatched = %v, want [%q]", dispatched, want)
		}
	})
}
