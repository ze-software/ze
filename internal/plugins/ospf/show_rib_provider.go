// Design: docs/architecture/ospf/ospf-13-cli-diag-interop.md -- OSPF answers show rib ospf as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib ospf to
// Related: register.go -- registerOSPF registers the provider; commandDecls declares the hidden command
// Related: cmd_pipes.go -- executeOSPFCommand dispatches the hidden command here
// Related: spf/route.go -- RouteEntry, the computed routes the rows are built from

package ospf

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdShowRIBProvider is the hidden command a `show rib` line selecting the
// protocol ospf is forwarded to (`show rib ospf`, `show rib | limit protocol
// ospf`). Its YANG node carries ze:hidden, so no operator types or completes
// it, and the dispatcher refuses it typed with the canonical line as its fix.
const cmdShowRIBProvider = "show ospf rib"

// ribProviderCommand is the command OSPF answers for as a protocol provider;
// its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// ribViewFastReroute is the one view OSPF adds to show rib: it extends every
// row with the backup SPF computed for its primary next hop.
const ribViewFastReroute = "fast-reroute"

// OSPF versions, as attributes.version writes them.
const (
	ribVersionOSPFv2 uint8 = 2
	ribVersionOSPFv3 uint8 = 3
)

// ribProvider is the ospf provider of show rib: keyed by the name OSPF
// registered with the redistribution protocol registry, answering through
// cmdShowRIBProvider, for every family an OSPF engine computes routes for,
// with the fast-reroute view. It adds no `| limit` key: show rib's shared keys
// answer every question an OSPF route is asked.
func ribProvider() command.ProtocolProvider {
	families := ribProviderFamilies()
	names := make([]string, 0, len(families))
	for _, fam := range families {
		names = append(names, fam.String())
	}
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      redistevents.ProtocolName(ospfspf.ProtocolID()),
		HiddenCommand: cmdShowRIBProvider,
		Families:      names,
		Views: []command.PipeFilter{{
			Name:        ribViewFastReroute,
			Description: "Show each OSPF primary next hop with the LFA or TI-LFA backup SPF computed for it (RFC 5286)",
			Argument:    command.ArgNone,
		}},
	}
}

// ribProviderFamilies answers, in AFI then SAFI order, each family an OSPF
// engine installs routes into: IPv4 unicast for OSPFv2, and the family of
// every RFC 5838 address family OSPFv3 runs (addressFamily.family), so a row
// carries no family `| limit family` cannot select.
func ribProviderFamilies() []family.Family {
	families := []family.Family{family.IPv4Unicast}
	for _, af := range afRangeOrder {
		if !slices.Contains(families, af.family()) {
			families = append(families, af.family())
		}
	}
	slices.SortFunc(families, compareFamily)
	return families
}

// compareFamily orders families by AFI, then SAFI.
func compareFamily(a, b family.Family) int {
	if c := cmp.Compare(a.AFI, b.AFI); c != 0 {
		return c
	}
	return cmp.Compare(a.SAFI, b.SAFI)
}

// ribRow is one row of `show rib ospf`: one equal-cost next hop of one
// computed OSPF route, with show rib's core keys and the OSPF fields under
// attributes.
type ribRow = ribrows.Row[ribRowAttributes]

// ribRowAttributes holds the OSPF fields of a route and of its next hop. The
// backup fields are written under `| fast-reroute` only.
type ribRowAttributes struct {
	Area   string `json:"area"`
	Origin string `json:"origin"`
	// Version is 2 for an OSPFv2 route and 3 for an OSPFv3 one, which
	// tells an OSPFv2 IPv4 route from an RFC 5838 IPv4-over-OSPFv3 one.
	Version uint8 `json:"version"`
	// InstanceID is the instance that computed the route: the RFC 6549
	// Instance ID of an OSPFv2 engine, the RFC 5838 one of an OSPFv3 engine.
	InstanceID uint8 `json:"instance-id"`
	// Tag is an external route's tag from its LSA, absent on a route that
	// carries none.
	Tag *uint32 `json:"tag,omitempty"`
	// TableID is the routing table number of a named network instance
	// (1000..1999), omitted on default-instance rows.
	TableID *uint32 `json:"table-id,omitempty"`
	// Protected is present under `| fast-reroute` only: whether SPF computed
	// a backup for this primary next hop.
	Protected    *bool    `json:"protected,omitempty"`
	Backup       string   `json:"backup,omitempty"`
	BackupClass  string   `json:"backup-class,omitempty"`
	RepairLabels []uint32 `json:"repair-labels,omitempty"`
}

// ribRouteSource is the routes one OSPF engine computed, with the identity
// each of its rows carries.
type ribRouteSource struct {
	networkInstance string
	table           uint32
	family          family.Family
	version         uint8
	instanceID      uint8
	routes          []ospfspf.RouteEntry
}

