// Design: docs/architecture/rib/unified-locrib.md -- connected prefixes of the network instances
// Design: docs/architecture/forked-route-install.md -- one route-install sink for each table
// Related: connected.go -- cover and uncover, which every address event reaches
// Related: locrib.go -- insertPath and removePath, which publish into the store named here

package connected

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// routeStore is where the connected prefixes of one route table are published: its
// Loc-RIB in-process, or a sink to the engine when connected runs forked. The zero
// store publishes nowhere.
type routeStore struct {
	loc    *locrib.RIB
	remote routeSink
}

// instanceStores opens the store of the named instance that owns a route table. It
// is asked once for each table, which networkinstance.ValidateRouteTable accepted.
type instanceStores func(table uint32) (routeStore, error)

// localInstanceStores answers the stores of an in-process run.
func localInstanceStores(tables *locrib.TableSet) instanceStores {
	if tables == nil {
		return nil
	}
	return func(table uint32) (routeStore, error) {
		rib, err := tables.Table(table)
		if err != nil {
			return routeStore{}, err
		}
		return routeStore{loc: rib}, nil
	}
}

// forkedInstanceStores answers the stores of a forked run, one sink for each table.
func forkedInstanceStores(ctx context.Context, client routeinstall.Client) instanceStores {
	return func(table uint32) (routeStore, error) {
		return routeStore{remote: routeinstall.NewForTable(ctx, client, table)}, nil
	}
}

// setInstanceStores records how the store of a named instance is opened. Called
// once at plugin start, before any address event is handled.
func (o *routeObserver) setInstanceStores(stores instanceStores) {
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	o.instances = stores
}

// storeOf answers the store of table. The caller MUST hold emitMu, or be the last
// user of the observer.
func (o *routeObserver) storeOf(table uint32) routeStore {
	if table == networkinstance.DefaultTableID {
		return routeStore{loc: o.loc, remote: o.remote}
	}
	return o.opened[table]
}

// errNoInstanceStores is the answer of openStore in a run that was given the main table
// alone.
var errNoInstanceStores = errors.New("this run of connected has no way to open the Loc-RIB of a network instance")

// openStore opens the store of a named instance the first time a prefix needs it.
// The caller MUST hold emitMu.
func (o *routeObserver) openStore(table uint32) error {
	if _, open := o.opened[table]; open {
		return nil
	}
	if o.instances == nil {
		return errNoInstanceStores
	}
	store, err := o.instances(table)
	if err != nil {
		return err
	}
	o.opened[table] = store
	return nil
}

// prefixesOf answers the prefixes of table, nil for an instance that holds none.
// The caller MUST hold mu.
func (o *routeObserver) prefixesOf(table uint32) prefixSet {
	if table == networkinstance.DefaultTableID {
		return o.prefixes
	}
	return o.members[table]
}

// handleInstanceAddr applies one address event of a named network instance, or refuses it
// with a warning and a report to the daemon. A refusal is no error for the caller: the SDK
// stops a batch of events at the first error, and the address events behind this one, those
// of the default instance among them, would be lost.
func (o *routeObserver) handleInstanceAddr(payload []byte, added bool) {
	err := o.applyInstanceAddr(payload, added)
	if err == nil {
		return
	}
	logger().Warn("connected: refused an address event of a network instance", "error", err,
		"effect", "the connected routes of that network instance do not change",
		"fix", "a plugin that emits "+ifaceevents.Namespace+"/"+ifaceevents.EventInstanceAddrAdded+" or "+
			ifaceevents.Namespace+"/"+ifaceevents.EventInstanceAddrRemoved+
			" must send what the error asks for; with no such plugin this is a defect of Ze, so report it",
		"code", diagnostic.CodeDoctorPluginPanic)
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.reportRefused == nil {
		return
	}
	if err := o.reportRefused(err); err != nil {
		logger().Warn("connected: the daemon did not take the report of a refused address event", "error", err,
			"code", diagnostic.CodeDoctorPluginPanic, "fix", connectedReplayFix)
	}
}

