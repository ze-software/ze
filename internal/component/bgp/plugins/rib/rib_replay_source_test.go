// Design: docs/architecture/bgp/replay-cursor.md -- the received revision a forward-rail replay request names
package rib

import (
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
)

// replaySourceKeys are the request members that name a received revision.
var replaySourceKeys = []string{bgptypes.ReplaySourcePeerMeta, bgptypes.SourceOwnerMeta, bgptypes.SourceConnectionMeta,
	bgptypes.ReplaySourceMessageMeta, bgptypes.ReplaySourcePathMeta}

// stampReplaySource records source on every Adj-RIB-Out entry destination 1
// holds for IPv4 unicast, as the sent event of a forwarded route does.
func stampReplaySource(r *RIBManager, source bgptypes.ReplaySource) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	r.ribOut.UpdateFamily(1, family.IPv4Unicast, func(_ ribOutKey, entry *ribOutEntry) (bool, bool) {
		entry.SourcePeer, entry.SourceOwner = source.Peer, source.Owner
		entry.SourceConnectionID, entry.SourceMessageID = source.ConnectionID, source.Message
		entry.SourcePath, entry.SourceAddPath = source.Path, source.AddPath
		return true, false
	})
}

// TestForwardReplayNamesReceivedSource stores one sent UPDATE of two routes
// whose input the forward rail recorded, and reads the request the grouped
// resend and the legacy refresh then issue.
//
// VALIDATES: AC-4 (RIB half) -- a replay of a received route names the source
// peer, owner, connection and received message beside its export input, and
// the source's Path Identifier only for an ADD-PATH source; a replay of an
// originated route names none.
// PREVENTS: the engine being handed a received route with no source to verify,
// which it could only send through the originate gate.
func TestForwardReplayNamesReceivedSource(t *testing.T) {
	forward := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	source := bgptypes.ReplaySource{Peer: "10.0.0.9", Owner: 3, ConnectionID: 41, Message: 77, Path: 5, AddPath: true}
	want := map[string]any{bgptypes.ReplaySourcePeerMeta: "10.0.0.9", bgptypes.SourceOwnerMeta: "3",
		bgptypes.SourceConnectionMeta: "41", bgptypes.ReplaySourceMessageMeta: "77", bgptypes.ReplaySourcePathMeta: "5"}

	requireSource := func(t *testing.T, meta map[string]any, want map[string]any) {
		t.Helper()
		for _, key := range replaySourceKeys {
			wanted, named := want[key]
			got, present := meta[key]
			if named != present || got != wanted {
				t.Fatalf("%s is %v (present %v), want %v (present %v): %v", key, got, present, wanted, named, meta)
			}
		}
	}

	for transport, structured := range mpHopTransports() {
		t.Run("add-path source/"+transport, func(t *testing.T) {
			r := newMPHopRIB(t)
			sendPrePolicy(t, r, structured, 10, forward)
			stampReplaySource(r, source)
			requests := captureReplayRequests(r)
			r.peerMu.RLock()
			groups := r.collectGroupedRibOutRoutes(1)
			routes := r.collectRibOutRoutes(1, family.IPv4Unicast)
			r.peerMu.RUnlock()
			if len(groups) != 1 || len(routes) != 2 {
				t.Fatalf("collected %d groups and %d routes, want one group and two routes", len(groups), len(routes))
			}
			if resent, refused := r.resendRoutesWithCursor(uncapturedDestination(prePolicyDestination), groups); resent != 2 || refused != 0 || len(*requests) != 1 {
				t.Fatalf("grouped resend sent %d, refused %d in %d requests", resent, refused, len(*requests))
			}
			requireReplayInput(t, (*requests)[0].meta, &forward)
			requireSource(t, (*requests)[0].meta, want)

			*requests = nil
			r.sendRoutes(uncapturedDestination(prePolicyDestination), routes)
			if len(*requests) != 2 {
				t.Fatalf("legacy refresh issued %d requests, want 2", len(*requests))
			}
			for _, request := range *requests {
				requireSource(t, request.meta, want)
			}
		})
	}

	t.Run("source without add-path names no identifier", func(t *testing.T) {
		r := newMPHopRIB(t)
		sendPrePolicy(t, r, true, 10, forward)
		plain := source
		plain.Path, plain.AddPath = 0, false
		stampReplaySource(r, plain)
		requests := captureReplayRequests(r)
		r.peerMu.RLock()
		groups := r.collectGroupedRibOutRoutes(1)
		r.peerMu.RUnlock()
		if resent, _ := r.resendRoutesWithCursor(uncapturedDestination(prePolicyDestination), groups); resent != 2 || len(*requests) != 1 {
			t.Fatalf("grouped resend sent %d in %d requests", resent, len(*requests))
		}
		wantPlain := map[string]any{bgptypes.ReplaySourcePeerMeta: "10.0.0.9", bgptypes.SourceOwnerMeta: "3",
			bgptypes.SourceConnectionMeta: "41", bgptypes.ReplaySourceMessageMeta: "77"}
		requireSource(t, (*requests)[0].meta, wantPlain)
	})

	t.Run("originated route names no source", func(t *testing.T) {
		r := newMPHopRIB(t)
		announce := forward
		announce.Rail = wireu.PrePolicyRailAnnounce
		sendPrePolicy(t, r, true, 10, announce)
		stampReplaySource(r, source)
		requests := captureReplayRequests(r)
		r.peerMu.RLock()
		groups := r.collectGroupedRibOutRoutes(1)
		r.peerMu.RUnlock()
		if resent, _ := r.resendRoutesWithCursor(uncapturedDestination(prePolicyDestination), groups); resent != 2 || len(*requests) != 1 {
			t.Fatalf("grouped resend sent %d in %d requests", resent, len(*requests))
		}
		requireSource(t, (*requests)[0].meta, nil)
	})
}

