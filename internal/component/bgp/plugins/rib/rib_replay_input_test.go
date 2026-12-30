package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"log/slog"
	"net/netip"
	"strings"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// replayRequest is one update-route request a replay producer issued.
type replayRequest struct {
	command string
	meta    map[string]any
}

// captureReplayRequests records every route request r issues, leaving out the
// cursor reset, which carries no metadata.
func captureReplayRequests(r *RIBManager) *[]replayRequest {
	requests := &[]replayRequest{}
	r.updateHook = func(command string, meta map[string]any) {
		if meta == nil {
			return
		}
		*requests = append(*requests, replayRequest{command: command, meta: meta})
	}
	r.dispatchHook = func(string) {}
	return requests
}

// requireReplayInput fails unless meta is a replay under receipt 10 carrying
// exactly the export input want (nil for a route that recorded none).
func requireReplayInput(t *testing.T, meta map[string]any, want *wireu.PrePolicyInput) {
	t.Helper()
	if meta[metaKeyReplay] != true || meta[bgptypes.SentOwnerMessageMeta] != "10" {
		t.Fatalf("request is not a replay under receipt 10: %v", meta)
	}
	keys := []string{bgptypes.PrePolicyRailMeta, bgptypes.PrePolicyASN4Meta, bgptypes.PrePolicyAttributesMeta,
		bgptypes.PrePolicyMPNextHopMeta, bgptypes.PrePolicyMetaMeta}
	if want == nil {
		for _, key := range keys {
			if _, present := meta[key]; present {
				t.Fatalf("a route with no recorded input carries %s: %v", key, meta)
			}
		}
		return
	}
	if meta[bgptypes.PrePolicyRailMeta] != want.Rail.String() {
		t.Fatalf("rail %v, want %s", meta[bgptypes.PrePolicyRailMeta], want.Rail)
	}
	if meta[bgptypes.PrePolicyASN4Meta] != want.ASN4 {
		t.Fatalf("width %v, want %v", meta[bgptypes.PrePolicyASN4Meta], want.ASN4)
	}
	if meta[bgptypes.PrePolicyAttributesMeta] != hex.EncodeToString(want.Attributes) {
		t.Fatalf("attributes %v, want %x", meta[bgptypes.PrePolicyAttributesMeta], want.Attributes)
	}
	if _, present := meta[bgptypes.PrePolicyMPNextHopMeta]; present {
		t.Fatalf("a legacy section carries an MP next hop: %v", meta)
	}
	if _, present := meta[bgptypes.PrePolicyMetaMeta]; present {
		t.Fatalf("a route with no policy metadata carries pre-policy-meta: %v", meta)
	}
}

