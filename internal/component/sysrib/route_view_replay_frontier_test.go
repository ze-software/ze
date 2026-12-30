// Design: docs/architecture/rib/unified-locrib.md -- what the answer to a replay request promises.
// Related: route_view_worker.go -- replay, drainSelected.
// Related: rfc4724_replay_answer_test.go -- the answer follows every earlier change, over frontierWorker.

package sysrib

import (
	"context"
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// frontierWorker is a consumer worker with no goroutine: the test takes each of
// its steps, so a change can wait between the Loc-RIB and the consumer.
type frontierWorker struct {
	*routeViewWorker
	rib *locrib.RIB
	bus *testEventBus
}

func newFrontierWorker(t *testing.T, ctx context.Context, forked bool) *frontierWorker {
	t.Helper()
	rib, bus := locrib.NewRIB(), newTestEventBus()
	tables := mainOnly(rib)
	client := openTablesSysRIB(t, ctx, tables, forked, newSysRIB(), bus)
	worker := &routeViewWorker{client: client, ctx: ctx, desired: client.configuration}
	if forked {
		projection, err := newSelectedProjection(client.view)
		if err != nil {
			t.Fatal(err)
		}
		worker.projection = &routeViewProjectionReader{projection: projection}
		if err := worker.synchronize(ctx); err != nil {
			t.Fatal(err)
		}
		return &frontierWorker{routeViewWorker: worker, rib: rib, bus: bus}
	}
	worker.local = newRouteViewLocalCapture(tables)
	t.Cleanup(worker.local.unsubscribe)
	client.rib.resolvers.Store(localNHResolvers(tables))
	return &frontierWorker{routeViewWorker: worker, rib: rib, bus: bus}
}

// insert stores a route that needs no next hop, and returns once the change is
// captured for the consumer.
func (w *frontierWorker) insert(prefix netip.Prefix, metric uint32) {
	w.rib.Insert(family.IPv4Unicast, prefix, locrib.Path{
		Source: redistevents.RegisterProtocol("static"), RouteType: routetype.Blackhole, Metric: metric,
	})
}

func (w *frontierWorker) request(t *testing.T, token uint64) {
	t.Helper()
	payload, err := json.Marshal(replay.Request{ReplayID: token})
	if err != nil {
		t.Fatal(err)
	}
	event, err := json.Marshal(rpc.EventEnvelope{Namespace: sysribevents.Namespace, Event: sysribevents.EventReplayRequest, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.client.HandleEvent(string(event)); err != nil {
		t.Fatal(err)
	}
}

// Goal: a replay ends although routes keep changing.
// Method: change the route again at each publication, and drain with a limit.
//
// VALIDATES: AC-29.
// PREVENTS: a replay that never answers on a router whose routes never settle.
func TestReplayDrainEndsWhileRoutesKeepChanging(t *testing.T) {
	const limit = 3
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w := newFrontierWorker(t, ctx, true)
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	published := uint32(0)
	sysribevents.BestChange.Subscribe(w.bus, func(*sysribevents.BestChangeBatch) {
		published++
		w.insert(prefix, published+1)
	})
	w.insert(prefix, 1)
	if err := w.drainSelected(ctx, limit); err != nil {
		t.Fatalf("the drain did not end after %d publications: %v", published, err)
	}
	if published != limit {
		t.Errorf("the drain passed %d changes on, want %d", published, limit)
	}
}
