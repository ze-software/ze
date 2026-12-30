// Design: docs/architecture/rib/unified-locrib.md -- routing-view consumer worker.
// Related: route_view_worker_local.go -- bounded authoritative local capture.

package sysrib

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"sync"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errRouteViewReset = errors.New("selected routing view requires a new consumer lease")

// routeViewWorker owns one consumer generation. Start MUST create it once;
// Close MUST cancel it and join done before releasing its SDK connection.
// Only this worker reads or advances the selected stream and output identity.
type routeViewWorker struct {
	client     *routeViewClient
	ctx        context.Context
	cancel     context.CancelFunc
	done       chan struct{}
	tasks      chan routeViewTask
	pending    map[prefixKey]outgoingChange
	desired    routeViewConfiguration
	projection *routeViewProjectionReader
	local      *routeViewLocalCapture
	outputOp   uint64
}

// routeViewProjectionReader serializes publication of complete pages with
// concurrent resolver/command LPM reads. Stored path values are immutable.
type routeViewProjectionReader struct {
	mu         sync.RWMutex
	projection *selectedProjection
}

// LPM reads the main table. tableReader reads another.
func (reader *routeViewProjectionReader) LPM(fam family.Family, addr netip.Addr) (locrib.Path, netip.Prefix, bool) {
	reader.mu.RLock()
	defer reader.mu.RUnlock()
	return reader.projection.LPM(fam, addr)
}

// tableReader answers the reader of one table of the same projection.
func (reader *routeViewProjectionReader) tableReader(table uint32) igpcost.Reader {
	return &routeViewTableReader{view: reader, table: table}
}

// routeViewTableReader reads one route table of a projection reader.
type routeViewTableReader struct {
	view  *routeViewProjectionReader
	table uint32
}

func (reader *routeViewTableReader) LPM(fam family.Family, addr netip.Addr) (locrib.Path, netip.Prefix, bool) {
	reader.view.mu.RLock()
	defer reader.view.mu.RUnlock()
	return reader.view.projection.TableLPM(reader.table, fam, addr)
}

// Synchronized reports whether the projection holds a completed table, so a
// miss of LPM is an answer and not an unavailable view (consumerResolver).
// Safe for concurrent use.
func (reader *routeViewProjectionReader) Synchronized() bool {
	reader.mu.RLock()
	defer reader.mu.RUnlock()
	return reader.projection.Synchronized()
}

// Start MUST return without waiting for runtime RPC admission. Its caller MUST
// eventually call Close, including after cancellation of the supplied context.
func (client *routeViewClient) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.worker != nil {
		return routeViewRefusal("The system routing-view worker already started", "A consumer generation has exactly one worker", "ze request reload")
	}
	run, cancel := context.WithCancel(ctx)
	worker := &routeViewWorker{client: client, ctx: run, cancel: cancel, done: make(chan struct{}), tasks: make(chan routeViewTask, routeViewTasksMax), desired: client.configuration}
	client.rib.resolvers.Store(nil)
	client.worker = worker
	go worker.run(run)
	return nil
}

func (worker *routeViewWorker) run(ctx context.Context) {
	defer close(worker.done)
	defer worker.client.health.stop()
	if err := worker.consume(ctx); err != nil {
		// The end of the engine session is a normal stop in either placement,
		// whether or not the owner context has ended yet. Internally the
		// engine's stop fences native dispatch before the owner context ends.
		// Forked, a daemon stop closes the connection without `bye`
		// (docs/architecture/api/process-protocol.md, "Shutdown"), and this
		// worker's long-poll read can see that close before SDK Run returns
		// and Close cancels it. The engine leaves a read its own stop
		// canceled unanswered, so the close answers that read too
		// (pluginserver engineSessionEnded). A failed callback loop reports its own cause,
		// and a live owner's refusal is an RPC error, never a transport end.
		if routeViewTransportStopped(err) {
			return
		}
		if ctx.Err() != nil {
			if errors.Is(err, ctx.Err()) {
				return
			}
		}
		worker.fail(err)
	}
}

func (worker *routeViewWorker) fail(err error) {
	worker.client.health.fail(err)
	worker.client.mu.Lock()
	if worker.client.failure != nil {
		worker.client.mu.Unlock()
		return
	}
	worker.client.failure = err
	worker.client.mu.Unlock()
	// Closing both SDK transports ends Run in either placement, allowing
	// exact-generation cleanup and the declared failure policy to run.
	if closeErr := worker.client.plugin.Close(); closeErr != nil {
		worker.client.mu.Lock()
		worker.client.failure = fmt.Errorf("routing-view worker failed: %w; close SDK: %w", err, closeErr)
		worker.client.health.fail(worker.client.failure)
		worker.client.mu.Unlock()
	}
}

