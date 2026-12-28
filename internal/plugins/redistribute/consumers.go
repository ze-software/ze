// Design: docs/architecture/core-design.md -- redistribution stays in one routing table
// Design: docs/guide/redistribution.md -- per-table BGP consumers and shared admission lookup
// Related: register.go -- creates the single tableConsumerHub before SDK.Run
// Related: config.go -- syncs per-table consumers on configure, apply, and rollback

package redistribute

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type factoryConsumerKey struct {
	table    uint32
	instance string
	factory  string
}

type builtFactoryConsumer struct {
	table    uint32
	instance string
	consumer configredist.RedistConsumer
}

type issueReporter interface {
	RaiseIssue(context.Context, sdk.Issue) error
}

// tableConsumerHub owns every factory-built per-table consumer over the
// orchestrator's single engine connection. It registers ONE
// OnOriginAdmissionLookup callback on base before SDK.Run, allocates admission
// IDs from ONE shared monotonic counter across all per-table consumers, and
// hands each per-table consumer a scopedRouteUpdater that stamps
// NetworkInstance on every update-route RPC (AC-21, AC-41).
//
// Safe for concurrent use.
type tableConsumerHub struct {
	base configredist.RouteUpdater

	mu        sync.RWMutex
	started   bool
	next      uint64
	owners    map[uint64]*scopedRouteUpdater
	updaters  []*scopedRouteUpdater
	tables    map[uint32]string
	instances map[string]uint32
	built     map[factoryConsumerKey]builtFactoryConsumer
}

var tableHubPtr atomic.Pointer[tableConsumerHub]

func setTableHub(hub *tableConsumerHub) { tableHubPtr.Store(hub) }

func getTableHub() *tableConsumerHub { return tableHubPtr.Load() }

// newTableConsumerHub constructs a hub over base and registers the single
// shared OnOriginAdmissionLookup handler on base. MUST be called before
// sdk.Plugin.Run so Stage 1 declares the callback once.
func newTableConsumerHub(base configredist.RouteUpdater) *tableConsumerHub {
	hub := &tableConsumerHub{
		base:      base,
		owners:    make(map[uint64]*scopedRouteUpdater),
		tables:    map[uint32]string{mainTable: ""},
		instances: map[string]uint32{"": mainTable},
		built:     make(map[factoryConsumerKey]builtFactoryConsumer),
	}
	if base != nil {
		base.OnOriginAdmissionLookup(hub.lookup)
	}
	return hub
}

// ensureTable constructs factory consumers for (table, instance) if not already
// built. Before start(), consumers stay buffered; after start(), newly built
// consumers are immediately published to the consumer registry.
func (h *tableConsumerHub) ensureTable(table uint32, instance string) {
	if h == nil {
		return
	}
	if table == 0 {
		return
	}
	instance = canonicalInstanceName(instance)
	factories := configredist.ConsumerFactories()

	var toPublish []builtFactoryConsumer
	h.mu.Lock()
	h.tables[table] = instance
	h.instances[instance] = table
	for _, factory := range factories {
		key := factoryConsumerKey{table: table, instance: instance, factory: factory.Name}
		if _, exists := h.built[key]; exists {
			continue
		}
		updater := &scopedRouteUpdater{hub: h, table: table, instance: instance}
		h.updaters = append(h.updaters, updater)
		// Factory construction is pure in-memory wiring (registers lookup on
		// updater, which only sets updater.handler without re-locking h.mu).
		consumer := factory.New(updater)
		entry := builtFactoryConsumer{table: table, instance: instance, consumer: consumer}
		h.built[key] = entry
		if h.started {
			toPublish = append(toPublish, entry)
		}
	}
	h.mu.Unlock()

	publishBuiltConsumers(toPublish)
}

// syncTables ensures factory consumers exist for every (table, instance) in
// configuredTables (always including the default main table). Newly created
// consumers are published immediately when the hub has started.
func (h *tableConsumerHub) syncTables(configuredTables map[uint32]string) {
	if h == nil {
		return
	}
	h.ensureTable(mainTable, "")
	for _, table := range slices.Sorted(maps.Keys(configuredTables)) {
		if table == 0 {
			continue
		}
		h.ensureTable(table, configuredTables[table])
	}
}

