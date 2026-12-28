// Design: docs/architecture/static-routes.md -- static answers show rib static as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib static to
// Related: register.go -- init registers the provider; commandDecls declares the hidden command
// Related: inject.go -- routeManager, the programmed and skipped routes the rows are built from

package static

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	staticevents "github.com/ze-software/ze/internal/plugins/static/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdShowRIBProvider is the hidden command a `show rib` line selecting the
// protocol static is forwarded to (`show rib static`, `show rib | limit
// protocol static`). Its YANG node carries ze:hidden, so no operator types or
// completes it, and the dispatcher refuses it typed with the canonical line as
// its fix.
const cmdShowRIBProvider = "show static rib"

// ribProviderCommand is the command static answers for as a protocol
// provider; its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// viewSkipped is the static provider's own view: the routes the plugin could
// not program, each with the reason. Only static knows a skip, so the view
// joins show rib's on a line that selects static and no other.
const viewSkipped = "skipped"

// ribProvider is the static provider of show rib: keyed by the name static
// registered with the redistribution protocol registry, answering through
// cmdShowRIBProvider, for the two families a static route is configured in.
// It adds the `| skipped` view and no `| limit` key: show rib's shared keys,
// `table` included, answer every other question a static route is asked.
func ribProvider() command.ProtocolProvider {
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      redistevents.ProtocolName(staticevents.ProtocolID),
		HiddenCommand: cmdShowRIBProvider,
		Views: []command.PipeFilter{{
			Name:        viewSkipped,
			Description: "Show the static routes the plugin could not program, each with the reason",
			Argument:    command.ArgNone,
		}},
		Families: []string{family.IPv4Unicast.String(), family.IPv6Unicast.String()},
	}
}

// ribRow is one row of `show rib static`: one next hop of one configured
// static route, or the one row of a route that names no next hop, with show
// rib's core keys and the static fields under attributes.
type ribRow = ribrows.Row[ribRowAttributes]

// ribRowAttributes holds the static fields of a route and of the row's own
// next hop. A member field (weight, bfd-profile, active) is absent on the row
// of a route that names no next hop; tag is absent on a route with no tag
// leaf, whose 0 would read as a real tag.
type ribRowAttributes struct {
	ForwardingAction string  `json:"forwarding-action"`
	Weight           *uint16 `json:"weight,omitempty"`
	BFDProfile       string  `json:"bfd-profile,omitempty"`
	Active           *bool   `json:"active,omitempty"`
	Tag              *uint32 `json:"tag,omitempty"`
	Description      string  `json:"description,omitempty"`
	// TableID is the kernel table of a route of a routing table or of a
	// network instance; a main-table route names none.
	TableID    *uint32 `json:"table-id,omitempty"`
	NextTable  string  `json:"next-table,omitempty"`
	SkipReason string  `json:"skip-reason,omitempty"`
	// skipped marks the row of a route the plugin could not program, the
	// rows `| skipped` keeps. It is not written: skip-reason says it.
	skipped bool
}

// answerShowRIB answers the hidden command: every static route as the show rib
// routes envelope, narrowed by the forwarded operations. A line that names a
// network instance gets the routes of that instance's table alone, and the
// counters read those alone.
func (rm *routeManager) answerShowRIB(instance sdk.CommandInstance, pipes []sdk.PipeOperation) (string, any, error) {
	query, skipped, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	rows := rm.ribRows(&query)
	rows = slices.DeleteFunc(rows, func(row ribRow) bool { return !answersFor(instance, &row) })
	if skipped {
		return rpc.StatusDone, ribrows.AnswerKeeping(rows, &query, rowSkipped), nil
	}
	return rpc.StatusDone, ribrows.Answer(rows, &query), nil
}

// rowSkipped keeps the rows of a route the plugin could not program.
func rowSkipped(row *ribRow) bool {
	return row.Attributes.skipped
}

// parseRIBProviderQuery reads the operations the dispatcher forwarded: the
// static `| skipped` view, which the provider answers itself, and every other
// operation through show rib's own query, which refuses an operation, key or
// value it cannot read rather than read it as no narrowing.
func parseRIBProviderQuery(pipes []sdk.PipeOperation) (ribrows.Query, bool, error) {
	var query ribrows.Query
	skipped := false
	for _, op := range pipes {
		if strings.EqualFold(op.Name, viewSkipped) {
			skipped = true
			continue
		}
		if err := query.Add(op.Name, op.Args); err != nil {
			return ribrows.Query{}, false, err
		}
	}
	return query, skipped, nil
}

// ribRows builds the rows of every programmed and skipped route the query
// keeps, the IPv4 routes first, each family in prefix order, a prefix's
// main-table route before those of the other tables, so a prefix's rows are
// contiguous.
func (rm *routeManager) ribRows(query *ribrows.Query) []ribRow {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	routes := make([]ribRoute, 0, len(rm.routes)+len(rm.skipped))
	for key, rs := range rm.routes {
		entry := ribRoute{route: &rs.route, members: rs.nhStates, programmed: rs.programmed}
		// VPP did not confirm a held route that is also skipped (reprogramLocked),
		// so none of its paths is known to be installed.
		if sk, open := rm.skipped[key]; open {
			entry.programmed = nil
			entry.skipReason = sk.reason
		}
		routes = append(routes, entry)
	}
	for key := range rm.skipped {
		if rm.routes[key] != nil {
			continue
		}
		sk := rm.skipped[key]
		routes = append(routes, ribRoute{route: &sk.route, skipReason: sk.reason})
	}
	slices.SortFunc(routes, compareRIBRoutes)

	rows := make([]ribRow, 0, len(routes))
	for i := range routes {
		rows = routes[i].appendRows(rows, query)
	}
	return rows
}

