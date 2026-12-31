// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- which VPP table holds a route table
// Related: fibvpp.go -- processEvent, which maps each change once with vppChangeOf
// Related: srv6_state.go -- the ownership records that name a route table
// Related: doctor_srv6.go -- reports the steering that stays in a former main table

package fibvpp

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// mainRouteTable is the number the system RIB gives the main route table. It
// is not a VPP table: `fib vpp table-id` names the VPP table that holds it.
const mainRouteTable = networkinstance.DefaultTableID

// vppChange is one best-change entry as this writer applies it. Every table
// number in the entry is a VPP table: TableID holds the route, and
// NextHopTableID, of the entry, of each ECMP member, and of each backup path,
// is the table a gateway is looked up in. Zero is VPP table 0 and stands for
// nothing else.
type vppChange struct {
	incomingChange
	// routeTable is the table the system RIB holds the route in: mainRouteTable
	// or the table of a network instance.
	routeTable uint32
}

// key names the route the change is about in VPP.
func (c *vppChange) key() srv6RouteKey {
	return srv6RouteKey{prefix: c.Prefix.Masked(), table: c.TableID}
}

// vppChangeOf maps the table numbers of change to VPP tables. processEvent
// calls it once for each change, so nothing after it sees a route table where
// a VPP table belongs. The answer is a copy: other subscribers read the same
// batch. A withdrawal sends no path, so its next-hop tables are not read. A
// change that names no route table is refused, a withdrawal included: this
// writer guesses no table and searches for none. A discard loses its label stack,
// its SID, its path MTU, and its backup paths here: BGP keeps them on a route it
// honors BLACKHOLE for, and a push, a steering, or a backup would forward the
// traffic the route must drop.
func (f *fibVPP) vppChangeOf(change *incomingChange) (vppChange, error) {
	c := vppChange{incomingChange: *change, routeTable: change.TableID}
	var err error
	if c.TableID, err = vppTableOf(c.routeTable, f.srv6TableID); err != nil {
		return vppChange{}, err
	}
	if c.Action.Verb() == routeaction.VerbRemove {
		return c, nil
	}
	if c.RouteType.Discards() {
		c.Labels, c.SRv6SID, c.PathMTU, c.Backup = nil, netip.Addr{}, 0, nil
	}
	if c.NextHopTableID, err = f.lookupTableOf(change.NextHopTableID, c.TableID); err != nil {
		return vppChange{}, err
	}
	if len(c.ECMPPaths) > 0 {
		if c.ECMPPaths, err = f.mapPathTables(c.ECMPPaths, c.TableID); err != nil {
			return vppChange{}, err
		}
	}
	if len(c.Backup) > 0 {
		if c.Backup, err = f.mapPathTables(c.Backup, c.TableID); err != nil {
			return vppChange{}, err
		}
	}
	return c, nil
}

func (f *fibVPP) mapPathTables(paths []sysribevents.ECMPPath, own uint32) ([]sysribevents.ECMPPath, error) {
	cloned := slices.Clone(paths)
	for i := range cloned {
		var err error
		if cloned[i].NextHopTableID, err = f.lookupTableOf(cloned[i].NextHopTableID, own); err != nil {
			return nil, err
		}
	}
	return cloned, nil
}

// lookupTableOf answers the VPP table a gateway is looked up in: the one of
// nextHopTable when the entry names it, else own, the VPP table of the route.
// Zero is the documented absence of NextHopTableID, the route's own table. It
// says nothing about the table the route is in.
func (f *fibVPP) lookupTableOf(nextHopTable, own uint32) (uint32, error) {
	if nextHopTable == 0 {
		return own, nil
	}
	table, err := vppTableOf(nextHopTable, f.srv6TableID)
	if err != nil {
		return 0, fmt.Errorf("next-hop table: %w", err)
	}
	return table, nil
}

// vppTableOf answers the VPP table that holds the routes of routeTable. The
// main table is in mainTable, the VPP table `fib vpp table-id` names, and an
// instance table is in the VPP table of its own number. No route is in any
// other table, so any other number is refused.
func vppTableOf(routeTable, mainTable uint32) (uint32, error) {
	if err := networkinstance.ValidateRouteTable(routeTable); err != nil {
		return 0, err
	}
	if routeTable == mainRouteTable {
		return mainTable, nil
	}
	return routeTable, nil
}

// routeTableKey names a route as the system RIB does. Its table is a route
// table, unlike the VPP table of every srv6RouteKey.
type routeTableKey srv6RouteKey

