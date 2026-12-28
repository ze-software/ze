// Design: docs/guide/redistribution.md -- cross-instance EventBus route leaking
// Design: docs/architecture/forked-route-install.md -- routeinstall.NewForTable fallback in forked mode
// Related: redistribute.go -- handleBatch invokes instanceLeaks on EventBus route batches
// Related: replay.go -- handleReplayBatch replays routes for cross-instance imports

package redistribute

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
)

const instanceImportSinkCode = "doctor-redistribute-instance-leak-sink"

var instanceImportSinkMeta = diagnostic.CodeMeta{
	Code:        instanceImportSinkCode,
	Title:       "Cross-instance route leak skipped an unavailable target Loc-RIB",
	Description: "The redistribute orchestrator could not open the target network instance Loc-RIB or had no active evaluator when applying a cross-instance import batch. Inspect `ze show doctor` and verify that sysrib and network-instance initialization succeeded, then trigger a config reload or restart.",
	Examples:    []string{"ze show diagnostic doctor-redistribute-instance-leak-sink", showErrorsCmd},
}

// leakSink writes leaked paths into one target routing table's Loc-RIB
// (in-process *locrib.RIB or forked *routeinstall.Sink).
type leakSink interface {
	InsertForward(fam family.Family, prefix netip.Prefix, p locrib.Path)
	Remove(fam family.Family, prefix netip.Prefix, source redistevents.ProtocolID, instance uint32)
	Flush()
}

type localLeakSink struct {
	rib *locrib.RIB
}

func (s localLeakSink) InsertForward(fam family.Family, prefix netip.Prefix, p locrib.Path) {
	s.rib.InsertForward(fam, prefix, p, nil)
}

func (s localLeakSink) Remove(fam family.Family, prefix netip.Prefix, source redistevents.ProtocolID, instance uint32) {
	s.rib.Remove(fam, prefix, source, instance)
}

func (localLeakSink) Flush() {}

type leakKey struct {
	targetTable uint32
	sourceTable uint32
	origProto   redistevents.ProtocolID
	fam         family.Family
	prefix      netip.Prefix
}

type leakRecord struct {
	route configredist.RedistRoute
	entry redistevents.RouteChangeEntry
	path  locrib.Path
}

// leakManager manages cross-instance EventBus route leaking into target
// table Loc-RIBs, handling both in-process (*locrib.TableSet) and forked
// (routeinstall.NewForTable) placements as well as live config reloads and
// clean shutdown withdrawals.
//
// Safe for concurrent use: opMu serializes batch/reload/withdraw operations
// so Loc-RIB writes and held state never reorder across concurrent producers.
type leakManager struct {
	opMu             sync.Mutex
	mu               sync.Mutex
	useDefaultTables bool
	tables           *locrib.TableSet
	ctx              context.Context //nolint:containedctx // plugin run context passed to routeinstall.NewForTable for RPC cancellation on stop
	client           routeinstall.Client
	sinks            map[uint32]leakSink
	bgpTables        map[uint32]bool
	held             map[leakKey]leakRecord
}

func newLeakManager() *leakManager {
	return &leakManager{
		useDefaultTables: true,
		sinks:            make(map[uint32]leakSink),
		bgpTables:        make(map[uint32]bool),
		held:             make(map[leakKey]leakRecord),
	}
}

var instanceLeaks = newLeakManager()

func (m *leakManager) setRuntime(ctx context.Context, client routeinstall.Client) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.ctx = ctx
	m.client = client
	clear(m.sinks)
	m.mu.Unlock()
}

func (m *leakManager) setTableSet(tables *locrib.TableSet) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.useDefaultTables = false
	m.tables = tables
	clear(m.sinks)
	m.mu.Unlock()
}

func (m *leakManager) resetDefaultTables() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	m.useDefaultTables = true
	m.tables = nil
	m.ctx = nil
	m.client = nil
	clear(m.sinks)
	clear(m.bgpTables)
	clear(m.held)
	m.mu.Unlock()
}

func (m *leakManager) setBGPTables(tables map[uint32]bool) {
	m.mu.Lock()
	m.bgpTables = maps.Clone(tables)
	if m.bgpTables == nil {
		m.bgpTables = make(map[uint32]bool)
	}
	m.mu.Unlock()
}

func (m *leakManager) targetHasBGP(table uint32) bool {
	m.mu.Lock()
	has := m.bgpTables[table]
	m.mu.Unlock()
	return has
}

