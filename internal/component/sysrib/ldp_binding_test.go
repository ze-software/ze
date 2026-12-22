// Design: docs/architecture/rib/unified-locrib.md -- LDP label-binding decoration and PathMTU in sysrib.
// Related: ldp_binding.go -- binding store, per-path decoration, and replay request.

package sysrib

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type ldpBindingTestProtocols struct {
	ospf, isis, static, bgp, rsvpte, connected redistevents.ProtocolID
}

func registerLDPBindingTestProtocols(t *testing.T) ldpBindingTestProtocols {
	t.Helper()
	t.Cleanup(redistevents.PreserveForTest())
	ids := ldpBindingTestProtocols{
		ospf:      redistevents.RegisterProtocol("ospf"),
		isis:      redistevents.RegisterProtocol("isis"),
		static:    redistevents.RegisterProtocol("static"),
		bgp:       redistevents.RegisterProtocol("bgp"),
		rsvpte:    redistevents.RegisterProtocol("rsvp-te"),
		connected: redistevents.RegisterProtocol("connected"),
	}
	redistevents.RegisterLDPDecoratable(ids.ospf)
	redistevents.RegisterLDPDecoratable(ids.isis)
	redistevents.RegisterLDPDecoratable(ids.static)
	redistevents.RegisterOSInstalled(ids.connected)
	return ids
}

func makeLabelBindingEnvelope(t *testing.T, batch mplsfib.LabelBindingBatch) string {
	t.Helper()
	payload, err := json.Marshal(batch)
	if err != nil {
		t.Fatalf("marshal binding batch: %v", err)
	}
	env, err := json.Marshal(rpc.EventEnvelope{
		Namespace: mplsfib.Namespace,
		Event:     mplsfib.EventLabelBinding,
		Payload:   payload,
	})
	if err != nil {
		t.Fatalf("marshal binding envelope: %v", err)
	}
	return string(env)
}

