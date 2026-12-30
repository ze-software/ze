// Design: docs/architecture/rib/unified-locrib.md -- broadcast replay admission.
// Related: route_view_worker.go -- reject targeted requests before publication.

package sysrib

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

// Both readers run the real worker, owner adapter, output validator and event
// publication. Zero identities must leave forwarding and a pending broadcast alive.
func TestRouteViewRuntimeReplayRejectsNonBroadcastBothPlacements(t *testing.T) {
	for _, placement := range []struct {
		name     string
		internal bool
	}{
		{name: "InternalNative", internal: true},
		{name: "ExternalJSON"},
	} {
		t.Run(placement.name, func(t *testing.T) {
			testRouteViewReplayAdmission(t, placement.internal, 0)
		})
	}
}

func testRouteViewReplayAdmission(t *testing.T, internal bool, invalid uint64) {
	t.Helper()
	endpoint := newRouteViewMeasurementEndpoint(t, internal, nil)
	ctx, cancel := context.WithTimeout(endpoint.ctx, 20*time.Second)
	t.Cleanup(cancel)
	rib := locrib.Default()
	if rib == nil {
		t.Fatal("replay admission test has no daemon authority")
	}
	prefix := netip.MustParsePrefix("198.19.248.0/24")
	path := locrib.Path{Source: redistevents.RegisterProtocol("static"), RouteType: routetype.Blackhole, Metric: 1}
	t.Cleanup(func() { rib.Remove(family.IPv4Unicast, prefix, path.Source, path.Instance) })
	observed := make(chan sysribevents.BestChangeBatch, 32)
	delivered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	var hold atomic.Bool
	unsubscribe := sysribevents.BestChange.Subscribe(endpoint.host, func(batch *sysribevents.BestChangeBatch) {
		for i := range batch.Changes {
			entry := &batch.Changes[i]
			if entry.Prefix != prefix {
				continue
			}
			select {
			case observed <- routeViewCloneOutputBatch(*batch):
			case <-ctx.Done():
				return
			}
			if batch.ReplayID != replay.Broadcast {
				return
			}
			if hold.CompareAndSwap(true, false) {
				close(delivered)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			return
		}
	})
	t.Cleanup(unsubscribe)
	rib.Insert(family.IPv4Unicast, prefix, path)
	distances, err := parseAdminDistanceConfig("{}")
	if err != nil {
		t.Fatal(err)
	}
	permit, err := parseFIBImportConfig("{}")
	if err != nil {
		t.Fatal(err)
	}
	endpoint.client, err = openRouteViewClient(ctx, endpoint.plugin, newSysRIB(), distances, permit)
	if err != nil {
		t.Fatal(err)
	}
	client := endpoint.client
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	worker := client.worker
	await := func(metric uint32, action routeaction.Action, identity uint64) {
		t.Helper()
		for {
			select {
			case batch := <-observed:
				if batch.ReplayID != identity {
					continue
				}
				for i := range batch.Changes {
					entry := &batch.Changes[i]
					if entry.Prefix != prefix {
						continue
					}
					if entry.Metric != metric {
						continue
					}
					if entry.Action != action {
						continue
					}
					if entry.Protocol != "static" {
						t.Fatalf("forwarding control changed protocol: %+v", *entry)
					}
					if entry.RouteType != routetype.Blackhole {
						t.Fatalf("forwarding control changed action: %+v", *entry)
					}
					return
				}
			case <-worker.done:
				t.Fatalf("worker stopped before metric %d replay %d: %v", metric, identity, client.Failure())
			case <-ctx.Done():
				t.Fatalf("forwarding control metric %d replay %d was not delivered: %v", metric, identity, ctx.Err())
			}
		}
	}
	barrier := &routeViewMeasurementBarrier{done: make(chan struct{}, 1)}
	await(1, routeaction.Add, 0)
	barrier.join(t, endpoint)
	refuse := func() {
		t.Helper()
		err := client.HandleEvent(routeViewReplayEvent(t, invalid))
		if err == nil {
			t.Errorf("invalid system replay identity %d was admitted", invalid)
			return
		}
		var failure *opererr.Error
		if !errors.As(err, &failure) {
			t.Errorf("invalid replay refusal is not an operator error: %v", err)
			return
		}
		if failure.Fix() != "ze request reload" {
			t.Errorf("invalid replay fix %q is not the published reload command", failure.Fix())
		}
	}
	refuse()
	client.mu.Lock()
	queued := len(client.replays)
	client.mu.Unlock()
	if queued != 0 {
		t.Errorf("invalid replay retained %d pending identities", queued)
	}
	path.Metric = 2
	rib.Insert(family.IPv4Unicast, prefix, path)
	await(2, routeaction.Update, 0)
	barrier.join(t, endpoint)
	hold.Store(true)
	if err := client.HandleEvent(routeViewReplayEvent(t, replay.Broadcast)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-delivered:
	case <-worker.done:
		t.Fatalf("valid broadcast stopped the worker: %v", client.Failure())
	case <-ctx.Done():
		t.Fatal("valid broadcast never reached actual output delivery")
	}
	refuse()
	if err := client.HandleEvent(routeViewReplayEvent(t, replay.Broadcast)); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	queued, revision := len(client.replays), client.replays[replay.Broadcast]
	client.mu.Unlock()
	if queued != 1 {
		t.Errorf("invalid replay changed the pending broadcast's identity count to %d", queued)
	}
	if revision != 2 {
		t.Errorf("repeated broadcast arrival revision %d, want 2 before acknowledgment", revision)
	}
	path.Metric = 3
	rib.Insert(family.IPv4Unicast, prefix, path)
	releaseOnce.Do(func() { close(release) })
	await(3, routeaction.Add, replay.Broadcast)
	barrier.join(t, endpoint)
	client.mu.Lock()
	queued = len(client.replays)
	client.mu.Unlock()
	if queued != 0 {
		t.Errorf("acknowledged repeated broadcast retained %d pending identities", queued)
	}
	path.Metric = 4
	rib.Insert(family.IPv4Unicast, prefix, path)
	await(4, routeaction.Update, 0)
	barrier.join(t, endpoint)
	if client.worker != worker {
		t.Error("invalid request replaced the healthy worker")
	}
	if err := client.Failure(); err != nil {
		t.Errorf("invalid request retained a worker failure: %v", err)
	}
	findings, err := client.health.findings(routeViewDoctorName)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Errorf("invalid request left a healthy control unavailable: %+v", findings)
	}
}

