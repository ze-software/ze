// Design: docs/architecture/forked-route-install.md -- forked route install via Loc-RIB RPC
// Related: dispatch.go -- the plugin->engine RPC switch these handlers hang off
//
// A forked (external, out-of-process) route-installing plugin (OSPF, IS-IS) cannot
// reach the engine's process-wide Loc-RIB singleton: locrib.Default() returns nil
// in a subprocess (default.go, guarded on ze.plugin.hub.token). These handlers are
// the cross-process bridge: the plugin ships its computed routes as a batch, the
// engine applies each one to the Loc-RIB of the route table it names, in
// locrib.DefaultTables() -- the REAL singleton in the engine process -- and
// sysrib's OnChange subscription programs the kernel exactly as it does for an
// in-process installer. See docs/architecture/rib/unified-locrib.md for the
// locrib->sysrib->fibkernel path this reuses unchanged.
//
// The engine tracks each plugin's installed routes per table (installedByPlugin)
// so a disconnect withdraws them (AC-8): a forked plugin that dies without
// withdrawing must not leave stale routes in the kernel. The last installer of a
// route owns it, and a plugin withdraws only the routes it owns.

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/nexthop"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// maxProtocolNameLen caps an accepted redistevents protocol name. A forked plugin
// names its own protocol ("ospf", "isis"); a longer value is malformed input.
const maxProtocolNameLen = 64

// The route RPCs, as a refusal names them.
const (
	routeOpInstall = "route-install"
	routeOpRemove  = "route-remove"
	routeOpMetrics = "route-metrics"
)

// routeKey is the (table, family, prefix, source, instance) identity of one
// Loc-RIB path a forked plugin installed. It is comparable, so it keys the
// per-plugin tracking set that disconnect cleanup withdraws (AC-8).
type routeKey struct {
	table    uint32
	fam      family.Family
	prefix   netip.Prefix
	source   redistevents.ProtocolID
	instance uint32
}

// opRouteInstall is the shared handler for route-install (registered as the
// engineOp for rpc.MethodRouteInstall): it applies the batch to the engine's
// Loc-RIBs and records the routes under the plugin name for disconnect cleanup.
// Before unification this existed only on the JSON switch; deriving it from the
// registry gives it a Direct arm too (AC-5), a pure addition.
//
// the input/apply/output types differ and merging them via generics hurts clarity.
//
//nolint:dupl // route-install and route-remove are deliberately parallel handlers;
func (s *Server) opRouteInstall(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.RouteInstallInput
	if err := json.Unmarshal(params, &input); err != nil {
		s.routeCounter().With(proc.Name(), "install", "error").Inc()
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid route-install params: ").Err(err).String()}
	}
	keys, err := s.installPluginRoutes(proc.Name(), input)
	if err != nil {
		s.routeCounter().With(proc.Name(), "install", "error").Inc()
		return nil, err
	}
	s.routeCounter().With(proc.Name(), "install", "ok").Inc()
	return &rpc.RouteInstallOutput{Installed: uint32(len(keys))}, nil
}

// installPluginRoutes applies a batch and makes pluginName the owner of its
// routes, as one operation.
func (s *Server) installPluginRoutes(pluginName string, input rpc.RouteInstallInput) ([]routeKey, error) {
	s.routeApplyMu.Lock()
	defer s.routeApplyMu.Unlock()
	keys, err := applyRouteInstall(locrib.DefaultTables(), input)
	if err != nil {
		return nil, err
	}
	s.recordInstalled(pluginName, keys)
	return keys, nil
}

// opRouteRemove is the shared handler for route-remove (registered as the
// engineOp for rpc.MethodRouteRemove): it withdraws the plugin's own routes of
// the batch from the engine's Loc-RIBs and drops them from its tracking.
//
//nolint:dupl // parallel with opRouteInstall by design; see the note there.
func (s *Server) opRouteRemove(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.RouteRemoveInput
	if err := json.Unmarshal(params, &input); err != nil {
		s.routeCounter().With(proc.Name(), "remove", "error").Inc()
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid route-remove params: ").Err(err).String()}
	}
	keys, err := s.removePluginRoutes(proc.Name(), input)
	if err != nil {
		s.routeCounter().With(proc.Name(), "remove", "error").Inc()
		return nil, err
	}
	s.routeCounter().With(proc.Name(), "remove", "ok").Inc()
	return &rpc.RouteRemoveOutput{Removed: uint32(len(keys))}, nil
}