// VALIDATES: AC-1, AC-2, AC-3, AC-4, AC-5 -- sysrib decorates unlabeled
// LDPDecoratable unicast routes (primary and ECMP independently) only when the
// resolved next hop matches the advertising LDP peer (RFC 5036 Section 3.5.7),
// never decorates connected/bgp/rsvp-te/already-labeled/SRv6/discard routes or
// mismatched next hops, updates in place on relabel/withdraw/Implicit NULL/
// peer-down without withdrawing the route, and breaks multi-peer ties by lowest
// PeerID.
// PREVENTS: LDP bindings clobbering better routes, decorating ineligible
// routes, emitting Implicit NULL label 3, or deleting IGP routes on withdraw.
func TestSysRIBDecoratesEligibleRoutesWithLDPBindings(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	s := newSysRIB()

	applySelected := func(prefix netip.Prefix, path locrib.Path, ecmp []locrib.NextHop, members []projectionMemberMetadata) []outgoingChange {
		t.Helper()
		prepared, err := prepareRouteViewSelectedMetadata(&locrib.Change{
			TableID: mainTable,
			Kind:    locrib.ChangeAdd,
			Family:  family.IPv4Unicast,
			Prefix:  prefix,
			Best:    path,
			ECMP:    ecmp,
		}, members)
		if err != nil {
			t.Fatalf("prepare selected %s: %v", prefix, err)
		}
		batches, err := s.applySelectedBatch([]routeViewSelectedChange{prepared})
		if err != nil {
			t.Fatalf("apply selected %s: %v", prefix, err)
		}
		return batches[family.IPv4Unicast]
	}

	nh1 := netip.MustParseAddr("192.0.2.1")
	nh2 := netip.MustParseAddr("192.0.2.2")
	nhOther := netip.MustParseAddr("192.0.2.9")

	// AC-2: OSPF route via nh1 -> plain -> label 16 -> relabel 17 -> Implicit NULL (plain) -> label 18 -> withdraw-peer (plain).
	ospfPfx := netip.MustParsePrefix("10.1.0.0/24")
	out := applySelected(ospfPfx, locrib.Path{Source: ids.ospf, AdminDistance: 110, Metric: 10, NextHop: nh1}, nil, nil)
	if len(out) != 1 || out[0].Action != routeaction.Add || len(out[0].Labels) != 0 {
		t.Fatalf("initial OSPF install = %+v, want unlabeled Add", out)
	}

	changes := s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      ospfPfx,
			PeerID:   "10.0.0.1",
			NextHops: []netip.Addr{nh1},
			Label:    16,
		}},
	}})
	got := changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update || !slices.Equal(got[0].Labels, []uint32{16}) {
		t.Fatalf("after LDP add(16): %+v, want Update with [16]", got)
	}

	// Relabel 16 -> 17 updates in place.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      ospfPfx,
			PeerID:   "10.0.0.1",
			NextHops: []netip.Addr{nh1},
			Label:    17,
		}},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update || !slices.Equal(got[0].Labels, []uint32{17}) {
		t.Fatalf("after LDP relabel(17): %+v, want Update with [17]", got)
	}

	// RFC 3032 Section 2.1: Implicit NULL (3) restores plain IP without withdrawing the OSPF route.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      ospfPfx,
			PeerID:   "10.0.0.1",
			NextHops: []netip.Addr{nh1},
			Label:    3,
		}},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update || len(got[0].Labels) != 0 {
		t.Fatalf("after LDP Implicit NULL(3): %+v, want unlabeled Update", got)
	}

	// Deterministic lowest-PeerID tie-break, then withdraw-peer.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{
			{Action: mplsfib.LabelBindingAdd, FEC: ospfPfx, PeerID: "10.0.0.9", NextHops: []netip.Addr{nh1}, Label: 29},
			{Action: mplsfib.LabelBindingAdd, FEC: ospfPfx, PeerID: "10.0.0.2", NextHops: []netip.Addr{nh1}, Label: 22},
		},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || !slices.Equal(got[0].Labels, []uint32{22}) {
		t.Fatalf("lowest PeerID tie-break = %+v, want [22]", got)
	}
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{
			{Action: mplsfib.LabelBindingWithdrawPeer, PeerID: "10.0.0.2"},
		},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || !slices.Equal(got[0].Labels, []uint32{29}) {
		t.Fatalf("after withdraw-peer 10.0.0.2 = %+v, want fallback to [29]", got)
	}
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{
			{Action: mplsfib.LabelBindingWithdraw, FEC: ospfPfx, PeerID: "10.0.0.9"},
		},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update || len(got[0].Labels) != 0 {
		t.Fatalf("after withdraw last peer = %+v, want unlabeled Update", got)
	}

	// AC-3: Mismatched next hop, absent FEC, connected, plain BGP, BGP-LU, RSVP-TE, already-labeled OSPF SR, SRv6, and discard routes are NOT decorated.
	absentPfx := netip.MustParsePrefix("10.99.0.0/24")
	mismatchPfx := netip.MustParsePrefix("10.2.0.0/24")
	bgpPfx := netip.MustParsePrefix("10.3.0.0/24")
	bgpLUPfx := netip.MustParsePrefix("10.4.0.0/24")
	ospfSRPfx := netip.MustParsePrefix("10.5.0.0/24")
	rsvptePfx := netip.MustParsePrefix("10.6.0.0/24")
	srv6Pfx := netip.MustParsePrefix("10.7.0.0/24")
	blackholePfx := netip.MustParsePrefix("10.8.0.0/24")
	connPfx := netip.MustParsePrefix("10.9.0.0/24")

	applySelected(mismatchPfx, locrib.Path{Source: ids.ospf, AdminDistance: 110, NextHop: nhOther}, nil, nil)
	applySelected(bgpPfx, locrib.Path{Source: ids.bgp, AdminDistance: 20, NextHop: nh1, IsBGP: true, IsEBGP: true}, nil, nil)
	applySelected(bgpLUPfx, locrib.Path{Source: ids.bgp, AdminDistance: 20, NextHop: nh1, Labels: []uint32{500}, IsBGP: true, IsEBGP: true}, nil, nil)
	applySelected(ospfSRPfx, locrib.Path{Source: ids.ospf, AdminDistance: 110, NextHop: nh1, Labels: []uint32{16001}}, nil, nil)
	applySelected(rsvptePfx, locrib.Path{Source: ids.rsvpte, AdminDistance: 100, NextHop: nh1}, nil, nil)
	applySelected(srv6Pfx, locrib.Path{Source: ids.ospf, AdminDistance: 110, NextHop: nh1, SRv6SID: netip.MustParseAddr("2001:db8::1")}, nil, nil)
	applySelected(blackholePfx, locrib.Path{Source: ids.static, AdminDistance: 10, RouteType: routetype.Blackhole}, nil, nil)
	applySelected(connPfx, locrib.Path{Source: ids.connected, AdminDistance: 5, Interface: "eth0"}, nil, nil)

	ineligible := []netip.Prefix{absentPfx, mismatchPfx, bgpPfx, bgpLUPfx, ospfSRPfx, rsvptePfx, srv6Pfx, blackholePfx, connPfx}
	batch := make([]mplsfib.LabelBinding, 0, len(ineligible))
	for _, pfx := range ineligible {
		batch = append(batch, mplsfib.LabelBinding{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      pfx,
			PeerID:   "10.0.0.1",
			NextHops: []netip.Addr{nh1},
			Label:    42,
		})
	}
	if changes := s.applyLabelBindings([]mplsfib.LabelBindingBatch{{Bindings: batch}}); len(changes) != 0 {
		t.Fatalf("ineligible prefixes produced unexpected changes: %+v", changes)
	}

	// AC-4: Unlabeled static winner IS decorated when its next hop matches.
	staticPfx := netip.MustParsePrefix("10.12.0.0/24")
	applySelected(staticPfx, locrib.Path{Source: ids.static, AdminDistance: 10, NextHop: nh1}, nil, nil)
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{
			Action:   mplsfib.LabelBindingAdd,
			FEC:      staticPfx,
			PeerID:   "10.0.0.1",
			NextHops: []netip.Addr{nh1},
			Label:    16,
		}},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Protocol != "static" || !slices.Equal(got[0].Labels, []uint32{16}) {
		t.Fatalf("static decoration = %+v, want static Update with [16]", got)
	}

	// AC-5: ECMP primary (nh1) and sibling (nh2) decorated independently, plus cross-protocol non-decoratable sibling left unlabeled.
	ecmpPfx := netip.MustParsePrefix("10.13.0.0/24")
	nh3 := netip.MustParseAddr("192.0.2.3")
	applySelected(ecmpPfx,
		locrib.Path{Source: ids.ospf, AdminDistance: 110, Metric: 10, NextHop: nh1},
		[]locrib.NextHop{{Addr: nh2}, {Addr: nh3}},
		[]projectionMemberMetadata{{source: ids.ospf}, {source: ids.bgp}},
	)
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{
			{Action: mplsfib.LabelBindingAdd, FEC: ecmpPfx, PeerID: "10.0.0.1", NextHops: []netip.Addr{nh1}, Label: 16},
			{Action: mplsfib.LabelBindingAdd, FEC: ecmpPfx, PeerID: "10.0.0.2", NextHops: []netip.Addr{nh2}, Label: 26},
			{Action: mplsfib.LabelBindingAdd, FEC: ecmpPfx, PeerID: "10.0.0.3", NextHops: []netip.Addr{nh3}, Label: 36},
		},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update {
		t.Fatalf("ECMP decoration = %+v, want one Update", got)
	}
	if !slices.Equal(got[0].Labels, []uint32{16}) {
		t.Fatalf("ECMP primary labels = %v, want [16]", got[0].Labels)
	}
	if len(got[0].ECMPPaths) != 2 {
		t.Fatalf("ECMP members = %+v, want 2", got[0].ECMPPaths)
	}
	if got[0].ECMPPaths[0].NextHop != nh2 || !slices.Equal(got[0].ECMPPaths[0].Labels, []uint32{26}) {
		t.Fatalf("ECMP ospf sibling = %+v, want nh2 with [26]", got[0].ECMPPaths[0])
	}
	if got[0].ECMPPaths[1].NextHop != nh3 || len(got[0].ECMPPaths[1].Labels) != 0 {
		t.Fatalf("ECMP bgp sibling = %+v, want nh3 unlabeled", got[0].ECMPPaths[1])
	}

	// Withdraw peer 10.0.0.2 -> nh1 stays [16], nh2 becomes unlabeled.
	changes = s.applyLabelBindings([]mplsfib.LabelBindingBatch{{
		Bindings: []mplsfib.LabelBinding{{Action: mplsfib.LabelBindingWithdraw, FEC: ecmpPfx, PeerID: "10.0.0.2"}},
	}})
	got = changes[family.IPv4Unicast]
	if len(got) != 1 || !slices.Equal(got[0].Labels, []uint32{16}) || len(got[0].ECMPPaths[0].Labels) != 0 {
		t.Fatalf("after ECMP sibling withdraw = %+v, want primary [16] and nh2 unlabeled", got)
	}
}

