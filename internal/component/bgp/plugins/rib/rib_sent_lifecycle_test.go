// Design: docs/architecture/plugin/rib-storage-design.md -- sent projection of a recovery write.
package rib

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRIBSentProjectionOfPurgedOwnerRemoves proves R-12 at the RIB: the sent
// event of a recovery write whose survivor bgp-rib purged between the lookup
// and the projection removes the projected entry and queues exactly one
// removal for the dispatcher, at each of the three sent-store sites. Method:
// one received path from 192.0.2.10 (message 81), a sent event to 192.0.2.20
// naming that path as its candidate, and the received inventory changed
// before the projection. A newer revision, a present path, or a sent event
// without the recovery mark leaves the projection alone. Nothing is sent on
// the event path; the queued removal leaves through the dispatcher.
func TestRIBSentProjectionOfPurgedOwnerRemoves(t *testing.T) {
	sites := []string{"structured", "raw", "family-ops"}
	cases := []struct {
		name     string
		received string // gone, newer, present
		marked   bool
		removed  bool
	}{
		{name: "purged", received: "gone", marked: true, removed: true},
		{name: "newer-revision", received: "newer", marked: true},
		{name: "path-present", received: "present", marked: true},
		{name: "unmarked-purged", received: "gone"},
	}
	for _, site := range sites {
		for _, tc := range cases {
			t.Run(site+"/"+tc.name, func(t *testing.T) {
				r := newTestRIBManager(t)
				source := netip.MustParseAddr("192.0.2.10")
				destination := netip.MustParseAddr("192.0.2.20")
				fam := family.IPv4Unicast
				raw := []byte{24, 192, 0, 2}
				key := ribOutKey{Prefix: netip.MustParsePrefix("192.0.2.0/24")}
				received := storage.NewPeerRIB(source.String())
				r.bgpPeers[101] = received
				r.peerMeta[101] = &peerMetadata{Address: source}
				t.Cleanup(received.Release)
				received.Insert(fam, nativeSentAttrs(), raw)
				received.ModifyFamilyEntry(fam, raw, func(entry *storage.RouteEntry) { entry.MsgID = 81 })
				switch tc.received {
				case "gone":
					received.Remove(fam, raw)
				case "newer":
					received.ModifyFamilyEntry(fam, raw, func(entry *storage.RouteEntry) { entry.MsgID = 82 })
				}
				eventPath := 0
				r.updateHook = func(string, map[string]any) { eventPath++ }

				recoverySentEvent(t, r, site, destination, fam, raw, tc.marked)
				t.Cleanup(func() {
					r.ribOut.ReleaseAndDeletePeer(201)
				})

				r.peerMu.Lock()
				_, stored := r.ribOut.Get(201, fam, key)
				pending := append([]sentLifecycleWrite(nil), r.recoveryPending...)
				r.peerMu.Unlock()
				if eventPath != 0 {
					t.Fatalf("the projection sent %d writes on the event path", eventPath)
				}
				if !tc.removed {
					if !stored || len(pending) != 0 {
						t.Fatalf("projection changed: stored=%v pending=%d", stored, len(pending))
					}
					return
				}
				if stored {
					t.Fatal("the purged survivor's projected entry stayed in ribOut")
				}
				if len(pending) != 1 || pending[0].peer != destination.String() || pending[0].message != 91 {
					t.Fatalf("queued removals = %+v, want one to %s with receipt 91", pending, destination)
				}

				sent := make(chan sentLifecycleWrite, 2)
				r.startRecoveryRemovals(context.Background(), func(_ context.Context, write sentLifecycleWrite) error {
					sent <- write
					return nil
				})
				defer r.stopRecoveryRemovals()
				select {
				case write := <-sent:
					if write.command != pending[0].command {
						t.Fatalf("dispatcher sent %q, want %q", write.command, pending[0].command)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the dispatcher never sent the queued removal")
				}
			})
		}
	}
}

// TestRecoveryRemovalDispatcherStopCancelsInFlight proves the dispatcher's
// stop: it cancels the send in flight, joins the worker, and drops the
// removals still pending. Method: two removals queued, a send that blocks
// until its context ends, then stop under a deadline.
func TestRecoveryRemovalDispatcherStopCancelsInFlight(t *testing.T) {
	r := newTestRIBManager(t)
	r.peerMu.Lock()
	r.queueRecoveryRemovalLocked(sentLifecycleWrite{peer: "192.0.2.20", command: "first", message: 1})
	r.peerMu.Unlock()
	started := make(chan struct{})
	calls := 0
	r.startRecoveryRemovals(context.Background(), func(ctx context.Context, _ sentLifecycleWrite) error {
		calls++
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the dispatcher never started the queued removal")
	}
	r.peerMu.Lock()
	r.queueRecoveryRemovalLocked(sentLifecycleWrite{peer: "192.0.2.20", command: "second", message: 2})
	r.peerMu.Unlock()

	stopped := make(chan struct{})
	go func() { // Bounded by the deadline below.
		r.stopRecoveryRemovals()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not cancel the send in flight and join the worker")
	}
	r.peerMu.Lock()
	pending := len(r.recoveryPending)
	removals := r.removals
	r.peerMu.Unlock()
	if calls != 1 || pending != 0 || removals != nil {
		t.Fatalf("after stop: sends=%d pending=%d dispatcher=%v, want 1, 0, nil", calls, pending, removals)
	}
}

// recoverySentEvent projects one sent UPDATE to destination at the named
// store site, carrying the candidate's provenance (source 192.0.2.10, owner
// 101, received message 81) and, when marked, the recovery-write meta. level is
// the stale level the election offered the route at, left out for a fresh one.
func recoverySentEvent(t *testing.T, r *RIBManager, site string, destination netip.Addr, fam family.Family, raw []byte, marked bool, level ...uint8) {
	t.Helper()
	if site == "structured" {
		ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: false}))
		if err != nil {
			t.Fatal(err)
		}
		attrs := appendAttr(nativeSentAttrs(), byte(attribute.AttrNextHop), 0x40, []byte{192, 0, 2, 10})
		body := []byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}
		body = append(body, attrs...)
		body = append(body, raw...)
		wu := wireu.NewWireUpdate(body, ctxID)
		wireAttrs, err := wu.Attrs()
		if err != nil {
			t.Fatal(err)
		}
		meta := map[string]any{}
		if marked {
			meta[bgptypes.RecoveryWriteMeta] = true
		}
		if len(level) != 0 {
			meta[metaKeyStale] = level[0]
		}
		r.handleSentStructured(&rpc.StructuredEvent{
			PeerOwner: 201, PeerAddress: destination.String(), SourcePeerStr: "192.0.2.10", MessageID: 91, Meta: meta,
			RawMessage: &bgptypes.RawMessage{WireUpdate: wu, AttrsWire: wireAttrs, SourceMessageID: 81, SourceOwner: 101},
		})
		return
	}
	event := nativeSentEvent(t, destination, 201, 101, fam, raw, nativeSentAttrs(), false, false)
	event.MsgID = 91
	event.RouteMeta["source-message-id"] = float64(81)
	event.RouteMeta[bgptypes.SourceOwnerMeta] = "101"
	if marked {
		event.RouteMeta[bgptypes.RecoveryWriteMeta] = true
	}
	if len(level) != 0 {
		event.RouteMeta[metaKeyStale] = float64(level[0]) // JSON numbers decode as float64.
	}
	if site == "family-ops" {
		event.RawNLRI = nil
		event.FamilyOps[fam][0].NLRIs = []any{"192.0.2.0/24"}
	}
	r.handleSent(event)
}