// tableRefusal records why vppChangeOf refused one route.
type tableRefusal struct {
	protocol string
	err      error
}

// routeTableOf is the reverse of vppTableOf for a table this writer programs.
// It has one answer because refuseInstanceTable keeps mainTable out of the
// instance range.
func routeTableOf(vppTable, mainTable uint32) uint32 {
	if vppTable == mainTable {
		return mainRouteTable
	}
	return vppTable
}

// recordedRouteTable reads the route table of an ownership record. It is the one
// place where a missing route table is the main table, and it reads no message:
// an older Ze, which had SRv6 routes in the main table alone, wrote the record
// without one.
func recordedRouteTable(table uint32) uint32 {
	if table == 0 {
		return mainRouteTable
	}
	return table
}

// refuseInstanceTable refuses a `fib vpp table-id` inside the range of network
// instance tables. An instance table is in the VPP table of its own number, so
// main routes there would mix with the routes of that instance.
func refuseInstanceTable(id uint32) error {
	if !iprule.VRFTables.Contains(id) {
		return nil
	}
	var problem, fix textbuf.Buffer
	problem.Str("fib vpp table-id ").Uint32(id).Str(" is inside ").Uint32(iprule.VRFTables.First).Str("..").
		Uint32(iprule.VRFTables.Last).Str(", the range of network instance tables")
	fix.Str("choose a table below ").Uint32(iprule.VRFTables.First).Str(" or above ").Uint32(iprule.VRFTables.Last)
	return opererr.New(problem.String(),
		"Ze keeps the routes of a network instance in the VPP table of the instance's number, so routes of the "+
			"main table there would mix with them", fix.String())
}

// removeFormerMain removes the steering and the kept fallback the main table's
// route to prefix has in another VPP table than the current one. An earlier
// writer left them there under another `fib vpp table-id`. The caller MUST
// have applied the main table's change for prefix first, so an announced
// prefix forwards from the new table before the old one is emptied. A record
// decides by the route table it names, never by its VPP table: that number can
// belong to a network instance today. Caller MUST hold f.mu.
func (f *fibVPP) removeFormerMain(prefix netip.Prefix) {
	backend, ok := f.srv6Backend.(*govppSRv6Backend)
	if !ok {
		return
	}
	prefix = prefix.Masked()
	if !backend.formerMain[prefix] {
		return
	}
	for _, key := range backend.formerMainKeys(prefix) {
		// A refusal this clean-up did not record is the one of the instance
		// route that uses this VPP table now, and it stays.
		old, refused := f.srv6Refusals[key]
		foreign := refused && !old.former
		if err := f.removeFormerMainRoute(backend, key); err != nil {
			if backend.formerMainIsGone(key) {
				// The route went and a later step failed, which the restore after
				// the error then finished: VPP forwards nothing for key.
				logger().Info("fib-vpp: the main table's old route is gone from its former VPP table after an error",
					"prefix", key.prefix, "table", key.table, "error", err)
				if !foreign {
					delete(f.srv6Refusals, key)
				}
				continue
			}
			if !foreign {
				f.storeSRv6RefusalLocked(key, srv6Refusal{err: err, former: true})
			}
			logger().Error("fib-vpp: the main table's old route could not be removed from its former VPP table",
				"prefix", key.prefix, "table", key.table, "error", err, "code", codeSRv6Refused)
			return
		}
		if !foreign {
			delete(f.srv6Refusals, key)
		}
	}
	delete(backend.formerMain, prefix)
}

// removeFormerMainRoute removes what the main table owns at key: the ordinary
// route first, so it cannot forward again once the steering above it goes.
// Caller MUST hold f.mu.
func (f *fibVPP) removeFormerMainRoute(backend *govppSRv6Backend, key srv6RouteKey) error {
	defer f.syncSRv6Route(key)
	if backend.fallbackIsMains(key) {
		if err := f.removeSRv6Fallback(key); err != nil {
			return err
		}
	}
	if !backend.steeringIsMains(key) {
		return nil
	}
	return backend.delSRv6Steer(key.prefix, key.table)
}

// markFormerMain lists the prefixes whose main-table route has a record in
// another VPP table than the current one. Only a restore can find one: this
// writer records every route of the main table in the current table.
func (b *govppSRv6Backend) markFormerMain() {
	b.formerMain = make(map[netip.Prefix]bool)
	for key := range b.routes {
		if key.table != b.tableID && b.steeringIsMains(key) {
			b.formerMain[key.prefix] = true
		}
	}
	for key := range b.fallbacks {
		if key.table != b.tableID && b.fallbackIsMains(key) {
			b.formerMain[key.prefix] = true
		}
	}
}