// TestForwardReplayWithoutSourceIsWithheld removes one member of the received
// revision at a time from a held forwarded route and asks every collector for
// its replay.
//
// VALIDATES: AC-4 -- "A replay lacking a valid held/source fence writes
// nothing": a received route whose sent record does not name its source peer,
// owner, connection or message is left out of the replay, so no request for it
// reaches the engine.
// PREVENTS: a received route replayed with a partial source, or with its
// forward-rail input and no source at all.
func TestForwardReplayWithoutSourceIsWithheld(t *testing.T) {
	forward := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	whole := bgptypes.ReplaySource{Peer: "10.0.0.9", Owner: 3, ConnectionID: 41, Message: 77}
	for name, strip := range map[string]func(*bgptypes.ReplaySource){
		"no source at all": func(source *bgptypes.ReplaySource) { *source = bgptypes.ReplaySource{} },
		"no peer":          func(source *bgptypes.ReplaySource) { source.Peer = "" },
		"no owner":         func(source *bgptypes.ReplaySource) { source.Owner = 0 },
		"no connection":    func(source *bgptypes.ReplaySource) { source.ConnectionID = 0 },
		"no message":       func(source *bgptypes.ReplaySource) { source.Message = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			r := newMPHopRIB(t)
			sendPrePolicy(t, r, true, 10, forward)
			source := whole
			strip(&source)
			stampReplaySource(r, source)
			requests := captureReplayRequests(r)
			r.peerMu.RLock()
			groups := r.collectGroupedRibOutRoutes(1)
			routes := r.collectRibOutRoutes(1, family.IPv4Unicast)
			r.peerMu.RUnlock()
			if len(groups) != 0 || len(routes) != 0 {
				t.Fatalf("collected %d groups and %d routes of a received route with %s, want none", len(groups), len(routes), name)
			}
			r.resendRoutesWithCursor(uncapturedDestination(prePolicyDestination), groups)
			r.sendRoutes(uncapturedDestination(prePolicyDestination), routes)
			if len(*requests) != 0 {
				t.Fatalf("a received route with %s was replayed: %v", name, *requests)
			}
		})
	}
}
