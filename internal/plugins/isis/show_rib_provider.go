// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- IS-IS answers show rib isis as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib isis to
// Related: register.go -- registerISIS registers the provider; commandDecls declares the hidden command
// Related: show_views.go -- executeCommand dispatches the hidden command here
// Related: spf/route.go -- RouteSnapshotEntry, the computed routes the rows are built from

package isis

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// cmdShowRIBProvider is the hidden command a `show rib` line selecting the
// protocol isis is forwarded to (`show rib isis`, `show rib | limit protocol
// isis`). Its YANG node carries ze:hidden, so no operator types or completes
// it, and the dispatcher refuses it typed with the canonical line as its fix.
const cmdShowRIBProvider = "show isis rib"

// ribProviderCommand is the command IS-IS answers for as a protocol provider;
// its owner, sysrib, opened it to providers.
const ribProviderCommand = "show rib"

// ribProvider is the isis provider of show rib: keyed by the name IS-IS
// registered with the redistribution protocol registry, answering through
// cmdShowRIBProvider, for the two families IS-IS computes routes for. It adds
// no `| limit` key and no view: show rib's shared keys and views answer every
// question an IS-IS route is asked.
func ribProvider() command.ProtocolProvider {
	return command.ProtocolProvider{
		Command:       ribProviderCommand,
		Protocol:      redistevents.ProtocolName(spf.ProtocolID()),
		HiddenCommand: cmdShowRIBProvider,
		Families:      []string{family.IPv4Unicast.String(), family.IPv6Unicast.String()},
	}
}

// ribRow is one row of `show rib isis`: one equal-cost next hop of one
// computed IS-IS route, with show rib's core keys and the IS-IS fields under
// attributes.
type ribRow = ribrows.Row[ribRowAttributes]

// ribRowAttributes holds the IS-IS fields of a route and of its next hop.
type ribRowAttributes struct {
	Level          ribLevel `json:"level"`
	UpDown         bool     `json:"up-down"`
	External       bool     `json:"external"`
	ExternalMetric bool     `json:"external-metric"`
	// InternalMetric is present on an external-metric route only, the one
	// route kind whose internal distance breaks a tie.
	InternalMetric *uint64 `json:"internal-metric,omitempty"`
	// TableID is the kernel table of a route of a named network instance; a
	// default-instance (main-table) route names none.
	TableID     *uint32 `json:"table-id,omitempty"`
	Unsupported bool    `json:"unsupported"`
}

// ribLevel is a route's level, written as its name (l1, l2).
type ribLevel spf.Level

// MarshalText writes the level's name.
func (l ribLevel) MarshalText() ([]byte, error) {
	return []byte(spf.Level(l).String()), nil
}

// ribPrefixCounters are the counters the IS-IS routes envelope carries beside
// show rib's own: the routes by family and by level, each route counted once
// however many next hops it has, so the generic `| status` and `| summary` of
// show rib, which answer the top-level counters, still carry them.
var ribPrefixCounters = []ribrows.PrefixCounter[ribRowAttributes]{
	{Key: "routes-ipv4", Counts: func(row *ribRow) bool { return row.Family == family.IPv4Unicast }},
	{Key: "routes-ipv6", Counts: func(row *ribRow) bool { return row.Family == family.IPv6Unicast }},
	{Key: "routes-l1", Counts: func(row *ribRow) bool { return row.Attributes.Level == ribLevel(spf.Level1) }},
	{Key: "routes-l2", Counts: func(row *ribRow) bool { return row.Attributes.Level == ribLevel(spf.Level2) }},
}

// showRIBProvider answers the hidden command across all configured instances
// (bare `show rib isis`) or strictly for one named or default network instance
// (`show network instance <name> rib isis`). Querying a named instance with no
// IS-IS block configured is refused rather than answered with default data.
func (rt *isisRuntime) showRIBProvider(instance sdk.CommandInstance, pipes []sdk.PipeOperation) (string, any, error) {
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	if isNamedInstance(instance) {
		v := rt.instance(instance.Name)
		if v == nil {
			return rpc.StatusError, "", unconfiguredInstanceError(instance.Name)
		}
		return rpc.StatusDone, ribProviderAnswerForScope(v.name, v.table, v.eng.routeSnapshot(), v.eng.routeSnapshotV6(), &query), nil
	}
	if instance.Name == ni.DefaultName {
		e, ok := rt.defaultEngine()
		if !ok {
			return rpc.StatusError, "", unconfiguredDefaultInstanceError()
		}
		return rpc.StatusDone, ribProviderAnswerForScope("", ni.DefaultTableID, e.routeSnapshot(), e.routeSnapshotV6(), &query), nil
	}

	var rows []ribRow
	for _, v := range rt.allInstances() {
		rows = appendRIBRowsForScope(rows, v.name, v.table, family.IPv4Unicast, v.eng.routeSnapshot(), &query)
		rows = appendRIBRowsForScope(rows, v.name, v.table, family.IPv6Unicast, v.eng.routeSnapshotV6(), &query)
	}
	slices.SortStableFunc(rows, compareISISRIBRows)
	return rpc.StatusDone, ribrows.AnswerCounting(rows, &query, ribPrefixCounters), nil
}