func (m *leakManager) sinkForLocked(targetTable uint32) (leakSink, error) {
	if s, ok := m.sinks[targetTable]; ok {
		return s, nil
	}
	tables := m.tables
	if m.useDefaultTables {
		tables = locrib.DefaultTables()
	}
	if tables != nil {
		rib, err := tables.Table(targetTable)
		if err != nil {
			return nil, err
		}
		s := localLeakSink{rib: rib}
		m.sinks[targetTable] = s
		return s, nil
	}
	if m.client != nil && m.ctx != nil {
		s := routeinstall.NewForTable(m.ctx, m.client, targetTable)
		m.sinks[targetTable] = s
		return s, nil
	}
	return nil, errors.New("redistribute: no target Loc-RIB or route-install client available")
}

// applyBatch applies one EventBus RouteChangeBatch (live or replay) to any
// matching cross-instance import rules. Rejects entries with NextHopTableID != 0
// to prevent transitive multi-hop EventBus re-leaking, and skips BGP entries
// when the target instance has BGP configured (handled by Option B2 bgp-rib).
func (m *leakManager) applyBatch(ev *configredist.Evaluator, b *redistevents.RouteChangeBatch, isReplay bool, removedSince func(*redistevents.RouteChangeEntry) bool) {
	if ev == nil {
		return
	}
	if !ev.HasAnyInstanceImport() {
		return
	}
	if b == nil {
		return
	}
	origName := redistevents.ProtocolName(b.Protocol)
	if origName == "" {
		return
	}
	imports := ev.InstanceImports()
	if len(imports) == 0 {
		return
	}
	famVal := family.Family{AFI: family.AFI(b.AFI), SAFI: family.SAFI(b.SAFI)}
	vrfLeakID := redistevents.RegisterVRFLeakProtocol()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	flushed := make(map[leakSink]struct{})
	for i := range b.Entries {
		entry := &b.Entries[i]
		if entry.Table == 0 {
			continue
		}
		if !entry.Prefix.IsValid() {
			continue
		}
		// Reject multi-hop transitive EventBus re-leaking.
		if entry.NextHopTableID != 0 {
			continue
		}
		if isReplay && entry.Action != redistevents.ActionAdd {
			continue
		}
		if isReplay && removedSince != nil && removedSince(entry) {
			continue
		}

		route := redistRoute(origName, b.Protocol, famVal, entry)
		applyBatchOriginAS(&route, b.OriginASN)

		for rIdx := range imports {
			rule := &imports[rIdx]
			if entry.Table != rule.SourceTable {
				continue
			}
			key := leakKey{
				targetTable: rule.TargetTable,
				sourceTable: entry.Table,
				origProto:   b.Protocol,
				fam:         famVal,
				prefix:      entry.Prefix,
			}
			// Phase 5 Option B2 bgp-rib handles BGP-to-BGP leaking zero-copy with full attributes.
			if origName == bgpDestination && m.targetHasBGP(rule.TargetTable) {
				if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
					flushed[sink] = struct{}{}
				}
				continue
			}

			switch entry.Action {
			case redistevents.ActionAdd:
				sets, accepted := rule.Accept(route.Route)
				if !accepted {
					if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
						flushed[sink] = struct{}{}
					}
					continue
				}
				path := buildLeakedPath(vrfLeakID, origName, b.Protocol, entry, sets)
				rec := leakRecord{route: route, entry: *entry, path: path}
				if sink, changed := m.upsertHeldLocked(key, &rec); changed {
					flushed[sink] = struct{}{}
				}
			case redistevents.ActionRemove:
				if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
					flushed[sink] = struct{}{}
				}
			case redistevents.ActionUnspecified:
			default:
			}
		}
	}
	for sink := range flushed {
		sink.Flush()
	}
}

func (m *leakManager) upsertHeldLocked(key leakKey, rec *leakRecord) (leakSink, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.held[key]; ok && prev.path.Equal(rec.path) {
		m.held[key] = *rec
		return nil, false
	}
	sink, err := m.sinkForLocked(key.targetTable)
	if err != nil {
		logger().Warn("redistribute: cannot open target Loc-RIB for cross-instance leak",
			"code", instanceImportSinkCode,
			"target_table", key.targetTable, "source_table", key.sourceTable, "prefix", key.prefix, "error", err)
		return nil, false
	}
	m.held[key] = *rec
	sink.InsertForward(key.fam, key.prefix, rec.path)
	return sink, true
}

