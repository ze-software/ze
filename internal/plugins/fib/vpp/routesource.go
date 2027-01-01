// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the FIB source that marks Ze's IP routes in VPP
// Related: backend.go -- every IP route add and delete goes through sendRoute
// Related: mpls.go -- labeled pushes are IP routes and go through sendRoute too
// Related: mplsstale.go -- the same stale-mark-then-sweep for MPLS table 0
// Related: doctor_route.go -- the fib-vpp-stale-routes check reports what the sweep could not do
// Related: route_failure.go -- claims a wanted route that failed, so the sweep keeps it
// Related: doctor_source_order.go -- reports a source VPP prefers to this one
// Related: drift_record.go -- what sendRoute records of each route
// Related: drift.go -- compares the routes of this source with that record
//
// VPP keeps its FIB when Ze stops, so the IP routes and labeled pushes a
// previous fib-vpp writer installed keep forwarding after a Ze restart. A
// kernel route carries rtm_protocol, which is how fib-kernel's startupSweep
// tells its own routes apart; a VPP route carries the FIB source that added
// it. ip_route_add_del (v1) always adds under FIB_SOURCE_API, which every
// binary-API client shares (static routes on VPP included), so it proves
// nothing about who installed a route. fib-vpp therefore registers a source of
// its own, named fibSourceName, with fib_source_add, and installs and removes
// every IP route under it with ip_route_add_del_v2. A writer that opens dumps
// each IP table with ip_route_v2_dump filtered on that source (VPP lists only the
// prefixes it forwards by this source, so a route that another source hides is not
// marked), and once a network instance is due (stalesweep) removes every one
// listed that this run has not installed or removed since. A delete names the
// source, so it takes away only fib-vpp's contribution: an interface, DHCP, CLI
// or other API client's route for the same prefix stays.
package fibvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
)

// fibSourceName is the VPP FIB source fib-vpp installs its IP routes under.
// VPP keeps a source for its own lifetime and allocates a new id on every
// fib_source_add, even for a name it holds (fib_source_allocate), so a writer
// looks the name up before it adds one: every Ze run against one VPP process
// shares the source.
const fibSourceName = "ze-fib-vpp"

// fibSourcePriority is the priority fibSourceName is registered with. VPP
// prefers the lower number, and between two sources of one priority the one
// registered first. SRv6 steering is built in at 0x10 and lcp-rt, the Linux
// routes typed by hand, is registered at 0x10 when VPP starts, so both stay
// ahead of fib-vpp's routes. Every other Linux route (lcp-rt-dynamic, 0x11) is
// behind them. It is not 0x0f, because an IP route would then hide the SRv6
// steering of its prefix and the traffic would lose its SRv6 header.
const fibSourcePriority = 0x10

// errFibSource marks a writer that could not find or register its FIB
// source: it could then mark no route as its own, so it installs none.
var errFibSource = errors.New("fib-vpp: VPP FIB source unavailable")

// ipRouteKey names one IP route: a prefix in a VPP IP table.
type ipRouteKey struct {
	table  uint32
	prefix netip.Prefix
}

// routeSource is the FIB source every fib-vpp IP route is installed under,
// and the record of the routes a previous writer left under it. Safe for
// concurrent use: mu guards the stale set and the failures.
type routeSource struct {
	ch            api.Channel
	id            uint8
	beginLongRead func(name string) func()
	// priority is the one VPP holds the source at. VPP never changes it, so a
	// source an older Ze registered keeps the older one until VPP restarts. Set
	// when the source is opened, then read only.
	priority uint8

	mu sync.Mutex
	// stale holds the routes the source carried when this writer opened, less
	// every one this run has since added or removed: what a previous writer
	// left behind. sweep removes them.
	stale map[ipRouteKey]struct{}
	// failures keeps each leftover VPP would not remove, and dumpErr why the
	// IP tables could not be read, for the doctor check.
	failures map[ipRouteKey]error
	dumpErr  error

	// sent is what VPP acknowledged of the IP routes and labeled pushes of this
	// run, and sentLabels of its label routes, which have no source in VPP. The
	// drift check compares them with what VPP lists.
	sent       sentRecord[ipRouteKey]
	sentLabels sentRecord[labelPosition]

	// stackLeftOut is true once the log said that a path was left out
	// (oneStackPerNextHop).
	stackLeftOut atomic.Bool
}