// ribProviderQuery is a forwarded show rib line: show rib's own operations,
// and whether it names OSPF's fast-reroute view.
type ribProviderQuery struct {
	rows        ribrows.Query
	fastReroute bool
}

// showRIBProvider answers the hidden command across all configured instances
// (bare `show rib ospf`) or strictly for one named or default network instance
// (`show network instance <name> rib ospf`). Querying a named instance with no
// OSPF block configured is refused rather than answered with default data.
func (rt *ospfRuntime) showRIBProvider(instance sdk.CommandInstance, pipes []sdk.PipeOperation) (string, any, error) {
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	if isNamedInstance(instance) {
		v := rt.instance(instance.Name)
		if v == nil {
			return rpc.StatusError, "", unconfiguredOSPFInstanceError(instance.Name)
		}
		return rpc.StatusDone, ribProviderAnswer(ribRouteSourcesForScope(v.name, v.table, v.base, v.instances, v.v6set), &query), nil
	}
	if instance.Name == ni.DefaultName {
		v := rt.instance(ni.DefaultName)
		if v == nil {
			return rpc.StatusError, "", unconfiguredDefaultOSPFInstanceError()
		}
		return rpc.StatusDone, ribProviderAnswer(ribRouteSourcesForScope("", ni.DefaultTableID, v.base, v.instances, v.v6set), &query), nil
	}
	var sources []ribRouteSource
	for _, v := range rt.allInstances() {
		sources = append(sources, ribRouteSourcesForScope(v.name, v.table, v.base, v.instances, v.v6set)...)
	}
	return rpc.StatusDone, ribProviderAnswer(sources, &query), nil
}

// showRIBProvider answers the hidden command for one instance's engines: the
// routes every OSPFv2 and OSPFv3 engine computed, as the show rib routes
// envelope, narrowed by the forwarded operations.
func showRIBProvider(e *engine, inst *instanceManager, v6 *v6EngineSet, pipes []sdk.PipeOperation) (string, any, error) {
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	var (
		netInst string
		table   = ni.DefaultTableID
	)
	if e != nil {
		netInst = e.networkInstance
		table = e.routingTable()
	}
	return rpc.StatusDone, ribProviderAnswer(ribRouteSourcesForScope(netInst, table, e, inst, v6), &query), nil
}

// parseRIBProviderQuery reads the operations the dispatcher forwarded: the
// fast-reroute view here, every other one through show rib's own query, which
// refuses an operation, key or value it cannot read rather than read it as no
// narrowing.
func parseRIBProviderQuery(pipes []sdk.PipeOperation) (ribProviderQuery, error) {
	var query ribProviderQuery
	for _, op := range pipes {
		if strings.EqualFold(op.Name, ribViewFastReroute) {
			if len(op.Args) > 0 {
				// A guard: the view is declared with no argument, and the
				// dispatcher refuses a word typed after it before any
				// provider reads the line.
				return ribProviderQuery{}, opererr.New("| fast-reroute takes no argument",
					"The view extends every OSPF row with its backup, so a word after it has nothing to name; "+
						"the dispatcher refuses it, so this line skipped the dispatcher",
					"ze show rib ospf | fast-reroute")
			}
			query.fastReroute = true
			continue
		}
		if err := query.rows.Add(op.Name, op.Args); err != nil {
			return ribProviderQuery{}, err
		}
	}
	return query, nil
}

// ribRouteSourcesForScope answers the routes of every running OSPF engine in
// one network instance (default or named), carrying its instance name and
// routing table ID onto each source.
func ribRouteSourcesForScope(instance string, table uint32, e *engine, inst *instanceManager, v6 *v6EngineSet) []ribRouteSource {
	var sources []ribRouteSource
	if inst != nil {
		for _, id := range inst.sortedIDs() {
			if eng, ok := inst.engineFor(id); ok {
				sources = append(sources, ribRouteSource{
					networkInstance: instance, table: table,
					family: family.IPv4Unicast, version: ribVersionOSPFv2, instanceID: id, routes: eng.ribRoutes(),
				})
			}
		}
	} else if e != nil {
		// Without a multi-instance manager the base engine is the one
		// OSPFv2 instance, Instance ID 0 (RFC 6549 Section 2).
		sources = append(sources, ribRouteSource{
			networkInstance: instance, table: table,
			family: family.IPv4Unicast, version: ribVersionOSPFv2, routes: e.ribRoutes(),
		})
	}
	if v6 == nil {
		return sources
	}
	for _, af := range v6.runningAFs() {
		if v3, ok := v6.instanceFor(af); ok {
			sources = append(sources, ribRouteSource{
				networkInstance: instance, table: table,
				family: af.family(), version: ribVersionOSPFv3, instanceID: v3.instanceID, routes: v3.eng.ribRoutes(),
			})
		}
	}
	return sources
}