// VALIDATES: AC-7 -- PathMTU propagates through routeViewCopyEntry,
// projectionPath, prepareRouteViewSelectedMetadata, and fibChange; a
// PathMTU-only update is never suppressed as a no-op by recomputeForwarding.
// PREVENTS: RSVP-TE ingress LSP PathMTU being dropped or ignored on update.
func TestSysRIBPathMTUPropagationAndChangeDetection(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)
	pfx := netip.MustParsePrefix("10.50.0.0/24")
	nh := netip.MustParseAddr("192.0.2.50")

	// External wire path: locrib -> RouteViewEntry -> selectedProjection -> protocolRoute -> BestChangeEntry.
	group := locrib.PathGroup{
		Paths: []locrib.Path{{
			Source:        ids.rsvpte,
			AdminDistance: 100,
			NextHop:       nh,
			Labels:        []uint32{200},
			PathMTU:       1400,
		}},
		Best: 0,
	}
	var wire rpc.RouteViewEntry
	if err := routeViewCopyEntry(mainTable, family.IPv4Unicast, pfx, &group, &wire); err != nil {
		t.Fatalf("routeViewCopyEntry: %v", err)
	}
	if wire.Path.PathMTU != 1400 {
		t.Fatalf("wire PathMTU = %d, want 1400", wire.Path.PathMTU)
	}
	var proj selectedProjectionPath
	if err := projectionPath(&wire.Path, &proj); err != nil {
		t.Fatalf("projectionPath: %v", err)
	}
	if proj.path.PathMTU != 1400 {
		t.Fatalf("projected PathMTU = %d, want 1400", proj.path.PathMTU)
	}

	s := newSysRIB()
	first, err := prepareRouteViewSelected(&locrib.Change{TableID: mainTable, Kind: locrib.ChangeAdd, Family: family.IPv4Unicast, Prefix: pfx, Best: proj.path})
	if err != nil {
		t.Fatalf("prepare first: %v", err)
	}
	batches, err := s.applySelectedBatch([]routeViewSelectedChange{first})
	if err != nil {
		t.Fatalf("apply first: %v", err)
	}
	if len(batches[family.IPv4Unicast]) != 1 || batches[family.IPv4Unicast][0].PathMTU != 1400 {
		t.Fatalf("first BestChange = %+v, want PathMTU 1400", batches[family.IPv4Unicast])
	}

	// Same route with unchanged PathMTU is a no-op.
	if again, err := s.applySelectedBatch([]routeViewSelectedChange{first}); err != nil || len(again[family.IPv4Unicast]) != 0 {
		t.Fatalf("unchanged PathMTU re-emitted: %+v err=%v", again, err)
	}

	// PathMTU-only change (1400 -> 1380) must emit an Update.
	proj.path.PathMTU = 1380
	second, err := prepareRouteViewSelected(&locrib.Change{TableID: mainTable, Kind: locrib.ChangeUpdate, Family: family.IPv4Unicast, Prefix: pfx, Best: proj.path})
	if err != nil {
		t.Fatalf("prepare second: %v", err)
	}
	updated, err := s.applySelectedBatch([]routeViewSelectedChange{second})
	if err != nil {
		t.Fatalf("apply second: %v", err)
	}
	got := updated[family.IPv4Unicast]
	if len(got) != 1 || got[0].Action != routeaction.Update || got[0].PathMTU != 1380 {
		t.Fatalf("PathMTU-only update = %+v, want Update with PathMTU 1380", got)
	}
}