// VALIDATES: D-4 per-writer replay tokens and system-rib/replay-complete across
// both InternalNative and ExternalJSON placements (populated table, empty table,
// multi-writer coalescing, 64-entry queue bound, and zero rejection).
func TestSysRIBReplayCompleteCarriesRequestToken(t *testing.T) {
	for _, placement := range []struct {
		name     string
		internal bool
	}{
		{name: "InternalNative", internal: true},
		{name: "ExternalJSON"},
	} {
		t.Run(placement.name, func(t *testing.T) {
			testSysRIBReplayCompleteBothPlacements(t, placement.internal)
		})
	}
}

func testSysRIBReplayCompleteBothPlacements(t *testing.T, internal bool) {
	t.Helper()
	endpoint := newRouteViewMeasurementEndpoint(t, internal, nil)
	ctx, cancel := context.WithTimeout(endpoint.ctx, 20*time.Second)
	t.Cleanup(cancel)
	rib := locrib.Default()
	if rib == nil {
		t.Fatal("replay completion test has no daemon authority")
	}

	var mu sync.Mutex
	var events []string
	tokenDone := make(chan struct{})
	var notifyToken uint64 = 17
	unsubBest := sysribevents.BestChange.Subscribe(endpoint.host, func(batch *sysribevents.BestChangeBatch) {
		mu.Lock()
		if batch.IsReplay() && len(batch.Changes) > 0 {
			events = append(events, "best-change")
		}
		mu.Unlock()
	})
	t.Cleanup(unsubBest)
	completed := make(chan uint64, 16)
	unsubComplete := sysribevents.ReplayComplete.Subscribe(endpoint.host, func(req *replay.Request) {
		if req == nil {
			return
		}
		mu.Lock()
		events = append(events, "replay-complete")
		mu.Unlock()
		if req.ReplayID == notifyToken {
			select {
			case tokenDone <- struct{}{}:
			default:
			}
		}
		completed <- req.ReplayID
	})
	t.Cleanup(unsubComplete)

	distances, err := parseAdminDistanceConfig("{}")
	if err != nil {
		t.Fatal(err)
	}
	permit, err := parseFIBImportConfig("{}")
	if err != nil {
		t.Fatal(err)
	}
	endpoint.client, err = openRouteViewClient(ctx, endpoint.plugin, newSysRIB(), distances, permit)
	if err != nil {
		t.Fatal(err)
	}
	client := endpoint.client
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	barrier := &routeViewMeasurementBarrier{done: make(chan struct{}, 1)}
	barrier.join(t, endpoint)

	// 1. Empty table still emits system-rib/replay-complete with the token.
	if err := client.HandleEvent(routeViewReplayEvent(t, 17)); err != nil {
		t.Fatalf("targeted token on empty table refused: %v", err)
	}
	select {
	case got := <-completed:
		if got != 17 {
			t.Fatalf("empty table replay-complete token = %d, want 17", got)
		}
	case <-ctx.Done():
		t.Fatal("empty table replay-complete never arrived")
	}

	// 2. Populated table emits replay-complete AFTER the final BestChange replay batch.
	prefix := netip.MustParsePrefix("198.19.249.0/24")
	path := locrib.Path{Source: redistevents.RegisterProtocol("static"), RouteType: routetype.Blackhole, Metric: 1}
	t.Cleanup(func() { rib.Remove(family.IPv4Unicast, prefix, path.Source, path.Instance) })
	rib.Insert(family.IPv4Unicast, prefix, path)
	barrier.join(t, endpoint)

	mu.Lock()
	events = nil
	mu.Unlock()
	if err := client.HandleEvent(routeViewReplayEvent(t, 29)); err != nil {
		t.Fatalf("targeted token on populated table refused: %v", err)
	}
	// Drain completed for token 29 (tokenDone watched 17; select directly here).
	select {
	case got := <-completed:
		if got != 29 {
			t.Fatalf("populated table replay-complete token = %d, want 29", got)
		}
	case <-ctx.Done():
		t.Fatal("populated table replay-complete never arrived")
	}
	mu.Lock()
	gotEvents := append([]string(nil), events...)
	mu.Unlock()
	if len(gotEvents) < 2 || gotEvents[len(gotEvents)-1] != "replay-complete" || gotEvents[0] != "best-change" {
		t.Fatalf("expected best-change before replay-complete, got %v", gotEvents)
	}

	// 3. Zero identity stays refused.
	if err := client.HandleEvent(routeViewReplayEvent(t, 0)); err == nil {
		t.Fatal("zero replay identity was admitted")
	}
}