// retireRemovedTables unregisters factory consumers whose (table, instance)
// pair is no longer present in activeTables. Default mainTable is always kept.
// Callers MUST run withdrawRejectedHeld before retiring removed tables.
func (h *tableConsumerHub) retireRemovedTables(activeTables map[uint32]string) {
	h.retireWhere(func(table uint32, instance string) bool {
		wantInst, ok := activeTables[table]
		return !ok || canonicalInstanceName(wantInst) != instance
	})
}

// retireTables unregisters factory consumers belonging to any non-default table
// in tables before Zone 2 tears down those network instances.
func (h *tableConsumerHub) retireTables(tables map[uint32]bool) {
	if len(tables) == 0 {
		return
	}
	h.retireWhere(func(table uint32, _ string) bool {
		return tables[table]
	})
}

func (h *tableConsumerHub) retireWhere(shouldRetire func(table uint32, instance string) bool) {
	if h == nil {
		return
	}
	var removed []builtFactoryConsumer
	h.mu.Lock()
	for key, entry := range h.built {
		if key.table == mainTable && key.instance == "" {
			continue
		}
		if !shouldRetire(key.table, key.instance) {
			continue
		}
		delete(h.built, key)
		removed = append(removed, entry)
	}
	for table, inst := range h.tables {
		if table == mainTable && inst == "" {
			continue
		}
		if !shouldRetire(table, inst) {
			continue
		}
		delete(h.tables, table)
		if currentTable, exists := h.instances[inst]; exists && currentTable == table {
			delete(h.instances, inst)
		}
	}
	h.mu.Unlock()

	for _, entry := range removed {
		configredist.UnregisterConsumer(entry.table, entry.consumer)
	}
}

// start marks the hub started and publishes every pre-constructed consumer to
// the consumer registry. MUST be called from sdk.Plugin.OnStarted.
func (h *tableConsumerHub) start() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.started = true
	toPublish := make([]builtFactoryConsumer, 0, len(h.built))
	for _, entry := range h.built {
		toPublish = append(toPublish, entry)
	}
	h.mu.Unlock()

	slices.SortFunc(toPublish, func(a, b builtFactoryConsumer) int {
		if a.table != b.table {
			if a.table < b.table {
				return -1
			}
			return 1
		}
		if a.consumer.Name() < b.consumer.Name() {
			return -1
		}
		if a.consumer.Name() > b.consumer.Name() {
			return 1
		}
		return 0
	})
	publishBuiltConsumers(toPublish)
}

func publishBuiltConsumers(consumers []builtFactoryConsumer) {
	for _, built := range consumers {
		if configredist.ReregisterConsumer(built.table, built.consumer) {
			logger().Debug(Name+": consumer rebuilt", "destination", built.consumer.Name(), "table", built.table, "network_instance", built.instance)
		}
	}
}

func (h *tableConsumerHub) nextAdmissionID(owner *scopedRouteUpdater) (uint64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.next == math.MaxUint64 {
		return 0, errors.New("accepted BGP redistribution identities exhausted; restart the accepting process before another admission")
	}
	h.next++
	id := h.next
	h.owners[id] = owner
	return id, nil
}

func (h *tableConsumerHub) releaseAdmissionID(id uint64) {
	h.mu.Lock()
	delete(h.owners, id)
	h.mu.Unlock()
}

// lookup is the single OnOriginAdmissionLookup callback registered on base. It
// dispatches by AdmissionID in O(1) to the exact per-table consumer that minted
// that ID (AC-41).
func (h *tableConsumerHub) lookup(ctx context.Context, input rpc.OriginAdmissionLookupInput) (*rpc.OriginAdmissionLookupOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := input.Validate(time.Now()); err != nil {
		return nil, err
	}
	h.mu.RLock()
	owner := h.owners[input.AdmissionID]
	var handler rpc.OriginAdmissionLookupHandler
	if owner != nil {
		handler = owner.handler
	}
	h.mu.RUnlock()
	if handler != nil {
		return handler(ctx, input)
	}
	return nil, errors.New("accepted BGP redistribution record is absent; use its current original accepted ID")
}

// tableForInstance resolves a network instance name ("" or "default" -> mainTable,
// named VRF -> its routing table) from the hub's active config mapping.
func (h *tableConsumerHub) tableForInstance(instance string) (uint32, bool) {
	inst := canonicalInstanceName(instance)
	if inst == "" {
		return mainTable, true
	}
	if h == nil {
		return 0, false
	}
	h.mu.RLock()
	table, ok := h.instances[inst]
	h.mu.RUnlock()
	return table, ok
}