func (worker *routeViewWorker) consume(ctx context.Context) error {
	switch reader := worker.client.reader.(type) {
	case routeViewClientLocal:
		worker.local = newRouteViewLocalCapture(reader.tables)
		defer worker.local.unsubscribe()
		worker.client.rib.resolvers.Store(localNHResolvers(reader.tables))
		changes, err := worker.local.scan(ctx, worker.client.rib)
		if err != nil {
			return err
		}
		worker.client.health.setPending(len(changes))
		if err := worker.apply(ctx, changes, nil); err != nil {
			return err
		}
		worker.emitBindingReplayRequest(ctx)
		return worker.consumeLocal(ctx)
	case routeViewClientSelected:
		projection, err := newSelectedProjection(worker.client.view)
		if err != nil {
			return err
		}
		worker.projection = &routeViewProjectionReader{projection: projection}
		initial, cancel := worker.operation(ctx)
		err = worker.synchronize(initial)
		cancel()
		if err != nil {
			return err
		}
		worker.emitBindingReplayRequest(ctx)
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := worker.applyLabelBindings(ctx); err != nil {
				if !errors.Is(err, errRouteViewReset) {
					return err
				}
				rebuild, cancel := worker.operation(ctx)
				err = worker.reopen(rebuild, worker.desired)
				cancel()
				if err != nil {
					return err
				}
			}
			if _, err := worker.readSelected(ctx, rpc.RouteViewWaitMillisMax); err != nil {
				if !errors.Is(err, errRouteViewReset) {
					return err
				}
				rebuild, cancel := worker.operation(ctx)
				err = worker.reopen(rebuild, worker.desired)
				cancel()
				if err != nil {
					return err
				}
			}
			if err := worker.applyLabelBindings(ctx); err != nil {
				if !errors.Is(err, errRouteViewReset) {
					return err
				}
				rebuild, cancel := worker.operation(ctx)
				err = worker.reopen(rebuild, worker.desired)
				cancel()
				if err != nil {
					return err
				}
			}
			if err := worker.replay(ctx); err != nil {
				if !errors.Is(err, errRouteViewReset) {
					return err
				}
				rebuild, cancel := worker.operation(ctx)
				err = worker.reopen(rebuild, worker.desired)
				cancel()
				if err != nil {
					return err
				}
			}
			if err := worker.serveTask(); err != nil {
				return err
			}
		}
	default:
		return routeViewRefusal("The system routing-view reader is unavailable", "Forwarding requires an initialized authoritative reader", "ze request reload")
	}
}

// readSelected applies one page of the selected feed, and answers how many records
// the page held. The daemon waits up to waitMillis for a change when it has none.
func (worker *routeViewWorker) readSelected(ctx context.Context, waitMillis uint32) (int, error) {
	operation, cancel := worker.operation(ctx)
	defer cancel()
	p := worker.projection.projection
	page, err := worker.client.plugin.RouteViewRead(operation, &rpc.RouteViewReadInput{
		Session: worker.client.view.Session, Cursor: p.Cursor(), Limit: rpc.RouteViewRecordsMax, WaitMillis: waitMillis,
	})
	if err != nil {
		return 0, fmt.Errorf("read selected routing view: %w", err)
	}
	records := len(page.Entries)
	var affected []trackedHop
	if resolvers := worker.client.rib.resolvers.Load(); resolvers != nil {
		for i := range page.Entries {
			table := page.Entries[i].TableID
			if err := networkinstance.ValidateRouteTable(table); err != nil {
				return 0, err
			}
			affected = resolvers.covered(table, page.Entries[i].Prefix, affected)
		}
	}
	worker.projection.mu.Lock()
	keys, err := p.Apply(page)
	worker.projection.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if page.Phase == rpc.RouteViewPhaseReset {
		worker.client.health.reset()
		return 0, errRouteViewReset
	}
	if !p.Synchronized() {
		pending := 0
		for _, index := range p.staging {
			pending += index.Len()
		}
		worker.client.health.setPending(pending)
		return records, nil
	}
	if worker.client.rib.resolvers.Load() == nil {
		worker.client.rib.resolvers.Store(newNHResolvers(worker.projection, worker.projection.tableReader))
	}
	changes := make([]routeViewSelectedChange, 0, len(keys))
	for _, key := range keys {
		var prepared routeViewSelectedChange = routeViewSelectedRemove{key: prefixKey(key)}
		var prepareErr error
		p.Inspect(key, func(value *selectedProjectionPath) {
			prepared, prepareErr = prepareRouteViewSelectedMetadata(&locrib.Change{Kind: locrib.ChangeAdd, TableID: key.table, Family: key.family, Prefix: key.prefix, Best: value.path, ECMP: value.path.ECMP}, value.members)
		})
		if prepareErr != nil {
			return 0, prepareErr
		}
		changes = append(changes, prepared)
	}
	return records, worker.apply(ctx, changes, affected)
}

// drainSelected applies the changes the daemon captured before this call. It stops
// at the first empty page, or once it applied limit records. The feed keeps its
// order, and after a read it holds rpc.RouteViewRecordsMax records at most or it
// resets. So with that limit it reaches every earlier change, however fast new
// ones come.
func (worker *routeViewWorker) drainSelected(ctx context.Context, limit int) error {
	for applied := 0; applied < limit; {
		records, err := worker.readSelected(ctx, 0)
		if err != nil {
			return err
		}
		if records == 0 {
			return nil
		}
		applied += records
	}
	return nil
}