// openRouteSource finds fibSourceName among VPP's FIB sources, or registers
// it, and returns the source bound to ch. A source VPP holds is used with the
// priority it has: fib_source_add would make a second source of that name, and
// the routes under the first would be nobody's to sweep. An error wraps
// errFibSource.
func openRouteSource(ch api.Channel) (*routeSource, error) {
	source, found, err := findFibSource(ch, fibSourceName)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errFibSource, err)
	}
	if found {
		return &routeSource{ch: ch, id: source.ID, priority: source.Priority}, nil
	}
	id, err := addFibSource(ch)
	if err != nil {
		return nil, err
	}
	return &routeSource{ch: ch, id: id, priority: fibSourcePriority}, nil
}

// findFibSource looks the source called name up in fib_source_dump.
func findFibSource(ch api.Channel, name string) (source fib.FibSource, found bool, err error) {
	dump := ch.SendMultiRequest(&fib.FibSourceDump{})
	for {
		details := &fib.FibSourceDetails{}
		last, err := dump.ReceiveReply(details)
		if err != nil {
			return fib.FibSource{}, false, fmt.Errorf("fib_source_dump: %w", err)
		}
		if last {
			return source, found, nil
		}
		if details.Src.Name == name {
			source, found = details.Src, true
		}
	}
}

// fibSourcePriorities reads the priority of each source in fib_source_dump, by id.
func fibSourcePriorities(ch api.Channel) (map[uint8]uint8, error) {
	priorities := make(map[uint8]uint8)
	dump := ch.SendMultiRequest(&fib.FibSourceDump{})
	for {
		details := &fib.FibSourceDetails{}
		last, err := dump.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("fib_source_dump: %w", err)
		}
		if last {
			return priorities, nil
		}
		priorities[details.Src.ID] = details.Src.Priority
	}
}

// addFibSource registers fibSourceName with fib_source_add.
func addFibSource(ch api.Channel) (uint8, error) {
	req := &fib.FibSourceAdd{Src: fib.FibSource{Priority: fibSourcePriority, Name: fibSourceName}}
	reply := &fib.FibSourceAddReply{}
	if err := ch.SendRequest(req).ReceiveReply(reply); err != nil {
		return 0, fmt.Errorf("%w: fib_source_add: %w", errFibSource, err)
	}
	return reply.ID, nil
}

// sendRoute adds or removes the route key names under this source, with
// paths on an add. A success means this run now decides the route, so it is
// no longer a leftover; a failure leaves the stale set as it was. op names
// the caller in the error. Every IP route and labeled push goes through here, so
// this is where a second label stack for one next hop is left out.
func (s *routeSource) sendRoute(op string, isAdd bool, key ipRouteKey, paths []fib_types.FibPath) error {
	if len(paths) > 255 {
		return fmt.Errorf("%s: %d paths exceeds uint8 limit", op, len(paths))
	}
	given := len(paths)
	paths = oneStackPerNextHop(paths)
	if len(paths) < given {
		if s.stackLeftOut.CompareAndSwap(false, true) {
			logger().Info("fib-vpp: VPP pushes one label stack for each next hop, so a route with several stacks "+
				"through one next hop uses the first of them; this is logged once",
				"prefix", key.prefix, "table", key.table, "paths", given, "used", len(paths))
		}
	}
	req := &ip.IPRouteAddDelV2{
		IsAdd: isAdd,
		Route: ip.IPRouteV2{
			TableID: key.table,
			Prefix:  toVPPPrefix(key.prefix),
			NPaths:  uint8(len(paths)),
			Src:     s.id,
			Paths:   paths,
		},
	}
	s.sent.moving(key)
	reply := &ip.IPRouteAddDelV2Reply{}
	if err := s.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		err = mutationError(op, err)
		s.sent.failed(key, isAdd, err)
		return err
	}
	if isAdd {
		s.sent.added(key, paths)
	} else {
		s.sent.removed(key)
	}
	s.claim(key)
	return nil
}