// showRIBProvider answers the hidden command for one engine: its computed
// routes of both families as the show rib routes envelope, narrowed by the
// forwarded operations.
func (e *engine) showRIBProvider(pipes []sdk.PipeOperation) (string, any, error) {
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	return rpc.StatusDone, ribProviderAnswerForScope(e.networkInstance, e.routeTable(), e.routeSnapshot(), e.routeSnapshotV6(), &query), nil
}

// parseRIBProviderQuery reads the operations the dispatcher forwarded through
// show rib's own query, which refuses an operation, key or value it cannot
// read rather than read it as no narrowing.
func parseRIBProviderQuery(pipes []sdk.PipeOperation) (ribrows.Query, error) {
	var query ribrows.Query
	for _, op := range pipes {
		if err := query.Add(op.Name, op.Args); err != nil {
			return ribrows.Query{}, err
		}
	}
	return query, nil
}

// ribProviderAnswer builds the default-instance answer from the IPv4 and IPv6
// snapshots, each in prefix order, IPv4 first.
func ribProviderAnswer(routesV4, routesV6 []spf.RouteSnapshotEntry, query *ribrows.Query) any {
	return ribProviderAnswerForScope("", ni.DefaultTableID, routesV4, routesV6, query)
}

// ribProviderAnswerForScope builds one instance's answer from its IPv4 and IPv6
// snapshots, stamping table and (for named instances) attributes.table-id.
func ribProviderAnswerForScope(instance string, table uint32, routesV4, routesV6 []spf.RouteSnapshotEntry, query *ribrows.Query) any {
	rows := make([]ribRow, 0, len(routesV4)+len(routesV6))
	rows = appendRIBRowsForScope(rows, instance, table, family.IPv4Unicast, routesV4, query)
	rows = appendRIBRowsForScope(rows, instance, table, family.IPv6Unicast, routesV6, query)
	return ribrows.AnswerCounting(rows, query, ribPrefixCounters)
}

// compareISISRIBRows orders multi-instance rows IPv4 first, then by prefix,
// then by routing table (default/main table 0 first, then ascending table ID)
// so a prefix's rows stay contiguous for ribrows.AnswerCounting.
func compareISISRIBRows(a, b ribRow) int {
	aIsV4 := a.Family == family.IPv4Unicast
	bIsV4 := b.Family == family.IPv4Unicast
	if aIsV4 != bIsV4 {
		if aIsV4 {
			return -1
		}
		return 1
	}
	if c := a.Prefix.Addr().Compare(b.Prefix.Addr()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Prefix.Bits(), b.Prefix.Bits()); c != 0 {
		return c
	}
	return cmp.Compare(a.TableID, b.TableID)
}

// appendRIBRowsForScope appends one row per next hop of each route the query
// keeps for the given network instance and routing table. A route with no next
// hop, which SPF does not publish, still gets one row, with no next hop, so no
// computed route is dropped from the answer.
//
// Every row is selected: SPF keeps one route per prefix and joins its
// equal-cost next hops to it, so every row is a path IS-IS chose. Its
// distance is null, because the Loc-RIB ranks an IS-IS path at the distance
// configured for the protocol, never at one IS-IS gives it. Its table is
// "default" for the default instance and the instance name (with
// attributes.table-id) for a named network instance. No row is hidden: IS-IS
// hides no route it computed, and the Loc-RIB import gate's verdict is bare
// show rib's answer.
func appendRIBRowsForScope(rows []ribRow, instance string, table uint32, fam family.Family, routes []spf.RouteSnapshotEntry, query *ribrows.Query) []ribRow {
	named := isNamedInstanceName(instance)
	tableName := ribrows.Text(routingtable.MainTableName)
	var attrTableID *uint32
	var rowTableID uint32
	if named {
		tableName = ribrows.Text(instance)
		tid := table
		attrTableID = &tid
		rowTableID = tid
	}
	for i := range routes {
		route := &routes[i]
		row := ribRow{
			Prefix:   route.Prefix,
			Family:   fam,
			Protocol: componentName,
			Selected: true,
			Metric:   route.Metric,
			Table:    tableName,
			TableID:  rowTableID,
			Attributes: ribRowAttributes{
				Level:          ribLevel(route.Level),
				UpDown:         route.UpDown,
				External:       route.External,
				ExternalMetric: route.ExternalMetric,
				TableID:        attrTableID,
			},
		}
		if route.ExternalMetric {
			internal := route.InternalMetric
			row.Attributes.InternalMetric = &internal
		}
		if len(route.NextHops) >= 2 {
			row.ECMPPaths = ribrows.MemberCount(len(route.NextHops))
		}
		if len(route.NextHops) == 0 {
			if query.Keeps(&row.Core) {
				rows = append(rows, row)
			}
			continue
		}
		for _, hop := range route.NextHops {
			hopRow := row
			hopRow.Attributes.Unsupported = hop.Unsupported
			// An unsupported hop names an Up adjacency that cannot forward
			// the family: it has neither an address nor an interface.
			if !hop.Unsupported {
				hopRow.NextHop = ribrows.Address(hop.Addr)
				hopRow.Interface = ribrows.Text(hop.Interface)
			}
			if query.Keeps(&hopRow.Core) {
				rows = append(rows, hopRow)
			}
		}
	}
	return rows
}