// removePluginRoutes withdraws the routes of a batch that pluginName owns, and
// returns their keys. A route another plugin installed is skipped, not refused:
// the plugin that asks holds no route there any more.
func (s *Server) removePluginRoutes(pluginName string, input rpc.RouteRemoveInput) ([]routeKey, error) {
	tables := locrib.DefaultTables()
	if tables == nil {
		return nil, fmt.Errorf("route-remove: engine has no Loc-RIB")
	}
	keys, err := parseRouteRemove(input)
	if err != nil {
		return nil, err
	}
	s.routeApplyMu.Lock()
	defer s.routeApplyMu.Unlock()
	owned := s.unrecordInstalled(pluginName, keys)
	removeRoutes(tables, owned)
	return owned, nil
}

// routeCounter lazily builds ze_route_install_rpc_total from the configured metrics
// registry (a nop when metrics are disabled or the server has no config, e.g. a
// unit-test zero-value Server).
func (s *Server) routeCounter() metrics.CounterVec {
	s.routeMetricOnce.Do(func() {
		if s.config == nil || s.config.MetricsRegistry == nil {
			s.routeInstallRPCs = metrics.NopRegistry{}.CounterVec("", "", nil)
			return
		}
		s.routeInstallRPCs = s.config.MetricsRegistry.CounterVec(
			"ze_route_install_rpc_total",
			"Forked-plugin route-install/route-remove RPCs handled by the engine, by plugin, op, and result.",
			[]string{"plugin", "op", "result"},
		)
	})
	return s.routeInstallRPCs
}

// installOp is one validated, parsed route ready to insert into the Loc-RIB.
type installOp struct {
	table  uint32
	fam    family.Family
	prefix netip.Prefix
	path   locrib.Path
}

// checkRouteTable refuses an entry that names no route table, or one no route
// can name. op is the RPC the refusal names.
func checkRouteTable(op, prefix string, table uint32) error {
	if table == 0 {
		var problem, fix textbuf.Buffer
		problem.Str(op).Str(": route ").Str(prefix).Str(" names no route table")
		fix.Str(`add "table-id": `).Uint32(networkinstance.DefaultTableID).Str(" to the entry")
		if op != routeOpMetrics { // Metrics answer for the main table alone.
			fix.Str(" for the main table, or the number of the table it belongs to")
		}
		return opererr.New(problem.String(),
			"a route belongs to exactly one table, and Ze does not guess it", fix.String())
	}
	if err := networkinstance.ValidateRouteTable(table); err != nil {
		return fmt.Errorf("%s: route %s: %w", op, prefix, err)
	}
	return nil
}

// applyRouteInstall validates a route-install batch and applies each entry to the
// store of the table it names. It builds every op FIRST (so a malformed entry
// fails the whole batch before any partial apply), then inserts. The protocol
// NAME is re-resolved to THIS process's ProtocolID via the engine's registered
// protocol lookup. The source remains canonical "bgp"; its eBGP/iBGP flags select
// the administrative-distance class. Returns the keys applied.
func applyRouteInstall(tables *locrib.TableSet, input rpc.RouteInstallInput) ([]routeKey, error) {
	if tables == nil {
		return nil, fmt.Errorf("route-install: engine has no Loc-RIB")
	}
	ops, err := parseRouteInstall(routeOpInstall, input)
	if err != nil {
		return nil, err
	}
	// Every store is found before the first insert, so a batch is applied
	// whole or not at all.
	stores := make([]*locrib.RIB, len(ops))
	for i := range ops {
		stores[i], err = tables.Table(ops[i].table)
		if err != nil {
			return nil, fmt.Errorf("route-install: route %s: %w", ops[i].prefix, err)
		}
	}
	keys := make([]routeKey, 0, len(ops))
	for i := range ops {
		stores[i].InsertForward(ops[i].fam, ops[i].prefix, ops[i].path, nil)
		keys = append(keys, routeKey{
			table: ops[i].table, fam: ops[i].fam, prefix: ops[i].prefix,
			source: ops[i].path.Source, instance: ops[i].path.Instance,
		})
	}
	return keys, nil
}