// TestRIBForwardedProjectionAfterLifecycleRemovalRemoves proves R-12 for a
// forwarded write. A lifecycle removal (release-routes or purge-stale) of a
// source's path runs while the sent event of a forwarded write of that path
// is still queued, so the removal finds no sent entry to withdraw; the late
// projection then removes the entry and queues the one removal the lifecycle
// missed, at each of the three sent-store sites. Method: received message 81
// from 192.0.2.10 for 192.0.2.0/24 through the real received handler of each
// rail (structured for an in-process bgp-rib, JSON for an external one), the
// lifecycle command, then an unmarked sent event to 192.0.2.20 naming message
// 81. The fence keeps every other absence alone: a received message not yet
// applied when the removal ran (the fast path forwards before the received
// event is queued), a received withdrawal with no lifecycle removal since
// (its own forward reaches the destination), and a newer revision.
//
// VALIDATES: a GR purge of a path whose forwarded copy was not yet projected
// still withdraws it from the destination.
// PREVENTS: a client keeping a route its source no longer has, with nothing
// left to remove it (TestOwedKeyGRPurgeRecoversSurvivor, about 1 run in 16).
func TestRIBForwardedProjectionAfterLifecycleRemovalRemoves(t *testing.T) {
	sites := []string{"structured", "raw", "family-ops"}
	cases := []struct {
		name    string
		removed bool
		before  func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail)
	}{
		{name: "release", removed: true, before: func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail) {
			t.Helper()
			lifecycleReceive(t, r, rail, source, 81, false)
			if _, err := r.retainRoutes(source.String(), nil, false); err != nil {
				t.Fatal(err)
			}
			r.releaseRoutes(source.String())
		}},
		{name: "purge-stale", removed: true, before: func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail) {
			t.Helper()
			lifecycleReceive(t, r, rail, source, 81, false)
			lifecycleMarkAndPurge(t, r, source)
		}},
		{name: "not-applied-before-removal", before: func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail) {
			t.Helper()
			lifecycleReceive(t, r, rail, source, 70, true)
			if _, err := r.retainRoutes(source.String(), nil, false); err != nil {
				t.Fatal(err)
			}
			r.releaseRoutes(source.String())
		}},
		{name: "withdrawn-no-lifecycle", before: func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail) {
			t.Helper()
			lifecycleReceive(t, r, rail, source, 81, false)
			lifecycleWithdraw(t, r, rail, source, 82)
		}},
		{name: "newer-revision-after-purge", before: func(t *testing.T, r *RIBManager, source netip.Addr, rail lifecycleRail) {
			t.Helper()
			lifecycleReceive(t, r, rail, source, 81, false)
			lifecycleMarkAndPurge(t, r, source)
			lifecycleReceive(t, r, rail, source, 83, false)
		}},
	}
	rails := []struct {
		name string
		feed lifecycleRail
	}{{"received-structured", lifecycleFeed}, {"received-json", lifecycleFeedJSON}}
	for _, rail := range rails {
		for _, site := range sites {
			for _, tc := range cases {
				t.Run(rail.name+"/"+site+"/"+tc.name, func(t *testing.T) {
					lifecycleProjection(t, site, tc.removed, func(r *RIBManager, source netip.Addr) {
						tc.before(t, r, source, rail.feed)
					})
				})
			}
		}
	}
}