// applyInstanceAddr applies one address event of a named network instance. The
// prefix goes to the Loc-RIB of the instance, and to redistribution with the table
// of the instance, so only a rule of that instance can match it.
func (o *routeObserver) applyInstanceAddr(payload []byte, added bool) error {
	var p addrPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode the address of a network instance: %w", err)
	}
	if p.TableID == networkinstance.DefaultTableID {
		return fmt.Errorf("the address %s of a network instance names table %d, which is the default instance's", p.Address, p.TableID)
	}
	if err := networkinstance.ValidateRouteTable(p.TableID); err != nil {
		return fmt.Errorf("the address %s of a network instance: %w", p.Address, err)
	}
	key, prefix, ok := o.toNetworkPrefix(p)
	if !ok {
		return fmt.Errorf("the event of table %d names no usable address: %q with prefix length %d", p.TableID, p.Address, p.PrefixLength)
	}
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.retired {
		return nil
	}
	route := tableRoute{table: p.TableID, prefix: prefix}
	if !added {
		if last := o.uncover(p.TableID, prefix, key); last {
			o.announce(redistevents.ActionRemove, route)
		}
		return nil
	}
	if err := o.openStore(p.TableID); err != nil {
		return fmt.Errorf("open the Loc-RIB of table %d: %w", p.TableID, err)
	}
	if first := o.cover(p.TableID, prefix, key); first {
		o.announce(redistevents.ActionAdd, route)
	}
	return nil
}

type retiredTableSnapshot struct {
	table    uint32
	prefixes prefixSet
}

// retireTablesForTx withdraws connected prefixes of retired non-default tables
// from Loc-RIB and redistribution, snapshots them by transaction ID for
// rollback, and evicts their per-table state and opened stores.
func (o *routeObserver) retireTablesForTx(txID string, tables []uint32) {
	if len(tables) == 0 {
		return
	}
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	if o.retired {
		return
	}
	snaps := make([]retiredTableSnapshot, 0, len(tables))
	for _, table := range tables {
		if table == 0 {
			continue
		}
		if table == networkinstance.DefaultTableID {
			continue
		}
		o.mu.Lock()
		prefixes := o.members[table]
		delete(o.members, table)
		o.mu.Unlock()
		for prefix := range prefixes {
			o.removePath(table, prefix)
			o.announce(redistevents.ActionRemove, tableRoute{table: table, prefix: prefix})
		}
		delete(o.opened, table)
		snaps = append(snaps, retiredTableSnapshot{table: table, prefixes: prefixes})
	}
	if txID != "" && len(snaps) > 0 {
		if o.retiredByTx == nil {
			o.retiredByTx = make(map[string][]retiredTableSnapshot)
		}
		o.retiredByTx[txID] = snaps
	}
}

// rollbackRetired restores connected prefixes and opened stores retired by txID.
func (o *routeObserver) rollbackRetired(txID string) error {
	o.emitMu.Lock()
	defer o.emitMu.Unlock()
	snaps := o.retiredByTx[txID]
	delete(o.retiredByTx, txID)
	if o.retired {
		return nil
	}
	var firstErr error
	for _, snap := range snaps {
		if len(snap.prefixes) == 0 {
			continue
		}
		if err := o.openStore(snap.table); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("rollback open table %d store: %w", snap.table, err)
			}
			continue
		}
		for prefix, covering := range snap.prefixes {
			o.mu.Lock()
			if o.members[snap.table] == nil {
				o.members[snap.table] = make(prefixSet)
			}
			o.members[snap.table][prefix] = covering
			o.mu.Unlock()
			o.insertPath(snap.table, prefix, covering)
			o.announce(redistevents.ActionAdd, tableRoute{table: snap.table, prefix: prefix})
		}
	}
	return firstErr
}

// clearRetired discards the rollback snapshot held for committed transaction txID.
func (o *routeObserver) clearRetired(txID string) {
	if txID == "" {
		return
	}
	o.emitMu.Lock()
	delete(o.retiredByTx, txID)
	o.emitMu.Unlock()
}

func retiredConnectedTableIDs(raw json.RawMessage) ([]uint32, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var sections []rpc.ConfigDiffSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, err
	}
	seen := make(map[uint32]struct{}, len(sections))
	tables := make([]uint32, 0, len(sections))
	for _, s := range sections {
		if s.Table == 0 {
			continue
		}
		if s.Table == networkinstance.DefaultTableID {
			continue
		}
		if s.NetworkInstance == networkinstance.DefaultName {
			continue
		}
		if _, dup := seen[s.Table]; dup {
			continue
		}
		seen[s.Table] = struct{}{}
		tables = append(tables, s.Table)
	}
	return tables, nil
}