// TestReplayRequestCarriesExportInput stores one sent UPDATE of two routes
// with each input shape, over both sent transports, and reads the metadata of
// the request every replay producer then issues.
//
// VALIDATES: AC-1, AC-2, AC-4 (RIB half) -- the grouped resend, the legacy
// refresh, the configured refresh and the peer-up replay each hand the engine
// the recorded rail, width (false kept) and the input block itself: the
// distinct block, the sent block for an equal input, the empty string for an
// empty one. A route with no recorded input is refused by every collector.
// PREVENTS: a producer restating a held route with the sent view alone, which
// export policy then judges a second time.
func TestReplayRequestCarriesExportInput(t *testing.T) {
	distinct := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: prePolicyInputAttrs}
	shared := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: false}
	empty := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: []byte{}}
	sharedWant := shared
	sharedWant.Attributes = prePolicySentAttrs
	for _, tc := range []struct {
		name   string
		stored wireu.PrePolicyInput
		want   *wireu.PrePolicyInput
	}{
		{name: "distinct", stored: distinct, want: &distinct},
		{name: "shared", stored: shared, want: &sharedWant},
		{name: "empty", stored: empty, want: &empty},
		{name: "unrecorded"},
	} {
		for transport, structured := range mpHopTransports() {
			t.Run(tc.name+"/"+transport, func(t *testing.T) {
				r := newMPHopRIB(t)
				sendPrePolicy(t, r, structured, 10, tc.stored)
				requests := captureReplayRequests(r)

				r.peerMu.RLock()
				groups := r.collectGroupedRibOutRoutes(1)
				routes := r.collectRibOutRoutes(1, family.IPv4Unicast)
				r.peerMu.RUnlock()
				if tc.want == nil {
					if len(groups) != 0 || len(routes) != 0 {
						t.Fatalf("unrecorded input collected %d groups and %d routes, want 0", len(groups), len(routes))
					}
					return
				}
				if len(groups) != 1 || len(groups[0].Prefixes) != 2 || len(routes) != 2 {
					t.Fatalf("collected %d groups and %d routes, want one group of two and two routes", len(groups), len(routes))
				}

				resent, refused := r.resendRoutesWithCursor(uncapturedDestination(prePolicyDestination), groups)
				if resent != 2 || refused != 0 || len(*requests) != 1 {
					t.Fatalf("grouped resend sent %d, refused %d in %d requests", resent, refused, len(*requests))
				}
				requireReplayInput(t, (*requests)[0].meta, tc.want)

				*requests = nil
				r.sendRoutes(uncapturedDestination(prePolicyDestination), routes)
				if len(*requests) != 2 {
					t.Fatalf("legacy refresh issued %d requests, want 2", len(*requests))
				}
				for _, request := range *requests {
					requireReplayInput(t, request.meta, tc.want)
				}

				*requests = nil
				r.runPeerUpReplay(t.Context(), &peerUpReplay{address: prePolicyDestination, cameUp: true, groups: groups, initialReplay: 99})
				if len(*requests) != 1 || (*requests)[0].meta[bgptypes.InitialReplayMeta] != "99" {
					t.Fatalf("peer-up replay issued %v", *requests)
				}
				requireReplayInput(t, (*requests)[0].meta, tc.want)

				var configured rpc.UpdateRouteInput
				send := func(_ context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					configured = input
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				if err := sendConfiguredRefreshRoute(t.Context(), rpc.SelectRefreshInput{PeerOwner: 1, DestinationSession: 5,
					Destination: prePolicyDestination}, routes[0], send); err != nil {
					t.Fatal(err)
				}
				requireReplayInput(t, configured.Meta, tc.want)
			})
		}
	}
}

// TestReplayGroupsSplitOnExportInput proves two held routes that share one
// sent block form one replay group only while they share one export input.
//
// VALIDATES: the replay group key holds the input, so one request restates
// one input.
// PREVENTS: a route replayed with its neighbor's input because their sent
// attributes are equal.
func TestReplayGroupsSplitOnExportInput(t *testing.T) {
	r := newMPHopRIB(t)
	sendPrePolicy(t, r, true, 10, wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true,
		AttributesDistinct: true, Attributes: prePolicyInputAttrs})

	r.peerMu.Lock()
	together := r.collectGroupedRibOutRoutes(1)
	// Give one of the two entries another input width: same sent block, same
	// input bytes, a different input.
	changedOne := false
	r.ribOut.UpdateFamily(1, family.IPv4Unicast, func(_ ribOutKey, entry *ribOutEntry) (bool, bool) {
		if changedOne {
			return false, false
		}
		entry.InputASN4 = false
		changedOne = true
		return true, false
	})
	apart := r.collectGroupedRibOutRoutes(1)
	r.peerMu.Unlock()

	if len(together) != 1 || len(together[0].Prefixes) != 2 {
		t.Fatalf("equal inputs formed %d groups, want one of two routes", len(together))
	}
	if len(apart) != 2 {
		t.Fatalf("distinct inputs formed %d groups, want 2", len(apart))
	}
	widths := map[bool]int{}
	for _, group := range apart {
		if len(group.Prefixes) != 1 {
			t.Fatalf("a split group holds %d routes, want 1", len(group.Prefixes))
		}
		widths[group.Route.PrePolicy.ASN4]++
	}
	if widths[true] != 1 || widths[false] != 1 {
		t.Fatalf("groups carry widths %v, want one of each", widths)
	}
}