// formerMainKeys lists the VPP tables other than the current one where the
// main table still owns steering or a fallback for prefix.
func (b *govppSRv6Backend) formerMainKeys(prefix netip.Prefix) []srv6RouteKey {
	var keys []srv6RouteKey
	for key := range b.routes {
		if key.prefix == prefix && key.table != b.tableID && b.steeringIsMains(key) {
			keys = append(keys, key)
		}
	}
	for key := range b.fallbacks {
		if key.prefix != prefix {
			continue
		}
		if key.table == b.tableID {
			continue
		}
		if !b.fallbackIsMains(key) {
			continue
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// finishReplayWindow notes that every network instance was swept, so the sources
// had their time to announce their routes again. Steering still in a former main
// table is then no longer waiting for its prefix to be announced
// (formerSteeringLocked). It restores the ownership records when no route
// arrived to do it, or such steering would stay unknown.
// Safe for concurrent use: it takes f.mu.
func (f *fibVPP) finishReplayWindow() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired {
		return
	}
	f.replayOver = true
	err := f.restoreSRv6()
	if isSRv6StoreUnavailable(err) {
		err = nil // no store holds no record of a former table
	}
	f.srv6RestoreErr = err
	if err == nil {
		return
	}
	logger().Error("fib-vpp: SRv6 ownership reconciliation failed; preserving forwarding; run 'ze show doctor' for the fix",
		"error", err, "code", codeSRv6Refused)
}

// formerSteeringLocked lists, by table then prefix, the steering in a former
// main table that the replay did not move and that no refusal explains. A
// refusal of the same prefix in the current table means the prefix was
// announced again, and its finding names the fix. It lists nothing before the
// replay window is over, because the replay can still move each one. Caller
// MUST hold f.mu.
func (f *fibVPP) formerSteeringLocked() []srv6RouteKey {
	// refuse-by-default: guards srv6DoctorFindings -- the replay may still announce each prefix
	if !f.replayOver {
		return nil
	}
	backend, ok := f.srv6Backend.(*govppSRv6Backend)
	// refuse-by-default: guards srv6DoctorFindings -- a writer with no durable records restored no former table
	if !ok {
		return nil
	}
	// refuse-by-default: guards srv6DoctorFindings -- the failed restore is a finding of its own
	if !backend.ready {
		return nil
	}
	keys := slices.DeleteFunc(backend.formerMainSteering(), func(key srv6RouteKey) bool {
		if _, refused := f.srv6Refusals[key]; refused {
			return true
		}
		_, refused := f.srv6Refusals[srv6RouteKey{prefix: key.prefix, table: backend.tableID}]
		return refused
	})
	slices.SortFunc(keys, compareRouteKeys)
	return keys
}

// compareRouteKeys orders routes by VPP table, then by prefix.
func compareRouteKeys(a, b srv6RouteKey) int {
	if c := cmp.Compare(a.table, b.table); c != 0 {
		return c
	}
	return a.prefix.Compare(b.prefix)
}

// formerMainIsGone reports whether reconciled records show nothing of the main
// table at key. Records that could not be reconciled prove nothing.
func (b *govppSRv6Backend) formerMainIsGone(key srv6RouteKey) bool {
	if !b.ready {
		return false
	}
	return !b.steeringIsMains(key) && !b.fallbackIsMains(key)
}

// formerMainSteering lists the steering the main table still owns in a VPP table
// other than the current one. The caller MUST hold the lock of the writer that
// owns b, and b MUST be restored.
func (b *govppSRv6Backend) formerMainSteering() []srv6RouteKey {
	var keys []srv6RouteKey
	for key := range b.routes {
		if key.table != b.tableID && b.steeringIsMains(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// steeringIsMains reports whether the main table owns the steering at key.
func (b *govppSRv6Backend) steeringIsMains(key srv6RouteKey) bool {
	route := b.routes[key]
	return route != nil && recordedRouteTable(route.RouteTable) == mainRouteTable
}

// fallbackIsMains reports whether the main table owns the fallback at key.
func (b *govppSRv6Backend) fallbackIsMains(key srv6RouteKey) bool {
	fallback := b.fallbacks[key]
	return fallback != nil && recordedRouteTable(fallback.RouteTable) == mainRouteTable
}