// VALIDATES: AC-9 -- sysrib declares mpls-fib:label-binding in Receives and
// mpls-fib:binding-replay-request in Sends; both internal (local-authority) and
// external (selected-feed) workers emit (mpls-fib, binding-replay-request) on
// sync (and after reopenOnce, clearing stale bindings first) and apply
// (mpls-fib, label-binding) envelopes delivered via HandleEvent identically.
// PREVENTS: Forked or restarted sysrib missing LDP label bindings or retaining
// stale bindings across a route-view reset.
func TestSysRIBLabelBindingInternalAndForkedReplay(t *testing.T) {
	ids := registerLDPBindingTestProtocols(t)

	// Verify Sends / Receives declarations.
	hasSend := false
	for _, decl := range sysRIBSends() {
		if decl.Message == mplsfib.Namespace+":"+mplsfib.EventBindingReplayRequest {
			hasSend = true
		}
	}
	if !hasSend {
		t.Fatalf("sysRIBSends() missing %s:%s", mplsfib.Namespace, mplsfib.EventBindingReplayRequest)
	}
	hasRecv := false
	for _, decl := range sysRIBReceives() {
		if decl.Message == mplsfib.Namespace+":"+mplsfib.EventLabelBinding {
			hasRecv = true
		}
	}
	if !hasRecv {
		t.Fatalf("sysRIBReceives() missing %s:%s", mplsfib.Namespace, mplsfib.EventLabelBinding)
	}

	prefix := netip.MustParsePrefix("10.77.0.0/24")
	nh := netip.MustParseAddr("192.0.2.77")

	t.Run("internal", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		local := locrib.Default()
		if local == nil {
			t.Fatal("test process has no daemon Loc-RIB")
		}
		path := locrib.Path{Source: ids.ospf, NextHop: nh}
		local.Insert(family.IPv4Unicast, prefix, path)
		t.Cleanup(func() { local.Remove(family.IPv4Unicast, prefix, path.Source, path.Instance) })

		bridge := rpc.NewDirectBridge()
		pluginEnd, engineEnd := net.Pipe()
		p := sdk.NewWithConn("rib", rpc.NewBridgedConn(pluginEnd, bridge))
		t.Cleanup(func() { _ = p.Close(); _ = engineEnd.Close() })

		replayReqCh := make(chan replay.Request, 4)
		bridge.SetEmitEvent(func(namespace, eventType, _, _, payload string) (int, error) {
			if namespace == mplsfib.Namespace && eventType == mplsfib.EventBindingReplayRequest {
				var req replay.Request
				if err := json.Unmarshal([]byte(payload), &req); err != nil {
					return 0, err
				}
				replayReqCh <- req
				return 1, nil
			}
			return 0, fmt.Errorf("unexpected emit %s:%s", namespace, eventType)
		})
		bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			switch method {
			case rpc.MethodRouteViewOpen:
				return json.Marshal(rpc.RouteViewOpenOutput{Session: "internal-ldp", Epoch: "daemon", Snapshot: "local"})
			case rpc.MethodRouteViewDistances:
				var input rpc.RouteViewDistancesInput
				if err := json.Unmarshal(params, &input); err != nil {
					return nil, err
				}
				return json.Marshal(rpc.RouteViewDistancesOutput{Session: input.Session, Operation: input.Operation})
			case rpc.MethodRouteViewClose:
				return json.Marshal(rpc.RouteViewCloseOutput{Session: "internal-ldp"})
			default:
				return nil, fmt.Errorf("unexpected internal RPC %q", method)
			}
		})
		published := make(chan outgoingChange, 16)
		bridge.SetDispatchNative(func(_ context.Context, method string, payload any) (any, bool, error) {
			if method != rpc.MethodRouteViewPublish {
				return nil, false, nil
			}
			input, ok := payload.(routeViewPublication)
			if !ok {
				return nil, true, fmt.Errorf("unexpected native publish payload %T", payload)
			}
			for i := range input.Batch.Changes {
				if input.Batch.Changes[i].Prefix == prefix {
					published <- input.Batch.Changes[i]
				}
			}
			return rpc.RouteViewPublishOutput{Session: input.Session, Cursor: input.Cursor, Operation: input.Operation}, true, nil
		})
		bridge.SetReady()

		distances, err := parseAdminDistanceConfig("{}")
		if err != nil {
			t.Fatal(err)
		}
		permit, err := parseFIBImportConfig("{}")
		if err != nil {
			t.Fatal(err)
		}
		client, err := openRouteViewClient(ctx, p, newSysRIB(), distances, permit)
		if err != nil {
			t.Fatal(err)
		}
		defer closeRuntimeFeedClient(t, ctx, client)

		// Invalid label bindings are refused before queueing.
		for _, bad := range []mplsfib.LabelBinding{
			{Action: "unknown", FEC: prefix, PeerID: "1.1.1.1"},
			{Action: mplsfib.LabelBindingAdd, FEC: prefix, PeerID: ""},
			{Action: mplsfib.LabelBindingAdd, FEC: netip.MustParsePrefix("10.77.0.1/24"), PeerID: "1.1.1.1", Label: 16},
			{Action: mplsfib.LabelBindingAdd, FEC: prefix, PeerID: "1.1.1.1", Label: 1 << 20},
		} {
			if err := client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{Bindings: []mplsfib.LabelBinding{bad}})); err == nil {
				t.Fatalf("HandleEvent accepted invalid binding %+v", bad)
			}
		}

		if err := client.Start(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case first := <-published:
			if first.Action != routeaction.Add || len(first.Labels) != 0 {
				t.Fatalf("initial internal publish = %+v, want unlabeled Add", first)
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for initial internal publish")
		}
		select {
		case req := <-replayReqCh:
			if req.ReplayID != replay.Broadcast {
				t.Fatalf("binding replay request ReplayID = %d, want Broadcast", req.ReplayID)
			}
		case <-ctx.Done():
			t.Fatal("internal sysrib did not emit binding-replay-request after sync")
		}

		env := makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      prefix,
				PeerID:   "10.0.0.1",
				NextHops: []netip.Addr{nh},
				Label:    16,
			}},
		})
		if err := client.HandleEvent(env); err != nil {
			t.Fatalf("HandleEvent(label-binding): %v", err)
		}
		select {
		case upd := <-published:
			if upd.Action != routeaction.Update || !slices.Equal(upd.Labels, []uint32{16}) {
				t.Fatalf("decorated internal publish = %+v, want Update with [16]", upd)
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for decorated internal Update")
		}
	})

	t.Run("forked-and-reopen", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		var mu sync.Mutex
		openCount := 0
		session := "forked-1"
		cursor := uint64(0)
		complete := false
		pages := make(chan rpc.RouteViewReadOutput, 8)
		published := make(chan outgoingChange, 16)
		replayReqCh := make(chan replay.Request, 4)

		p := routeViewRuntimePeer(t, ctx, func(request *rpc.Request) (any, error) {
			switch request.Method {
			case rpc.MethodRouteViewOpen:
				mu.Lock()
				openCount++
				if openCount == 1 {
					session = "forked-1"
				} else {
					session = "forked-2"
				}
				curSession := session
				cursor = 0
				complete = false
				mu.Unlock()
				return rpc.RouteViewOpenOutput{Session: curSession, Epoch: "daemon", Snapshot: "snap-" + curSession}, nil
			case rpc.MethodRouteViewDistances:
				var input rpc.RouteViewDistancesInput
				if err := json.Unmarshal(request.Params, &input); err != nil {
					return nil, err
				}
				mu.Lock()
				cur := cursor
				mu.Unlock()
				return rpc.RouteViewDistancesOutput{Session: input.Session, Operation: input.Operation, Cursor: cur}, nil
			case rpc.MethodRouteViewRead:
				var input rpc.RouteViewReadInput
				if err := json.Unmarshal(request.Params, &input); err != nil {
					return nil, err
				}
				wait := time.NewTimer(25 * time.Millisecond)
				defer wait.Stop()
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case page := <-pages:
					mu.Lock()
					cursor = page.Cursor
					complete = page.Complete
					mu.Unlock()
					return page, nil
				case <-wait.C:
					mu.Lock()
					cur, done, sess := cursor, complete, session
					mu.Unlock()
					if !done {
						select {
						case page := <-pages:
							mu.Lock()
							cursor, complete = page.Cursor, page.Complete
							mu.Unlock()
							return page, nil
						case <-ctx.Done():
							return nil, ctx.Err()
						}
					}
					return rpc.RouteViewReadOutput{Session: sess, Epoch: "daemon", Cursor: cur, Phase: rpc.RouteViewPhaseDelta, Complete: true}, nil
				}
			case rpc.MethodRouteViewPublish:
				var input rpc.RouteViewPublishInput
				if err := json.Unmarshal(request.Params, &input); err != nil {
					return nil, err
				}
				var batch outgoingBatch
				if err := json.Unmarshal(input.Batch, &batch); err != nil {
					return nil, err
				}
				for i := range batch.Changes {
					if batch.Changes[i].Prefix == prefix {
						published <- batch.Changes[i]
					}
				}
				return rpc.RouteViewPublishOutput{Session: input.Session, Operation: input.Operation, Cursor: input.Cursor}, nil
			case rpc.MethodRouteViewClose:
				var input rpc.RouteViewCloseInput
				if err := json.Unmarshal(request.Params, &input); err != nil {
					return nil, err
				}
				return rpc.RouteViewCloseOutput(input), nil
			case rpc.MethodEmitEvent:
				var input rpc.EmitEventInput
				if err := json.Unmarshal(request.Params, &input); err != nil {
					return nil, err
				}
				if input.Namespace == mplsfib.Namespace && input.EventType == mplsfib.EventBindingReplayRequest {
					var req replay.Request
					if err := json.Unmarshal([]byte(input.Event), &req); err != nil {
						return nil, err
					}
					replayReqCh <- req
				}
				return rpc.EmitEventOutput{Delivered: 1}, nil
			default:
				return nil, fmt.Errorf("unexpected forked RPC %q", request.Method)
			}
		})

		pages <- rpc.RouteViewReadOutput{
			Session: "forked-1", Epoch: "daemon", Snapshot: "snap-forked-1", Cursor: 2,
			Phase: rpc.RouteViewPhaseSnapshot, Complete: true,
			Entries: []rpc.RouteViewEntry{runtimeSelected(prefix, rpc.RouteViewPath{Protocol: "ospf", Distance: 110, NextHop: nh})},
		}

		distances, err := parseAdminDistanceConfig("{}")
		if err != nil {
			t.Fatal(err)
		}
		permit, err := parseFIBImportConfig("{}")
		if err != nil {
			t.Fatal(err)
		}
		rib := newSysRIB()
		client, err := openRouteViewClient(ctx, p, rib, distances, permit)
		if err != nil {
			t.Fatal(err)
		}
		defer closeRuntimeFeedClient(t, ctx, client)
		if err := client.Start(ctx); err != nil {
			t.Fatal(err)
		}

		// Initial sync emits unlabeled Add and binding-replay-request.
		select {
		case first := <-published:
			if first.Action != routeaction.Add || len(first.Labels) != 0 {
				t.Fatalf("initial forked publish = %+v, want unlabeled Add", first)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped before initial publish: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("timed out waiting for initial forked publish")
		}
		select {
		case req := <-replayReqCh:
			if req.ReplayID != replay.Broadcast {
				t.Fatalf("initial forked binding replay ReplayID = %d, want Broadcast", req.ReplayID)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped before initial binding-replay-request: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("forked sysrib did not emit binding-replay-request after sync")
		}

		// Deliver binding -> forked sysrib emits Update with label 16.
		if err := client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      prefix,
				PeerID:   "10.0.0.1",
				NextHops: []netip.Addr{nh},
				Label:    16,
			}},
		})); err != nil {
			t.Fatalf("HandleEvent(label-binding): %v", err)
		}
		select {
		case upd := <-published:
			if upd.Action != routeaction.Update || !slices.Equal(upd.Labels, []uint32{16}) {
				t.Fatalf("decorated forked publish = %+v, want Update with [16]", upd)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped before decorated Update: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("timed out waiting for decorated forked Update")
		}

		// Trigger Reset -> reopenOnce clears s.ldpBindings, re-syncs unlabeled, and emits a second binding-replay-request.
		pages <- rpc.RouteViewReadOutput{
			Session: "forked-1", Epoch: "daemon", Cursor: 2,
			Phase: rpc.RouteViewPhaseReset, Complete: false,
		}
		pages <- rpc.RouteViewReadOutput{
			Session: "forked-2", Epoch: "daemon", Snapshot: "snap-forked-2", Cursor: 2,
			Phase: rpc.RouteViewPhaseSnapshot, Complete: true,
			Entries: []rpc.RouteViewEntry{runtimeSelected(prefix, rpc.RouteViewPath{Protocol: "ospf", Distance: 110, NextHop: nh})},
		}
		select {
		case resynced := <-published:
			if resynced.Action != routeaction.Add || len(resynced.Labels) != 0 {
				t.Fatalf("post-reopen publish = %+v, want unlabeled Add (old ldpBindings cleared)", resynced)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped during reopen: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("timed out waiting for post-reopen publish")
		}
		select {
		case req := <-replayReqCh:
			if req.ReplayID != replay.Broadcast {
				t.Fatalf("post-reopen binding replay ReplayID = %d, want Broadcast", req.ReplayID)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped before post-reopen binding-replay-request: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("forked sysrib did not emit binding-replay-request after reopenOnce")
		}

		// Replayed binding with new label 26 decorates the resynced route.
		if err := client.HandleEvent(makeLabelBindingEnvelope(t, mplsfib.LabelBindingBatch{
			Bindings: []mplsfib.LabelBinding{{
				Action:   mplsfib.LabelBindingAdd,
				FEC:      prefix,
				PeerID:   "10.0.0.1",
				NextHops: []netip.Addr{nh},
				Label:    26,
			}},
		})); err != nil {
			t.Fatalf("HandleEvent(replayed label-binding): %v", err)
		}
		select {
		case upd := <-published:
			if upd.Action != routeaction.Update || !slices.Equal(upd.Labels, []uint32{26}) {
				t.Fatalf("post-reopen decorated publish = %+v, want Update with [26]", upd)
			}
		case <-client.worker.done:
			t.Fatalf("forked worker stopped before post-reopen decorated Update: %v", client.Failure())
		case <-ctx.Done():
			t.Fatal("timed out waiting for post-reopen decorated Update")
		}
	})
}