func (m *leakManager) removeHeldLocked(key leakKey, vrfLeakID redistevents.ProtocolID) (leakSink, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.held[key]; !ok {
		return nil, false
	}
	delete(m.held, key)
	sink, err := m.sinkForLocked(key.targetTable)
	if err != nil {
		logger().Warn("redistribute: cannot open target Loc-RIB to withdraw leaked route",
			"code", instanceImportSinkCode,
			"target_table", key.targetTable, "source_table", key.sourceTable, "prefix", key.prefix, "error", err)
		return nil, false
	}
	sink.Remove(key.fam, key.prefix, vrfLeakID, leakedPathInstance(key.sourceTable, key.origProto))
	return sink, true
}

// reconcile re-evaluates every held leaked route against ev (after reload/rollback),
// withdrawing routes that no longer match or now defer to Option B2 BGP leaking,
// and updating routes whose chain sets changed.
func (m *leakManager) reconcile(ev *configredist.Evaluator) {
	vrfLeakID := redistevents.RegisterVRFLeakProtocol()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	keys := slices.Collect(maps.Keys(m.held))
	m.mu.Unlock()

	flushed := make(map[leakSink]struct{})
	for _, key := range keys {
		m.mu.Lock()
		rec, ok := m.held[key]
		hasBGP := m.bgpTables[key.targetTable]
		m.mu.Unlock()
		if !ok {
			continue
		}
		origName := redistevents.ProtocolName(key.origProto)
		if ev == nil {
			if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
				flushed[sink] = struct{}{}
			}
			continue
		}
		if origName == bgpDestination && hasBGP {
			if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
				flushed[sink] = struct{}{}
			}
			continue
		}
		sets, accepted := ev.AcceptInstanceImport(key.sourceTable, key.targetTable, rec.route.Route)
		if !accepted {
			if sink, removed := m.removeHeldLocked(key, vrfLeakID); removed {
				flushed[sink] = struct{}{}
			}
			continue
		}
		updated := buildLeakedPath(vrfLeakID, origName, key.origProto, &rec.entry, sets)
		if !updated.Equal(rec.path) {
			rec.path = updated
			if sink, changed := m.upsertHeldLocked(key, &rec); changed {
				flushed[sink] = struct{}{}
			}
		}
	}
	for sink := range flushed {
		sink.Flush()
	}
}

// withdrawLocalPaths withdraws all leaked paths from in-process Loc-RIBs on stop.
// When running forked against a nil DefaultTables(), engine disconnect cleanup
// withdraws routes owned by the exited process connection.
func (m *leakManager) withdrawLocalPaths() {
	vrfLeakID := redistevents.RegisterVRFLeakProtocol()

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	if m.useDefaultTables && locrib.DefaultTables() == nil {
		clear(m.held)
		clear(m.sinks)
		m.mu.Unlock()
		return
	}
	flushed := make(map[leakSink]struct{})
	for key := range m.held {
		sink, err := m.sinkForLocked(key.targetTable)
		if err != nil {
			continue
		}
		sink.Remove(key.fam, key.prefix, vrfLeakID, leakedPathInstance(key.sourceTable, key.origProto))
		flushed[sink] = struct{}{}
	}
	clear(m.held)
	m.mu.Unlock()
	for sink := range flushed {
		sink.Flush()
	}
}

func leakedPathInstance(sourceTable uint32, origProto redistevents.ProtocolID) uint32 {
	return (sourceTable << 16) | uint32(origProto)
}

func buildLeakedPath(vrfLeakID redistevents.ProtocolID, _ string, origProtoID redistevents.ProtocolID, entry *redistevents.RouteChangeEntry, sets ribpolicy.Sets) locrib.Path {
	metric := entry.Metric
	if sets.HasMetric {
		metric = sets.Metric
	}
	tag := entry.Tag
	hasTag := entry.Tag != 0
	if sets.HasTag {
		tag = sets.Tag
		hasTag = true
	}
	return locrib.Path{
		Source:              vrfLeakID,
		Instance:            leakedPathInstance(entry.Table, origProtoID),
		NextHop:             entry.NextHop,
		NextHopTableID:      entry.Table,
		Metric:              metric,
		DistanceOverride:    entry.DistanceOverride,
		HasDistanceOverride: entry.HasDistanceOverride,
		Tag:                 tag,
		HasTag:              hasTag,
		IsEBGP:              entry.BGPClass == redistevents.BGPClassExternal,
		IsBGP:               entry.BGPClass != redistevents.BGPClassUnspecified,
	}
}