// parseRouteInstall validates self-contained route offers without applying them.
// Metrics previews and actual installs MUST use this same wire interpretation. op
// is the RPC a refusal names.
func parseRouteInstall(op string, input rpc.RouteInstallInput) ([]installOp, error) {
	ops := make([]installOp, 0, len(input.Routes))
	cache := make(map[string]redistevents.ProtocolID)
	for i := range input.Routes {
		e := &input.Routes[i]
		id, err := resolveProtocol(op, e.Protocol, cache)
		if err != nil {
			return nil, err
		}
		prefix, err := netip.ParsePrefix(e.Prefix)
		if err != nil {
			return nil, fmt.Errorf("%s: bad prefix %q: %w", op, e.Prefix, err)
		}
		// 10.0.0.1/24 and 10.0.0.0/24 are one route: the Loc-RIB and the owner
		// tracking key on the prefix, so both spellings must give one key.
		prefix = prefix.Masked()
		if err := checkRouteTable(op, e.Prefix, e.TableID); err != nil {
			return nil, err
		}
		if e.NextHopTableID != 0 {
			if err := networkinstance.ValidateRouteTable(e.NextHopTableID); err != nil {
				return nil, fmt.Errorf("%s: route %s: next hop: %w", op, e.Prefix, err)
			}
		}
		var nextHop netip.Addr
		if e.NextHop != "" {
			nextHop, err = netip.ParseAddr(e.NextHop)
			if err != nil {
				return nil, fmt.Errorf("%s: bad next-hop %q: %w", op, e.NextHop, err)
			}
		}
		var backup netip.Addr
		if e.BackupNextHop != "" {
			backup, err = netip.ParseAddr(e.BackupNextHop)
			if err != nil {
				return nil, fmt.Errorf("%s: bad backup-next-hop %q: %w", op, e.BackupNextHop, err)
			}
		}
		var srv6SID netip.Addr
		if e.SRv6SID != "" {
			srv6SID, err = netip.ParseAddr(e.SRv6SID)
			if err != nil {
				return nil, fmt.Errorf("%s: bad SRv6 SID %q: %w", op, e.SRv6SID, err)
			}
			if !srv6SID.Is6() {
				return nil, fmt.Errorf("%s: SRv6 SID %q is not IPv6", op, e.SRv6SID)
			}
			if srv6SID.Is4In6() {
				return nil, fmt.Errorf("%s: SRv6 SID %q is IPv4-mapped", op, e.SRv6SID)
			}
		}
		ecmp, err := parseWireNextHops(op, e.ECMP)
		if err != nil {
			return nil, err
		}
		// No distance is resolved here. The Loc-RIB ranks every path at the
		// distance `rib { distance { } }` declares for its protocol, looked up
		// when it ranks, so a forked plugin that never sees the declaration is
		// ranked by it all the same. Only a route's own override crosses the wire.
		var override uint8
		hasOverride := e.DistanceOverride != nil
		if hasOverride {
			override = *e.DistanceOverride
		}
		level, routeType, err := parseFilterFields(op, e)
		if err != nil {
			return nil, err
		}
		ops = append(ops, installOp{
			table:  e.TableID,
			fam:    family.Family{AFI: family.AFI(e.AFI), SAFI: family.SAFI(e.SAFI)},
			prefix: prefix,
			path: locrib.Path{
				Source:              id,
				Instance:            e.Instance,
				NextHopTableID:      e.NextHopTableID,
				NextHop:             nextHop,
				Interface:           e.Interface,
				OnLink:              e.OnLink,
				Weight:              e.Weight,
				RouteType:           routetype.Type(e.RouteType),
				DistanceOverride:    override,
				HasDistanceOverride: hasOverride,
				Metric:              e.Metric,
				Labels:              e.Labels,
				PathMTU:             e.PathMTU,
				SRv6SID:             srv6SID,
				IsEBGP:              e.IsEBGP,
				IsBGP:               e.IsBGP,
				AIGP:                e.AIGP,
				AIGPPresent:         e.AIGPPresent,
				MetricRecursive:     e.MetricRecursive,
				LocalAggregate:      e.LocalAggregate,
				ECMP:                ecmp,
				BackupNextHop:       backup,
				BackupRepairLabels:  e.BackupRepairLabels,
				BackupInterface:     e.BackupInterface,
				BackupOnLink:        e.BackupOnLink,
				// The fields a Loc-RIB import filter reads. A plugin that
				// omits them sends a route that does not carry them, which
				// is what the gate then judges (rpc.RouteInstallEntry).
				Tag:           e.Tag,
				HasTag:        e.HasTag,
				Level:         level,
				OSPFRouteType: routeType,
			},
		})
	}
	return ops, nil
}