// oneStackPerNextHop leaves each next hop of a labeled route once, and answers
// paths itself for a route with no label.
//
// VPP v26.06 keeps one label stack for each next hop of a route. Given the stacks
// 420 520 and 410 510 through one gateway, it pushed the first in one bucket and
// sent the flows of the other bucket out with no label at all (seen in
// TestVPPDriftDeployment, 2027-01-01). Those packets reach a router that does not
// know their destination, so one stack for all flows is the only safe answer. A
// second path with the same labels adds no next hop, so it goes too. The first
// primary path in the order given decides, so that the choice is stable. A backup
// through the gateway of its own primary protects nothing, so it goes as well.
func oneStackPerNextHop(paths []fib_types.FibPath) []fib_types.FibPath {
	labeled := slices.ContainsFunc(paths, func(path fib_types.FibPath) bool { return path.NLabels > 0 })
	if !labeled {
		return paths
	}
	kept := make([]fib_types.FibPath, 0, len(paths))
	for i := range paths {
		if decidingPath(paths, &paths[i]) == &paths[i] {
			kept = append(kept, paths[i])
		}
	}
	return kept
}

// decidingPath is the path Ze sends for the next hop of path: the first
// primary one to it, or the first one when all are backups. path MUST be one of
// paths.
func decidingPath(paths []fib_types.FibPath, path *fib_types.FibPath) *fib_types.FibPath {
	var first *fib_types.FibPath
	for i := range paths {
		if !sameNextHop(&paths[i], path) {
			continue
		}
		if paths[i].Preference == fibPathPreferencePrimary {
			return &paths[i]
		}
		if first == nil {
			first = &paths[i]
		}
	}
	return first
}

// sameNextHop reports whether VPP takes a and b for one next hop. It reads the
// table only on a path that names no interface.
func sameNextHop(a, b *fib_types.FibPath) bool {
	if a.SwIfIndex != b.SwIfIndex {
		return false
	}
	if a.SwIfIndex == noInterface {
		if a.TableID != b.TableID {
			return false
		}
	}
	if a.Proto != b.Proto {
		return false
	}
	return a.Nh == b.Nh
}

// leftover reports whether key is a route a previous run left in VPP, one the
// sweep could not remove included.
func (s *routeSource) leftover(key ipRouteKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, stale := s.stale[key]; stale {
		return true
	}
	_, failed := s.failures[key]
	return failed
}

// claim takes key out of the leftovers, because this run decides the route now,
// and reports whether a previous run had left it in VPP.
func (s *routeSource) claim(key ipRouteKey) bool {
	if s == nil {
		return false
	}
	s.sent.moving(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, stale := s.stale[key]
	_, failed := s.failures[key]
	delete(s.stale, key)
	delete(s.failures, key)
	return stale || failed
}

// purgeTable removes every leftover, sweep-failure and sent-route entry tracked
// for table.
func (s *routeSource) purgeTable(table uint32) {
	if s == nil {
		return
	}
	s.sent.forget(func(key ipRouteKey) bool { return key.table == table })
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.stale {
		if k.table == table {
			delete(s.stale, k)
		}
	}
	for k := range s.failures {
		if k.table == table {
			delete(s.failures, k)
		}
	}
}

// markStale records every IP route this source holds in VPP. The writer
// calls it when it opens, before it asks sysrib and the label sources for a
// replay: at that point no route under the source is this run's. When a
// table cannot be read nothing is marked and the cause is kept for the
// doctor check: a partial mark would let the sweep act on part of what a
// previous run left and report the rest as gone.
func (s *routeSource) markStale() {
	if s.beginLongRead != nil {
		end := s.beginLongRead("fib-vpp-mark-stale")
		defer end()
	}
	keys, err := s.dumpRoutes()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.dumpErr = err
		s.stale = nil
		logger().Error("fib-vpp: VPP's IP tables could not be read, so IP routes a previous run left in VPP "+
			"are not removed; run 'ze show doctor' for the fix", "error", err, "code", codeStaleRoute)
		return
	}
	s.dumpErr = nil
	s.stale = make(map[ipRouteKey]struct{}, len(keys))
	for _, k := range keys {
		s.stale[k] = struct{}{}
	}
	logger().Info("fib-vpp: IP routes left in VPP by a previous run", "count", len(s.stale))
}