// instanceForTable resolves the Prometheus network_instance label for table.
func (h *tableConsumerHub) instanceForTable(table uint32) (string, bool) {
	if table == mainTable {
		return networkinstance.DefaultName, true
	}
	if h == nil {
		return "", false
	}
	h.mu.RLock()
	inst, ok := h.tables[table]
	h.mu.RUnlock()
	if ok && inst != "" {
		return inst, true
	}
	return "", false
}

// scopedRouteUpdater wraps tableConsumerHub for one (table, instance) pair.
// It stamps NetworkInstance on every update-route RPC, captures the consumer's
// admission lookup handler without overwriting base's single callback, and
// draws admission IDs from the hub's shared monotonic counter.
type scopedRouteUpdater struct {
	hub      *tableConsumerHub
	table    uint32
	instance string
	handler  rpc.OriginAdmissionLookupHandler
}

func (u *scopedRouteUpdater) NetworkInstance() string { return u.instance }

func (u *scopedRouteUpdater) NextAdmissionID() (uint64, error) {
	return u.hub.nextAdmissionID(u)
}

func (u *scopedRouteUpdater) ReleaseAdmissionID(id uint64) {
	u.hub.releaseAdmissionID(id)
}

func (u *scopedRouteUpdater) OnOriginAdmissionLookup(handler rpc.OriginAdmissionLookupHandler) {
	u.handler = handler
}

func (u *scopedRouteUpdater) UpdateRoute(ctx context.Context, peerSelector, command string) (uint32, uint32, error) {
	if u.instance == "" {
		return u.hub.base.UpdateRoute(ctx, peerSelector, command)
	}
	out, err := u.UpdateRouteRequestResult(ctx, rpc.UpdateRouteInput{
		NetworkInstance: u.instance,
		PeerSelector:    peerSelector,
		Command:         command,
	})
	if err != nil {
		return 0, 0, err
	}
	return out.Announced, out.Withdrawn, nil
}

func (u *scopedRouteUpdater) UpdateRouteResult(ctx context.Context, peerSelector, command string) (*rpc.UpdateRouteOutput, error) {
	if u.instance == "" {
		return u.hub.base.UpdateRouteResult(ctx, peerSelector, command)
	}
	return u.UpdateRouteRequestResult(ctx, rpc.UpdateRouteInput{
		NetworkInstance: u.instance,
		PeerSelector:    peerSelector,
		Command:         command,
	})
}

func (u *scopedRouteUpdater) UpdateRouteRequestResult(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if u.instance != "" && input.NetworkInstance == "" {
		input.NetworkInstance = u.instance
	}
	return u.hub.base.UpdateRouteRequestResult(ctx, input)
}

func (u *scopedRouteUpdater) RaiseIssue(ctx context.Context, issue sdk.Issue) error {
	reporter, ok := u.hub.base.(issueReporter)
	// refuse-by-default: guards tableConsumerHub.ensureTable -- a base updater without issueReporter has no report bus to publish to
	if !ok {
		return nil
	}
	if u.instance != "" && issue.NetworkInstance == "" {
		issue.NetworkInstance = u.instance
	}
	return reporter.RaiseIssue(ctx, issue)
}

func canonicalInstanceName(instance string) string {
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

// resolveStateEventTable maps a peer state event's network-instance name to its
// routing table ID. Default ("", "default") maps to mainTable (254). Named
// instances resolve from the hub first and then from the process-wide
// networkinstance registry; an unknown named instance returns (0, false) so the
// caller fails closed rather than falling back to table 254.
func resolveStateEventTable(instance string, hub *tableConsumerHub) (uint32, bool) {
	inst := canonicalInstanceName(instance)
	if inst == "" {
		return mainTable, true
	}
	if table, ok := hub.tableForInstance(inst); ok {
		return table, true
	}
	for _, entry := range networkinstance.GetRegistry().Named() {
		if entry.Name == inst {
			return entry.TableID, true
		}
	}
	return 0, false
}

// instanceLabelForTable returns the Prometheus network_instance label for table
// ("default" for mainTable, the configured instance name for a VRF table).
func instanceLabelForTable(table uint32) string {
	if table == mainTable {
		return networkinstance.DefaultName
	}
	if name, ok := getTableHub().instanceForTable(table); ok {
		return name
	}
	for _, entry := range networkinstance.GetRegistry().Named() {
		if entry.TableID == table {
			return entry.Name
		}
	}
	return textbuf.StringUint32(table)
}