// lifecycleProjection runs one case of
// TestRIBForwardedProjectionAfterLifecycleRemovalRemoves: before applies the
// received history and the lifecycle command, then one unmarked sent event
// to 192.0.2.20 naming message 81 is projected at site.
func lifecycleProjection(t *testing.T, site string, removed bool, before func(r *RIBManager, source netip.Addr)) {
	t.Helper()
	r := newTestRIBManager(t)
	source := netip.MustParseAddr("192.0.2.10")
	destination := netip.MustParseAddr("192.0.2.20")
	fam := family.IPv4Unicast
	key := ribOutKey{Prefix: netip.MustParsePrefix("192.0.2.0/24")}
	t.Cleanup(func() {
		for _, received := range r.bgpPeers {
			received.Release()
		}
		r.ribOut.ReleaseAll()
	})
	lifecycle := 0
	r.updateHook = func(string, map[string]any) { lifecycle++ }
	before(r, source)
	if lifecycle != 0 {
		t.Fatalf("the lifecycle command sent %d removals with no projected copy to remove", lifecycle)
	}

	recoverySentEvent(t, r, site, destination, fam, []byte{24, 192, 0, 2}, false)

	r.peerMu.Lock()
	_, stored := r.ribOut.Get(201, fam, key)
	pending := append([]sentLifecycleWrite(nil), r.recoveryPending...)
	r.peerMu.Unlock()
	if lifecycle != 0 {
		t.Fatalf("the projection sent %d writes on the event path", lifecycle)
	}
	if !removed {
		if !stored || len(pending) != 0 {
			t.Fatalf("projection changed: stored=%v pending=%d", stored, len(pending))
		}
		return
	}
	if stored {
		t.Fatal("the purged path's late projected entry stayed in ribOut")
	}
	if len(pending) != 1 || pending[0].peer != destination.String() || pending[0].message != 91 {
		t.Fatalf("queued removals = %+v, want one to %s with receipt 91", pending, destination)
	}
	want := "update text nlri del 192.0.2.0/24"
	if pending[0].command != want {
		t.Fatalf("queued removal %q, want %q", pending[0].command, want)
	}
}