// ribRoutes answers the route set the engine's last SPF run installed, or
// none before the engine has an SPF computer.
func (e *engine) ribRoutes() []ospfspf.RouteEntry {
	if e.spf == nil {
		return nil
	}
	return e.spf.Routes()
}

// ribProviderAnswer builds the answer from the sources' routes, ordered by
// family, then prefix, so each prefix's rows are contiguous as the shared
// views require; one engine's routes keep their engine order within a prefix.
func ribProviderAnswer(sources []ribRouteSource, query *ribProviderQuery) any {
	protocol := redistevents.ProtocolName(ospfspf.ProtocolID())
	var rows []ribRow
	for i := range sources {
		rows = appendRIBRows(rows, protocol, &sources[i], query)
	}
	slices.SortStableFunc(rows, func(a, b ribRow) int {
		if c := compareFamily(a.Family, b.Family); c != 0 {
			return c
		}
		if c := a.Prefix.Addr().Compare(b.Prefix.Addr()); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Prefix.Bits(), b.Prefix.Bits()); c != 0 {
			return c
		}
		return cmp.Compare(a.TableID, b.TableID)
	})
	return ribrows.Answer(rows, &query.rows)
}

// appendRIBRows appends one row per primary next hop of each route of source
// the query keeps. A route with no next hop still gets one row, with no next
// hop, so no computed route is dropped from the answer.
//
// Every row is selected: SPF keeps one route per prefix and merges the next
// hops of equal-preference candidates into it (spf.selectBestRoutes), so
// every row is a path OSPF chose. Its distance is null, because the Loc-RIB
// ranks an OSPF path at the distance configured for the protocol, never at
// one OSPF gives it. Its table is "default" for the default instance and the
// instance name (with attributes.table-id) for a named network instance. No
// row is hidden: OSPF hides no route it computed, and the Loc-RIB import
// gate's verdict is bare show rib's answer.
func appendRIBRows(rows []ribRow, protocol string, source *ribRouteSource, query *ribProviderQuery) []ribRow {
	named := isNamedInstanceName(source.networkInstance)
	tableName := ribrows.Text(routingtable.MainTableName)
	var attrTableID *uint32
	var rowTableID uint32
	if named {
		tableName = ribrows.Text(source.networkInstance)
		tid := source.table
		attrTableID = &tid
		rowTableID = tid
	}
	for i := range source.routes {
		route := &source.routes[i]
		row := ribRow{
			Prefix:    route.Prefix,
			Family:    source.family,
			Protocol:  protocol,
			Selected:  true,
			Metric:    route.Metric,
			Table:     tableName,
			TableID:   rowTableID,
			RouteType: ribrows.Text(ribRouteTypeName(route)),
			Attributes: ribRowAttributes{
				Area:       route.AreaID.String(),
				Origin:     route.Origin.String(),
				Version:    source.version,
				InstanceID: source.instanceID,
				TableID:    attrTableID,
			},
		}
		if route.HasTag {
			tag := route.Tag
			row.Attributes.Tag = &tag
		}
		if len(route.NextHops) >= 2 {
			row.ECMPPaths = ribrows.MemberCount(len(route.NextHops))
		}
		if len(route.NextHops) == 0 {
			if query.rows.Keeps(&row.Core) {
				rows = append(rows, row)
			}
			continue
		}
		for hop := range route.NextHops {
			hopRow := row
			hopRow.NextHop = ribrows.Address(route.NextHops[hop].Addr)
			hopRow.Interface = ribrows.Text(route.NextHops[hop].Interface)
			if query.fastReroute {
				addRIBBackup(&hopRow.Attributes, route, hop)
			}
			if query.rows.Keeps(&hopRow.Core) {
				rows = append(rows, hopRow)
			}
		}
	}
	return rows
}

// addRIBBackup writes the backup SPF computed for the route's primary next hop
// hop: protected false, and no backup field, for a primary SPF found no
// loop-free alternate and no TI-LFA repair for (RFC 5286 coverage is
// topology dependent). It reports what SPF computed, never whether a backup
// is installed.
func addRIBBackup(attributes *ribRowAttributes, route *ospfspf.RouteEntry, hop int) {
	protected := hop < len(route.Backups) && route.Backups[hop].Valid()
	attributes.Protected = &protected
	if !protected {
		return
	}
	backup := route.Backups[hop]
	attributes.Backup = backup.NextHop.String()
	attributes.BackupClass = backup.Class()
	attributes.RepairLabels = backup.RepairLabels
}

// ribRouteTypeName names the route's OSPF path type as the rib import filter
// and bare show rib name it (policy.RouteTypeName over the type the installer
// writes onto the route's Loc-RIB path), so both answers agree.
func ribRouteTypeName(route *ospfspf.RouteEntry) string {
	name, ok := policy.RouteTypeName(route.RIBRouteType())
	if !ok {
		panic("BUG: ospf: an SPF route type the rib import filter vocabulary does not name")
	}
	return name
}