// parseFilterFields reads an entry's IS-IS level and OSPF route type. A value
// outside the numbering is malformed input and fails the whole batch, the same
// as a bad prefix does: a route must never reach a filter as a level or a path
// type it does not have.
func parseFilterFields(op string, e *rpc.RouteInstallEntry) (ribpolicy.ISISLevel, ribpolicy.OSPFRouteType, error) {
	level := ribpolicy.ISISLevel(e.Level)
	if level > ribpolicy.ISISLevel2 {
		return 0, 0, fmt.Errorf("%s: route %s: level %d is not an IS-IS level (1 or 2, or 0 for none)", op, e.Prefix, e.Level)
	}
	routeType := ribpolicy.OSPFRouteType(e.OSPFRouteType)
	if routeType > ribpolicy.OSPFNSSA2 {
		return 0, 0, fmt.Errorf("%s: route %s: ospf-route-type %d is not an OSPF path type (1 to 6, or 0 for none)", op, e.Prefix, e.OSPFRouteType)
	}
	return level, routeType, nil
}

// parseWireNextHops parses an entry's equal-cost set. A member names a gateway,
// a device, or both; one that names neither is malformed input and fails the
// whole batch, the same as a bad prefix does.
func parseWireNextHops(op string, set []rpc.RouteNextHop) ([]nexthop.NextHop, error) {
	if len(set) == 0 {
		return nil, nil
	}
	out := make([]nexthop.NextHop, 0, len(set))
	for i := range set {
		m := &set[i]
		nh := nexthop.NextHop{Interface: m.Interface, OnLink: m.OnLink, Weight: m.Weight}
		if m.NextHop != "" {
			addr, err := netip.ParseAddr(m.NextHop)
			if err != nil {
				return nil, fmt.Errorf("%s: bad ecmp next-hop %q: %w", op, m.NextHop, err)
			}
			nh.Addr = addr
		}
		if !nh.Addr.IsValid() && nh.Interface == "" {
			return nil, fmt.Errorf("%s: ecmp member names neither a next-hop nor an interface", op)
		}
		out = append(out, nh)
	}
	return out, nil
}

// parseRouteRemove validates a whole route-remove batch without applying it, and
// returns the key each entry names. A bad entry refuses the batch.
func parseRouteRemove(input rpc.RouteRemoveInput) ([]routeKey, error) {
	keys := make([]routeKey, 0, len(input.Routes))
	cache := make(map[string]redistevents.ProtocolID)
	for i := range input.Routes {
		e := &input.Routes[i]
		id, err := resolveProtocol(routeOpRemove, e.Protocol, cache)
		if err != nil {
			return nil, err
		}
		prefix, err := netip.ParsePrefix(e.Prefix)
		if err != nil {
			return nil, fmt.Errorf("route-remove: bad prefix %q: %w", e.Prefix, err)
		}
		prefix = prefix.Masked() // The key route-install stored it under.
		if err := checkRouteTable(routeOpRemove, e.Prefix, e.TableID); err != nil {
			return nil, err
		}
		keys = append(keys, routeKey{
			table:    e.TableID,
			fam:      family.Family{AFI: family.AFI(e.AFI), SAFI: family.SAFI(e.SAFI)},
			prefix:   prefix,
			source:   id,
			instance: e.Instance,
		})
	}
	return keys, nil
}

// removeRoutes withdraws each key from the store of its table. A table with no
// store holds no route, so nothing is created for it.
func removeRoutes(tables *locrib.TableSet, keys []routeKey) {
	for i := range keys {
		rib, ok := tables.Lookup(keys[i].table)
		if !ok {
			continue
		}
		rib.Remove(keys[i].fam, keys[i].prefix, keys[i].source, keys[i].instance)
	}
}

// resolveProtocol maps a wire protocol NAME to this process's ProtocolID via a
// LOOKUP -- never a registration. The engine binary contains every in-tree
// route-installing protocol, so their names are registered at package init (e.g.
// ospfProtocolID = redistevents.RegisterProtocol("ospf")) regardless of which
// plugins are loaded or forked; an unknown name is therefore malformed or foreign
// and is REJECTED. Rejecting (rather than register-on-demand) is load-bearing:
// registering arbitrary wire-supplied names would pollute the process-global
// redistevents registry and, once ~65535 distinct names accumulate, panic it
// (registry.go RegisterProtocol) -- crashing the engine from untrusted-ish plugin
// input. cache dedupes the lookup within one batch (a batch shares one protocol
// name in practice, so this is one lookup per batch, not per route).
func resolveProtocol(op, name string, cache map[string]redistevents.ProtocolID) (redistevents.ProtocolID, error) {
	if name == "" {
		return 0, fmt.Errorf("%s: empty protocol name", op)
	}
	if len(name) > maxProtocolNameLen {
		return 0, fmt.Errorf("%s: protocol name too long (%d > %d)", op, len(name), maxProtocolNameLen)
	}
	if id, ok := cache[name]; ok {
		return id, nil
	}
	id, ok := redistevents.ProtocolIDOf(name)
	if !ok {
		return 0, fmt.Errorf("%s: unknown protocol %q (not registered in the engine)", op, name)
	}
	cache[name] = id
	return id, nil
}