// markStaleKeys seeds stale IP routes directly from the retired writer's
// in-memory ownership records on form (1) adoption without dumping VPP (D-7, C-5).
func (s *routeSource) markStaleKeys(keys []ipRouteKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dumpErr = nil
	s.stale = make(map[ipRouteKey]struct{}, len(keys))
	for _, k := range keys {
		s.stale[k] = struct{}{}
	}
	logger().Info("fib-vpp: IP routes retained from previous writer for adoption", "count", len(s.stale))
}

// dumpRoutes lists every route VPP forwards by this source, in every IPv4
// and IPv6 table it holds.
func (s *routeSource) dumpRoutes() ([]ipRouteKey, error) {
	var keys []ipRouteKey
	err := dumpSourceRoutes(s.ch, s.id, func(key ipRouteKey, _ *ip.IPRouteV2) {
		keys = append(keys, key)
	})
	if err != nil {
		return nil, err
	}
	return keys, nil
}

// dumpSourceRoutes calls each with every route of the source id, in every IPv4 and
// IPv6 table VPP holds. VPP leaves out a prefix that another source forwards, even
// when id has a route for it too. VPP sends the routes of that source only, so a
// large FIB costs Ze nothing. VPP itself still walks each table once.
func dumpSourceRoutes(ch api.Channel, id uint8, each func(key ipRouteKey, route *ip.IPRouteV2)) error {
	tables, err := listIPTables(ch)
	if err != nil {
		return err
	}
	for _, table := range tables {
		dump := ch.SendMultiRequest(&ip.IPRouteV2Dump{Src: id, Table: table})
		for {
			details := &ip.IPRouteV2Details{}
			last, err := dump.ReceiveReply(details)
			if err != nil {
				return fmt.Errorf("ip_route_v2_dump table %d: %w", table.TableID, err)
			}
			if last {
				break
			}
			prefix, err := fromVPPPrefix(details.Route.Prefix)
			if err != nil {
				return fmt.Errorf("ip_route_v2_dump table %d: %w", table.TableID, err)
			}
			each(ipRouteKey{table: details.Route.TableID, prefix: prefix}, &details.Route)
		}
	}
	return nil
}

// listIPTables lists VPP's IP tables, both families.
func listIPTables(ch api.Channel) ([]ip.IPTable, error) {
	dump := ch.SendMultiRequest(&ip.IPTableDump{})
	var tables []ip.IPTable
	for {
		details := &ip.IPTableDetails{}
		last, err := dump.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ip_table_dump: %w", err)
		}
		if last {
			return tables, nil
		}
		tables = append(tables, details.Table)
	}
}

// hasIPTable reports whether VPP holds an IP table with id in ip_table_dump.
func hasIPTable(ch api.Channel, id uint32) (bool, error) {
	tables, err := listIPTables(ch)
	if err != nil {
		return false, err
	}
	for i := range tables {
		if tables[i].TableID == id {
			return true, nil
		}
	}
	return false, nil
}

// sweepTables removes every leftover of the VPP tables that owned accepts and
// that no add or removal of this run claimed since markStale. The leftovers of
// the other tables stay marked for their own sweep. It first guards non-zero
// writer table IDs with a pre-sweep VPP ip_table_dump check, so a missing table
// never turns an ignored error into a mis-sweep or drops tracked stale state.
// The caller MUST hold the writer's lock and check that the writer is not
// retired, so the channel is still open.
func (s *routeSource) sweepTables(ipTableID uint32, owned func(vppTable uint32) bool) {
	if ipTableID != 0 && s.ch != nil {
		exists, err := hasIPTable(s.ch, ipTableID)
		if err != nil {
			logger().Error("fib-vpp: VPP IP table check failed before stale-route sweep; keeping tracked routes",
				"table", ipTableID, "error", err, "code", codeTableIDMissing)
			return
		}
		if !exists {
			logger().Error("fib-vpp: VPP IP table is missing before stale-route sweep; skipping sweep and keeping tracked routes",
				"table", ipTableID, "code", codeTableIDMissing)
			return
		}
	}
	s.mu.Lock()
	keys := make([]ipRouteKey, 0, len(s.stale))
	for k := range s.stale {
		if owned(k.table) {
			keys = append(keys, k)
		}
	}
	s.mu.Unlock()
	removed := 0
	for i, k := range keys {
		err := s.sendRoute("ip_route_add_del_v2 stale del", false, k, nil)
		if errors.Is(err, errConnectionLost) {
			for _, unsent := range keys[i:] {
				s.keepFailure(unsent, err)
			}
			logger().Error("fib-vpp: the connection to VPP is gone, so IP routes a previous run left in VPP were "+
				"not removed; run 'ze show doctor' for the fix", "count", len(keys)-i, "code", codeStaleRoute)
			break
		}
		if err != nil {
			if isNoSuchFIB(err) {
				s.claim(k)
				if k.table != ipTableID {
					s.purgeTable(k.table)
				}
				removed++
				continue
			}
			s.recordFailure(k, err)
			continue
		}
		removed++
	}
	// One that VPP did not remove is a failure from now on, not a leftover.
	s.mu.Lock()
	for _, k := range keys {
		delete(s.stale, k)
	}
	s.mu.Unlock()
	logger().Info("fib-vpp: IP routes left by a previous run removed", "count", removed)
}