// ribRoute is one route as the rows are built from it: a programmed route
// with its members' state and what was last installed, or a skipped route
// with its reason. The pointers alias the route manager's state and MUST NOT
// outlive the lock ribRows holds.
type ribRoute struct {
	route *staticRoute
	// members is the per-next-hop state of a route static holds, also while VPP
	// has not confirmed it; nil for any other skipped route, whose next hops
	// were never members of anything.
	members []nhState
	// programmed is the route as last installed, its next hops narrowed to
	// the active members; nil while nothing of it is installed.
	programmed *staticRoute
	skipReason string
}

// compareRIBRoutes orders the routes IPv4 first, then by prefix, then by
// table, the main table (0) first.
func compareRIBRoutes(a, b ribRoute) int {
	if a.route.Prefix.Addr().Is4() != b.route.Prefix.Addr().Is4() {
		if a.route.Prefix.Addr().Is4() {
			return -1
		}
		return 1
	}
	if c := a.route.Prefix.Addr().Compare(b.route.Prefix.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.route.Prefix.Bits(), b.route.Prefix.Bits()); c != 0 {
		return c
	}
	return cmp.Compare(a.route.Table, b.route.Table)
}

// appendRows appends the route's rows the query keeps: one per next hop, or
// one with no next hop for a route that names none (a blackhole, reject, or
// local route).
//
// A row is selected when static installed its path: a member of the set last
// programmed, or the one row of a programmed blackhole, reject, or local route. An
// inactive member (BFD down, or waiting for its device), every row of a route
// with nothing installed and every row of a skipped route is not selected;
// which protocol's path the system RIB chose is bare show rib's answer. A
// selected member of an installed group of two or more carries the group's
// size in ecmp-paths. The distance is the route's own `distance` leaf, the
// override static hands the Loc-RIB, and null without it: the Loc-RIB ranks
// the route at the distance configured for static, which is bare show rib's
// answer. No row is hidden: static hides no route, and the Loc-RIB import
// gate's verdict is bare show rib's answer.
func (r *ribRoute) appendRows(rows []ribRow, query *ribrows.Query) []ribRow {
	route := r.route
	row := ribRow{
		Prefix:   route.Prefix,
		Family:   familyOf(route.Prefix),
		Protocol: pluginName,
		Metric:   uint64(route.Metric),
		Table:    ribrows.Text(routingtable.MainTableName),
		Attributes: ribRowAttributes{
			ForwardingAction: route.Action.String(),
			Description:      route.Description,
			SkipReason:       r.skipReason,
			skipped:          r.skipReason != "",
		},
	}
	if !route.ofMainTable() {
		row.Table = ribrows.Text(route.TableName)
		tableID := route.Table
		row.Attributes.TableID = &tableID
		row.TableID = tableID
	}
	if route.HasDistance {
		row.Distance = ribrows.DistanceOf(route.Distance)
	}
	if route.HasTag {
		tag := route.Tag
		row.Attributes.Tag = &tag
	}
	if route.Action == actionLocal {
		row.Interface = ribrows.Text(route.LocalInterface)
	}
	if route.Action == actionNextTable {
		row.Attributes.NextTable = route.NextTable
	}
	if len(route.NextHops) == 0 {
		row.Selected = r.programmed != nil
		if query.Keeps(&row.Core) {
			rows = append(rows, row)
		}
		return rows
	}
	installed := 0
	if r.programmed != nil {
		installed = len(r.programmed.NextHops)
	}
	for i := range route.NextHops {
		hop := route.NextHops[i]
		hopRow := row
		hopRow.NextHop = ribrows.Address(hop.Address)
		hopRow.Interface = ribrows.Text(hop.Interface)
		weight := hop.Weight
		hopRow.Attributes.Weight = &weight
		hopRow.Attributes.BFDProfile = hop.BFDProfile
		active := r.memberActive(i)
		hopRow.Attributes.Active = &active
		if r.programmed != nil && slices.Contains(r.programmed.NextHops, hop) {
			hopRow.Selected = true
			if installed >= 2 {
				hopRow.ECMPPaths = ribrows.MemberCount(installed)
			}
		}
		if query.Keeps(&hopRow.Core) {
			rows = append(rows, hopRow)
		}
	}
	return rows
}

// memberActive answers whether the i-th next hop is an active member. A
// route static does not hold has no member state (members is nil), and none of
// its next hops is active, since nothing of it was programmed.
func (r *ribRoute) memberActive(i int) bool {
	if i < len(r.members) {
		return r.members[i].active
	}
	return false
}