func (worker *routeViewWorker) synchronize(ctx context.Context) error {
	for !worker.projection.projection.Synchronized() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := worker.readSelected(ctx, rpc.RouteViewWaitMillisMax); err != nil {
			if !errors.Is(err, errRouteViewReset) {
				return err
			}
			return worker.reopen(ctx, worker.desired)
		}
	}
	return nil
}

func (worker *routeViewWorker) apply(ctx context.Context, changes []routeViewSelectedChange, affected []trackedHop) error {
	resolvers := worker.client.rib.resolvers.Load()
	for _, change := range changes {
		key := change.selectedKey()
		affected = resolvers.covered(key.table, key.prefix, affected)
	}
	batches, err := worker.client.rib.applySelectedBatch(changes)
	if err != nil {
		return err
	}
	for fam, entries := range worker.client.rib.cascadeChanges(affected) {
		batches[fam] = append(batches[fam], entries...)
	}
	worker.client.rib.evictPendingEmptyTables()
	if worker.pending != nil {
		for fam, entries := range batches {
			worker.collect(fam, entries)
		}
		return nil
	}
	// The selected changes and their cascade are one publication, so a
	// dependent and the cover it resolves through are ordered together.
	if err := worker.publish(ctx, batches, 0); err != nil {
		return err
	}
	worker.client.health.markSynchronized()
	return nil
}

func (client *routeViewClient) HandleEvent(event string) error {
	envelope, err := rpc.ParseEventEnvelope(event)
	if err != nil {
		return err
	}
	switch envelope.Namespace {
	case sysribevents.Namespace:
		return client.handleSysRIBEvent(envelope)
	case mplsfib.Namespace:
		return client.handleMPLSFIBEvent(envelope)
	default:
		return routeViewRefusal("The system RIB received an unrelated event", "Only system replay requests and MPLS label bindings are subscribed", "ze request reload")
	}
}

const routeViewReplayQueueMax = 64

func (client *routeViewClient) handleSysRIBEvent(envelope rpc.EventEnvelope) error {
	if envelope.Event != sysribevents.EventReplayRequest {
		return routeViewRefusal("The system RIB received an unknown event", "Only replay requests can trigger a system replay", "ze request reload")
	}
	var request replay.Request
	if err := json.Unmarshal(envelope.Payload, &request); err != nil {
		return err
	}
	if request.ReplayID == 0 {
		return routeViewRefusal("The system replay request identity is zero", "A system replay request requires a non-zero identity", "ze request reload")
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.failure != nil {
		return client.failure
	}
	revision, queued := client.replays[request.ReplayID]
	if !queued && len(client.replays) >= routeViewReplayQueueMax {
		return routeViewRefusal("The system replay queue is full", "At most 64 pending replay requests can wait at once", "ze request reload")
	}
	if revision == math.MaxUint64 {
		return routeViewRefusal("The system replay request identity is exhausted", "A new request cannot replace the last retained replay safely", "ze request reload")
	}
	client.replays[request.ReplayID] = revision + 1
	select {
	case client.wake <- struct{}{}:
	default:
	}
	return nil
}

// routeViewReplayRequest is a bounded snapshot of one pending arrival revision.
// The worker MUST retire only that revision after all output is acknowledged.
type routeViewReplayRequest struct {
	identity uint64
	revision uint64
}

// replay answers the pending requests from one pass over every selected route. The
// pass holds each change the daemon's Loc-RIB took before its request arrived, in
// either placement. A FIB writer removes the stale routes the pass did not bring,
// so a change that was still on its way would cost its route the traffic.
func (worker *routeViewWorker) replay(ctx context.Context) error {
	if worker.projection != nil {
		if !worker.projection.projection.Synchronized() {
			return nil
		}
	}
	worker.client.mu.Lock()
	requests := make([]routeViewReplayRequest, 0, len(worker.client.replays))
	for id, revision := range worker.client.replays {
		requests = append(requests, routeViewReplayRequest{identity: id, revision: revision})
	}
	worker.client.mu.Unlock()
	if len(requests) == 0 {
		return nil
	}
	slices.SortFunc(requests, func(a, b routeViewReplayRequest) int {
		return cmp.Compare(a.identity, b.identity)
	})
	if worker.local != nil {
		if err := worker.applyLocal(ctx, worker.local.takeKeys(nil)); err != nil {
			return err
		}
	} else if err := worker.drainSelected(ctx, rpc.RouteViewRecordsMax); err != nil {
		return err
	}
	if err := worker.publish(ctx, worker.client.rib.replayChanges(), replay.Broadcast); err != nil {
		return err
	}
	for _, request := range requests {
		if err := worker.publishReplayComplete(ctx, request.identity); err != nil {
			return err
		}
		worker.client.mu.Lock()
		if worker.client.replays[request.identity] == request.revision {
			delete(worker.client.replays, request.identity)
		}
		worker.client.mu.Unlock()
	}
	return nil
}