// sweepInstanceRoutes removes the IP routes and labeled pushes a previous
// writer left under the FIB source that this run has not re-installed, in the
// route tables that owned accepts: those of one network instance. A leftover in
// a VPP table that holds no route table of this run, such as a former
// `fib vpp table-id`, is asked for by the number of its VPP table. A retired
// writer's channel is closed, so it sweeps nothing. Safe for
// concurrent use: it takes f.mu, which orders the sweep against processEvent.
func (f *fibVPP) sweepInstanceRoutes(owned func(routeTable uint32) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired {
		return
	}
	if f.routes == nil {
		return
	}
	f.routes.sweepTables(f.ipTableID, func(vppTable uint32) bool {
		return owned(routeTableOf(vppTable, f.srv6TableID))
	})
}

// recordFailure logs a leftover that could not be removed, and keeps it for the
// doctor check.
func (s *routeSource) recordFailure(k ipRouteKey, err error) {
	logger().Error("fib-vpp: an IP route a previous run left in VPP could not be removed and still "+
		"forwards; run 'ze show doctor' for the fix", "prefix", k.prefix, "table", k.table,
		"error", err, "code", codeStaleRoute)
	s.keepFailure(k, err)
}

// keepFailure keeps a leftover that could not be removed for the doctor check.
func (s *routeSource) keepFailure(k ipRouteKey, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures == nil {
		s.failures = make(map[ipRouteKey]error)
	}
	s.failures[k] = err
}

// staleFailures lists, sorted by table then prefix, the leftovers VPP would
// not remove with the error for each, and why the tables could not be read.
func (s *routeSource) staleFailures() (keys []ipRouteKey, errs map[ipRouteKey]error, dumpErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys = make([]ipRouteKey, 0, len(s.failures))
	errs = make(map[ipRouteKey]error, len(s.failures))
	for k, err := range s.failures {
		keys = append(keys, k)
		errs[k] = err
	}
	slices.SortFunc(keys, func(a, b ipRouteKey) int {
		if a.table != b.table {
			if a.table < b.table {
				return -1
			}
			return 1
		}
		return a.prefix.Compare(b.prefix)
	})
	return keys, errs, s.dumpErr
}

// fromVPPPrefix converts a prefix VPP reported into its masked netip form.
// VPP is an open API boundary, so an unknown family is refused, never read as
// IPv4.
func fromVPPPrefix(p ip_types.Prefix) (netip.Prefix, error) {
	var address netip.Addr
	switch p.Address.Af {
	case ip_types.ADDRESS_IP4:
		address = netip.AddrFrom4(p.Address.Un.GetIP4())
	case ip_types.ADDRESS_IP6:
		address = netip.AddrFrom16(p.Address.Un.GetIP6())
	default:
		// Address family is supplied by the VPP API, not a closed Ze enum.
		return netip.Prefix{}, fmt.Errorf("unknown VPP address family %d", p.Address.Af)
	}
	prefix := netip.PrefixFrom(address, int(p.Len))
	if !prefix.IsValid() {
		return netip.Prefix{}, fmt.Errorf("invalid VPP prefix %s/%d", address, p.Len)
	}
	return prefix.Masked(), nil
}