// recordInstalled adds keys to the plugin's live-route set (AC-8 tracking) and
// takes them out of every other plugin's: the path just installed replaced
// theirs, so the last installer owns the route.
func (s *Server) recordInstalled(pluginName string, keys []routeKey) {
	if len(keys) == 0 {
		return
	}
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	if s.installedByPlugin == nil {
		s.installedByPlugin = make(map[string]map[routeKey]struct{})
	}
	set := s.installedByPlugin[pluginName]
	if set == nil {
		set = make(map[routeKey]struct{})
		s.installedByPlugin[pluginName] = set
	}
	for _, k := range keys {
		set[k] = struct{}{}
	}
	for name, other := range s.installedByPlugin {
		if name == pluginName {
			continue
		}
		for _, k := range keys {
			delete(other, k)
		}
		if len(other) == 0 {
			delete(s.installedByPlugin, name)
		}
	}
}

// unrecordInstalled drops keys from the plugin's live-route set (an explicit
// withdraw the plugin performed). It returns the keys the plugin held, each once.
func (s *Server) unrecordInstalled(pluginName string, keys []routeKey) []routeKey {
	if len(keys) == 0 {
		return nil
	}
	s.routeMu.Lock()
	defer s.routeMu.Unlock()
	set := s.installedByPlugin[pluginName] // A plugin that installed nothing owns no key.
	owned := make([]routeKey, 0, len(keys))
	for _, k := range keys {
		if _, ok := set[k]; !ok {
			continue
		}
		delete(set, k)
		owned = append(owned, k)
	}
	if len(set) == 0 {
		delete(s.installedByPlugin, pluginName)
	}
	return owned
}

// withdrawPluginRoutes removes every route a plugin owns from the engine's
// Loc-RIBs and clears its tracking. Called from cleanupProcess on disconnect (AC-8).
func (s *Server) withdrawPluginRoutes(pluginName string) {
	s.routeMu.Lock()
	set := s.installedByPlugin[pluginName]
	keys := make([]routeKey, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	s.routeMu.Unlock()
	if len(keys) == 0 {
		return
	}
	// In chunks, so that a full table does not make another plugin's batch or
	// clean-up wait for all of it. Another plugin may take a route over between
	// two chunks: withdrawChunk leaves what this plugin no longer owns.
	withdrawn := 0
	for first := 0; first < len(keys); first += withdrawChunkRoutes {
		withdrawn += s.withdrawChunk(pluginName, keys[first:min(first+withdrawChunkRoutes, len(keys))])
	}
	logger().Debug("withdrew forked plugin routes on disconnect", "plugin", pluginName, "routes", withdrawn)
}

// withdrawChunkRoutes bounds how many routes withdrawPluginRoutes removes under
// one hold of routeApplyMu.
const withdrawChunkRoutes = 4096

// withdrawChunk withdraws the routes of keys that pluginName still owns, as one
// operation, and returns how many those were.
func (s *Server) withdrawChunk(pluginName string, keys []routeKey) int {
	s.routeApplyMu.Lock()
	defer s.routeApplyMu.Unlock()
	owned := s.unrecordInstalled(pluginName, keys)
	tables := locrib.DefaultTables()
	if tables == nil {
		return 0
	}
	byTable := make(map[uint32][]locrib.RemoveKey)
	for i := range owned {
		k := &owned[i]
		byTable[k.table] = append(byTable[k.table], locrib.RemoveKey{
			Family:   k.fam,
			Prefix:   k.prefix,
			Source:   k.source,
			Instance: k.instance,
		})
	}
	for table, removals := range byTable {
		// Every tracked route was installed, so its table has a store.
		if rib, ok := tables.Lookup(table); ok {
			rib.RemoveBatch(removals)
		}
	}
	return len(owned)
}
