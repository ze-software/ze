// Design: docs/architecture/rib/unified-locrib.md -- local routing-view consumer.
// Related: route_view_worker.go -- one joined consumer generation.

package sysrib

import (
	"context"
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// routeViewLocalCapture queues only keys. Overflow requests a full scan rather
// than retaining unbounded keys or borrowed change/forward-handle storage.
// Its owner MUST unsubscribe before releasing the capture, after worker exit.
type routeViewLocalCapture struct {
	tables      routeTables
	keys        chan prefixKey
	overflow    atomic.Bool
	unsubscribe func()
}

func newRouteViewLocalCapture(tables routeTables) *routeViewLocalCapture {
	capture := &routeViewLocalCapture{tables: tables, keys: make(chan prefixKey, rpc.RouteViewRecordsMax)}
	// Subscribe before the scan: a key touched during the scan is reread from
	// authority after the scan, so an older captured value cannot revive it.
	capture.unsubscribe = tables.OnChange(capture.offer)
	return capture
}

func (capture *routeViewLocalCapture) offer(change locrib.Change) { //nolint:gocritic // hugeParam: the signature is locrib.ChangeHandler's
	key := prefixKey{table: change.TableID, family: change.Family, prefix: change.Prefix}
	select {
	case capture.keys <- key:
	default:
		capture.recordOverflow(key)
	}
}

func (capture *routeViewLocalCapture) recordOverflow(key prefixKey) {
	capture.overflow.Store(true)
	// The consumer may have drained the queue and checked overflow since the
	// failed offer. Retry the same key after recording the scan request: either
	// this key or an already queued key MUST wake that consumer.
	select {
	case capture.keys <- key:
	default:
	}
}

func prepareRouteViewLocal(key prefixKey, group *locrib.PathGroup) (routeViewSelectedChange, error) {
	if group.Best < 0 {
		return routeViewSelectedRemove{key: key}, nil
	}
	if group.Best >= len(group.Paths) {
		return routeViewSelectedRemove{key: key}, nil
	}
	best := group.Paths[group.Best]
	members := group.ForwardingMembers(best)
	hops := make([]locrib.NextHop, len(members))
	metadata := make([]projectionMemberMetadata, len(members))
	for i := range members {
		hops[i] = members[i].NextHop
		metadata[i] = projectionMemberMetadata{source: members[i].Source, labels: members[i].Labels, sid: members[i].SRv6SID, nextHopTable: members[i].NextHopTableID}
	}
	return prepareRouteViewSelectedMetadata(&locrib.Change{Kind: locrib.ChangeAdd, TableID: key.table, Family: key.family, Prefix: key.prefix, Best: best, ECMP: hops}, metadata)
}

func (capture *routeViewLocalCapture) inspect(key prefixKey) (routeViewSelectedChange, error) {
	var result routeViewSelectedChange = routeViewSelectedRemove{key: key}
	store, held := capture.tables.Lookup(key.table)
	// refuse-by-default: guards routeViewWorker.applyLocal -- the result says remove, the answer for a route no store holds
	if !held {
		return result, nil
	}
	var err error
	store.Inspect(key.family, key.prefix, func(group locrib.PathGroup) {
		result, err = prepareRouteViewLocal(key, &group)
	})
	return result, err
}

// scan copies under authority locks, reconciles captured keys, and includes
// cached keys removed from authority. Forwarding MUST run after scan returns.
func (capture *routeViewLocalCapture) scan(ctx context.Context, state *sysRIB) ([]routeViewSelectedChange, error) {
	// Continuous overflow may require repeated complete scans. The scan owns
	// one finite lifetime across those attempts, rather than renewing per pass.
	ctx, cancel := context.WithTimeout(ctx, routeViewSnapshotLifetime)
	defer cancel()
	for {
		capture.overflow.Store(false)
		selected := make(map[prefixKey]routeViewSelectedChange)
		for _, store := range capture.tables.Tables() {
			if err := scanLocalTable(ctx, store, selected); err != nil {
				return nil, err
			}
		}
		for _, key := range capture.takeKeys(nil) {
			change, err := capture.inspect(key)
			if err != nil {
				return nil, err
			}
			selected[key] = change
		}
		if capture.overflow.Load() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			continue
		}
		state.mu.RLock()
		for key := range state.routes {
			if _, exists := selected[key]; !exists {
				selected[key] = routeViewSelectedRemove{key: key}
			}
		}
		state.mu.RUnlock()
		changes := make([]routeViewSelectedChange, 0, len(selected))
		for _, change := range selected {
			changes = append(changes, change)
		}
		return changes, ctx.Err()
	}
}

// scanLocalTable adds every selected route of one table to selected.
func scanLocalTable(ctx context.Context, store *locrib.RIB, selected map[prefixKey]routeViewSelectedChange) error {
	for _, fam := range store.Families() {
		var scanErr error
		store.Iterate(fam, func(prefix netip.Prefix, group locrib.PathGroup) bool {
			if scanErr = ctx.Err(); scanErr != nil {
				return false
			}
			key := prefixKey{table: store.TableID(), family: fam, prefix: prefix}
			var change routeViewSelectedChange
			change, scanErr = prepareRouteViewLocal(key, &group)
			if scanErr != nil {
				return false
			}
			selected[key] = change
			return true
		})
		if scanErr != nil {
			return scanErr
		}
	}
	return nil
}

func (capture *routeViewLocalCapture) takeKeys(keys []prefixKey) []prefixKey {
	for len(keys) < rpc.RouteViewRecordsMax {
		select {
		case key := <-capture.keys:
			keys = append(keys, key)
		default:
			return keys
		}
	}
	return keys
}

func (worker *routeViewWorker) consumeLocal(ctx context.Context) error {
	for {
		if err := worker.serveTask(); err != nil {
			return err
		}
		if err := worker.applyLabelBindings(ctx); err != nil {
			return err
		}
		if err := worker.replay(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-worker.client.wake:
			continue
		case task := <-worker.tasks:
			if err := task.perform(worker); err != nil {
				return err
			}
		case key := <-worker.local.keys:
			keys := worker.local.takeKeys([]prefixKey{key})
			if err := worker.applyLocal(ctx, keys); err != nil {
				return err
			}
		}
	}
}

// applyLocal consumes captured authority changes before live output or replay.
// Its caller MUST bound keys through takeKeys; overflow uses the bounded scan.
func (worker *routeViewWorker) applyLocal(ctx context.Context, keys []prefixKey) error {
	if worker.local.overflow.Load() {
		worker.client.health.beginResync()
		changes, err := worker.local.scan(ctx, worker.client.rib)
		if err != nil {
			return err
		}
		worker.client.health.setPending(len(changes))
		return worker.apply(ctx, changes, nil)
	}
	if len(keys) == 0 {
		return nil
	}
	changes := make([]routeViewSelectedChange, 0, len(keys))
	for _, key := range keys {
		change, err := worker.local.inspect(key)
		if err != nil {
			return err
		}
		changes = append(changes, change)
	}
	return worker.apply(ctx, changes, nil)
}