// lifecycleReceive applies one received UPDATE from source through rail as
// message: 192.0.2.0/24, or 198.51.100.0/24 when other is set.
func lifecycleReceive(t *testing.T, r *RIBManager, rail lifecycleRail, source netip.Addr, message uint64, other bool) {
	t.Helper()
	nlri := []byte{24, 192, 0, 2}
	if other {
		nlri = []byte{24, 198, 51, 100}
	}
	attrs := appendAttr(nativeSentAttrs(), byte(attribute.AttrNextHop), 0x40, []byte{192, 0, 2, 10})
	body := []byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)
	body = append(body, nlri...)
	rail(t, r, source, message, body)
}

// lifecycleWithdraw applies one received withdrawal of 192.0.2.0/24 from
// source as message.
func lifecycleWithdraw(t *testing.T, r *RIBManager, rail lifecycleRail, source netip.Addr, message uint64) {
	t.Helper()
	rail(t, r, source, message, []byte{0, 4, 24, 192, 0, 2, 0, 0})
}

// lifecycleRail applies one received IPv4 unicast UPDATE body from source as
// message: lifecycleFeed for an in-process bgp-rib, lifecycleFeedJSON for an
// external one.
type lifecycleRail func(t *testing.T, r *RIBManager, source netip.Addr, message uint64, body []byte)

// lifecycleFeedJSON is lifecycleFeed on the JSON rail an external bgp-rib
// reads: the shipped producer (format.AppendMessage, format=full) writes the
// event text, and the rib's own parser and dispatcher apply it.
func lifecycleFeedJSON(t *testing.T, r *RIBManager, source netip.Addr, message uint64, body []byte) {
	t.Helper()
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: false}))
	if err != nil {
		t.Fatal(err)
	}
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetMessageID(message)
	wu.SetSourceOwner(101)
	attrs, err := wu.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	peer := pluginapi.PeerInfo{ConnectionID: 41, PeerOwner: 101, Address: source, AddressStr: source.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000}
	line := format.AppendMessage(nil, &peer, &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: body,
		WireUpdate: wu, AttrsWire: attrs, SourceOwner: 101, MessageID: message},
		bgptypes.ContentConfig{Encoding: pluginapi.EncodingJSON, Format: pluginapi.FormatFull})
	event, err := parseEvent(line)
	if err != nil {
		t.Fatalf("the produced event does not parse: %v: %s", err, line)
	}
	if event.GetMsgID() != message {
		t.Fatalf("the JSON event carries message %d, want %d", event.GetMsgID(), message)
	}
	r.dispatch(event)
}

// lifecycleFeed drives handleReceivedStructured with one IPv4 unicast UPDATE
// body carrying message as its received message ID.
func lifecycleFeed(t *testing.T, r *RIBManager, source netip.Addr, message uint64, body []byte) {
	t.Helper()
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: false}))
	if err != nil {
		t.Fatal(err)
	}
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetMessageID(message)
	wu.SetSourceOwner(101)
	attrs, err := wu.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	r.handleReceivedStructured(&rpc.StructuredEvent{ConnectionID: 41,
		EventType: rpc.EventKindUpdate, PeerOwner: 101, PeerAddress: source.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000,
		RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, RawBytes: body, WireUpdate: wu,
			AttrsWire: attrs, SourceOwner: 101, MessageID: message},
	})
}

