// Design: docs/architecture/isis/isis-13-cli-diag-interop.md -- IS-IS answers show rib isis as a protocol provider
// Related: cmd_show.go -- the builtin proxy of the hidden command the dispatcher forwards show rib isis to
// Related: register.go -- registerISIS registers the provider; commandDecls declares the hidden command
// Related: show_views.go -- executeCommand dispatches the hidden command here
// Related: spf/route.go -- RouteSnapshotEntry, the computed routes the rows are built from

package isis

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/family"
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
	Unsupported    bool    `json:"unsupported"`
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

// showRIBProvider answers the hidden command: IS-IS's computed routes of both
// families as the show rib routes envelope, narrowed by the forwarded
// operations.
func (e *engine) showRIBProvider(pipes []sdk.PipeOperation) (string, any, error) {
	query, err := parseRIBProviderQuery(pipes)
	if err != nil {
		return rpc.StatusError, "", err
	}
	return rpc.StatusDone, ribProviderAnswer(e.routeSnapshot(), e.routeSnapshotV6(), &query), nil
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

// ribProviderAnswer builds the answer from the IPv4 and IPv6 snapshots, each
// in prefix order, IPv4 first.
func ribProviderAnswer(routesV4, routesV6 []spf.RouteSnapshotEntry, query *ribrows.Query) any {
	rows := make([]ribRow, 0, len(routesV4)+len(routesV6))
	rows = appendRIBRows(rows, family.IPv4Unicast, routesV4, query)
	rows = appendRIBRows(rows, family.IPv6Unicast, routesV6, query)
	return ribrows.AnswerCounting(rows, query, ribPrefixCounters)
}

// appendRIBRows appends one row per next hop of each route the query keeps. A
// route with no next hop, which SPF does not publish, still gets one row,
// with no next hop, so no computed route is dropped from the answer.
//
// Every row is selected: SPF keeps one route per prefix and joins its
// equal-cost next hops to it, so every row is a path IS-IS chose. Its
// distance is null, because the Loc-RIB ranks an IS-IS path at the distance
// configured for the protocol, never at one IS-IS gives it. Its table is the
// main table, the only one the Loc-RIB IS-IS installs into holds. No row is
// hidden: IS-IS hides no route it computed, and the Loc-RIB import gate's
// verdict is bare show rib's answer.
func appendRIBRows(rows []ribRow, fam family.Family, routes []spf.RouteSnapshotEntry, query *ribrows.Query) []ribRow {
	for i := range routes {
		route := &routes[i]
		row := ribRow{
			Prefix:   route.Prefix,
			Family:   fam,
			Protocol: componentName,
			Selected: true,
			Metric:   route.Metric,
			Table:    ribrows.Text(routingtable.MainTableName),
			Attributes: ribRowAttributes{
				Level:          ribLevel(route.Level),
				UpDown:         route.UpDown,
				External:       route.External,
				ExternalMetric: route.ExternalMetric,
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