// TestReplayRefusesUnrecordedInput proves every RIB replay collector leaves
// an unrecorded entry out, logs a coded WARN with its doctor code and fix,
// keeps a configured refresh open, and still replays recorded sibling routes.
//
// VALIDATES: AC-3, R-4 -- an unrecorded Adj-RIB-Out entry is refused by
// collectGroupedRibOutRoutes, collectPeerUpReplay, collectRibOutRoutes and
// replayConfiguredSent rather than falling back to the sent view.
// PREVENTS: a refresh or resend applying export policy to post-policy bytes a
// second time when no export input was recorded.
func TestReplayRefusesUnrecordedInput(t *testing.T) {
	prev := logger()
	var logs bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { SetLogger(prev) })

	r := newMPHopRIB(t)
	sendPrePolicy(t, r, true, 10, wireu.PrePolicyInput{})

	r.peerMu.Lock()
	// Mark one of the two entries as recorded, leaving the other unrecorded,
	// so we prove refusal is per-entry and does not drop recorded siblings.
	var recordedKey ribOutKey
	recordedOne := false
	r.ribOut.UpdateFamily(1, family.IPv4Unicast, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if !recordedOne {
			entry.InputKind = ribOutInputSharesSent
			entry.InputRail = wireu.PrePolicyRailAnnounce
			entry.InputASN4 = true
			entry.ConfigStatic = false
			entry.Selected = true
			recordedKey = key
			recordedOne = true
			return true, false
		}
		if key != recordedKey {
			entry.ConfigStatic = false
			entry.Selected = true
			return true, false
		}
		return false, false
	})
	groups := r.collectGroupedRibOutRoutes(1)
	peerUp := r.collectPeerUpReplay(1, true)
	routes := r.collectRibOutRoutes(1, family.IPv4Unicast)
	r.peerMu.Unlock()

	if len(groups) != 1 || len(groups[0].Prefixes) != 1 || groups[0].Prefixes[0] != recordedKey.Prefix.String() {
		t.Fatalf("collectGroupedRibOutRoutes returned %+v, want only recorded sibling %s", groups, recordedKey.Prefix)
	}
	if len(peerUp) != 1 || len(peerUp[0].Prefixes) != 1 || peerUp[0].Prefixes[0] != recordedKey.Prefix.String() {
		t.Fatalf("collectPeerUpReplay returned %+v, want only recorded sibling %s", peerUp, recordedKey.Prefix)
	}
	if len(routes) != 1 || routes[0].Prefix != recordedKey.Prefix.String() {
		t.Fatalf("collectRibOutRoutes returned %+v, want only recorded sibling %s", routes, recordedKey.Prefix)
	}
	logged := logs.String()
	if !strings.Contains(logged, codeDoctorBGPSelectedOutput) || !strings.Contains(logged, "ze show rib bgp | status") {
		t.Fatalf("expected coded WARN with fix line, got %q", logged)
	}

	// Configured refresh MUST refuse an unrecorded configured entry and send nothing.
	rCfg := newMPHopRIB(t)
	peer := netip.MustParseAddr(prePolicyDestination)
	rCfg.peerMu.Lock()
	rCfg.peerUp[1] = true
	rCfg.peerMeta[1] = &peerMetadata{Address: peer, Session: 5, refreshOwner: 1, refreshSession: 5, refreshOrdinary: true}
	rCfg.peerMu.Unlock()
	sendPrePolicy(t, rCfg, true, 10, wireu.PrePolicyInput{})
	rCfg.peerMu.Lock()
	rCfg.ribOut.UpdateFamily(1, family.IPv4Unicast, func(_ ribOutKey, entry *ribOutEntry) (bool, bool) {
		entry.DestinationSession = 5
		return true, false
	})
	rCfg.peerMu.Unlock()

	sent := 0
	state := &selectedConfiguredRefresh{}
	err := rCfg.replayConfiguredSent(t.Context(), rpc.SelectRefreshInput{
		PeerOwner: 1, DestinationSession: 5, Destination: prePolicyDestination, Family: family.IPv4Unicast.String(),
	}, state, func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		sent++
		return &rpc.UpdateRouteOutput{Announced: 1}, nil
	})
	if err == nil {
		t.Fatal("replayConfiguredSent succeeded for unrecorded entries, want refusal error")
	}
	if sent != 0 {
		t.Fatalf("replayConfiguredSent dispatched %d sends for unrecorded entries, want 0", sent)
	}
}