// lifecycleMarkAndPurge marks every route of source GR stale, then purges the
// stale routes, as an End-of-RIB after a reconnect does.
func lifecycleMarkAndPurge(t *testing.T, r *RIBManager, source netip.Addr) {
	t.Helper()
	if _, _, err := r.markStaleCommand([]string{source.String(), "0"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.purgeStaleCommand([]string{source.String()}); err != nil {
		t.Fatal(err)
	}
}

// TestRIBForwardedProjectionKeyShapes proves that a forwarded projection R-12
// checks finds the source's live path for every key shape, and judges it gone
// only once it is. A key mismatch between the sent copy and the received
// inventory would withdraw a live route here, where before R-12 checked
// forwarded writes it only failed to send a removal. Method, per family: the
// source's path is received over ADD-PATH with identifier 7 as message 91,
// re-sent with egress identifier 0, the received message is noted and a
// lifecycle removal fenced, then the forwarded sent event naming identifier 7
// is projected through the JSON sent rail. With the path present the entry
// stays and nothing is queued; with it removed first, the entry leaves and one
// removal is queued.
//
// VALIDATES: the forwarded R-12 check keys IPv6, labeled, EVPN, MVPN,
// FlowSpec (both length framings, and FlowSpec VPN) and RTC paths and ADD-PATH
// identifiers as the purge does.
// PREVENTS: a live route withdrawn from a client after a GR cleanup of an
// unrelated path.
func TestRIBForwardedProjectionKeyShapes(t *testing.T) {
	for _, tc := range []struct {
		name         string
		fam          family.Family
		wire, stored []byte
	}{
		{"ipv4", family.IPv4Unicast, []byte{24, 192, 0, 2}, []byte{24, 192, 0, 2}},
		{"ipv6", family.IPv6Unicast, []byte{32, 32, 1, 13, 184}, []byte{32, 32, 1, 13, 184}},
		{"labeled", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}, []byte{48, 0, 6, 65, 192, 0, 2}, []byte{24, 192, 0, 2}},
		{"evpn", family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}, nativeEVPNRoute(), nativeEVPNRoute()},
		{"mvpn", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMVPN}, []byte{1, 12, 0, 0, 0, 0, 0, 0, 0, 1, 192, 0, 2, 1}, []byte{1, 12, 0, 0, 0, 0, 0, 0, 0, 1, 192, 0, 2, 1}},
		{"flowspec", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}, []byte{5, 1, 24, 192, 0, 2}, []byte{5, 1, 24, 192, 0, 2}},
		// RFC 8955 Section 4.1: the sent copy in the extended 2-octet length
		// framing names the rule stored in the 1-octet framing.
		{"flowspec-extended", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}, []byte{0xf0, 5, 1, 24, 192, 0, 2}, []byte{5, 1, 24, 192, 0, 2}},
		{"flowspec-vpn", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpecVPN}, []byte{13, 0, 0, 0xfd, 0xe8, 0, 0, 0, 1, 1, 24, 192, 0, 2}, []byte{13, 0, 0, 0xfd, 0xe8, 0, 0, 0, 1, 1, 24, 192, 0, 2}},
		{"rtc", family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIRTC}, []byte{96, 0, 0, 0xfd, 0xe8, 0, 2, 0xfd, 0xe8, 0, 0, 0, 1}, []byte{96, 0, 0, 0xfd, 0xe8, 0, 2, 0xfd, 0xe8, 0, 0, 0, 1}},
	} {
		for _, present := range []bool{true, false} {
			name := tc.name + "/removed"
			if present {
				name = tc.name + "/present"
			}
			t.Run(name, func(t *testing.T) {
				r := newTestRIBManager(t)
				source := netip.MustParseAddr("192.0.2.10")
				destination := netip.MustParseAddr("192.0.2.20")
				received := storage.NewPeerRIB(source.String())
				r.bgpPeers[101] = received
				r.peerMeta[101] = &peerMetadata{Address: source}
				t.Cleanup(func() {
					received.Release()
					r.ribOut.ReleaseAndDeletePeer(201)
				})
				received.SetAddPath(tc.fam, true)
				in := append([]byte{0, 0, 0, 7}, tc.stored...)
				received.Insert(tc.fam, nativeSentAttrs(), in)
				received.ModifyFamilyEntry(tc.fam, in, func(e *storage.RouteEntry) { e.MsgID = 91 })
				if !present {
					received.Remove(tc.fam, in)
				}
				r.peerMu.Lock()
				r.noteReceivedLocked(101, 91)
				r.fenceSentLifecycleLocked(101)
				r.peerMu.Unlock()

				out := append([]byte{0, 0, 0, 0}, tc.wire...)
				event := nativeSentEvent(t, destination, 201, 101, tc.fam, out, nativeSentAttrs(), true, false)
				event.MsgID = 95
				event.RouteMeta["source-message-id"] = float64(91)
				event.RouteMeta[bgptypes.SourceOwnerMeta] = "101"
				event.RouteMeta[bgptypes.SentPathSourcesMeta] = []wireu.SentPathSource{{Family: tc.fam, PathID: 7}}
				r.handleSent(event)

				key, ok := ribOutRouteKey(tc.fam, out, true)
				if !ok {
					t.Fatal("key rejected")
				}
				r.peerMu.Lock()
				_, stored := r.ribOut.Get(201, tc.fam, key)
				pending := len(r.recoveryPending)
				r.peerMu.Unlock()
				if present {
					if !stored || pending != 0 {
						t.Fatalf("a live path was judged gone: stored=%v pending=%d", stored, pending)
					}
					return
				}
				if stored || pending != 1 {
					t.Fatalf("a removed path stayed: stored=%v pending=%d, want false and 1", stored, pending)
				}
			})
		}
	}
}
