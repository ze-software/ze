// Design: docs/architecture/static-routes.md -- static next-table target resolution and cycle validation
// Related: register.go -- verifyStaticSections calls resolveAndValidateNextTables
// Related: locrib.go -- staticPath lowers validated next-table routes to locrib.Path

package static

import (
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/routingtable"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type nextTableEdge struct {
	from  string
	to    string
	route staticRoute
}

// resolveAndValidateNextTables resolves every static next-table target to its
// kernel route table ID and checks the cross-instance next-table graph for
// direct self-loops and exact-same-prefix cycles. Overlapping two-way routes
// (different canonical prefixes) are permitted.
func resolveAndValidateNextTables(routes []staticRoute, sections []sdk.ConfigSection) error {
	hasNextTable := false
	for i := range routes {
		if routes[i].Action == actionNextTable {
			hasNextTable = true
			break
		}
	}
	if !hasNextTable {
		return nil
	}

	instanceTables, err := candidateInstanceTables(sections)
	if err != nil {
		return err
	}

	byPrefix := make(map[netip.Prefix][]nextTableEdge)
	for i := range routes {
		r := &routes[i]
		if r.Action != actionNextTable {
			continue
		}
		targetID, known := instanceTables[r.NextTable]
		if !known {
			return unknownNextTableError(*r)
		}
		r.NextTableID = targetID
		src := routeSourceInstance(*r)
		if r.NextTable == src {
			return nextTableSelfLoopError(*r, src)
		}
		if r.NextTableID == r.kernelTable() {
			return nextTableSelfLoopError(*r, src)
		}
		byPrefix[r.Prefix] = append(byPrefix[r.Prefix], nextTableEdge{
			from:  src,
			to:    r.NextTable,
			route: *r,
		})
	}

	prefixes := slices.AppendSeq(make([]netip.Prefix, 0, len(byPrefix)), maps.Keys(byPrefix))
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	for _, prefix := range prefixes {
		if err := detectNextTableCycle(prefix, byPrefix[prefix]); err != nil {
			return err
		}
	}
	return nil
}

// candidateInstanceTables builds the name-to-table map of declared network
// instances from the candidate network section, always including "default" -> 254.
// When no network section is supplied (isolated section tests), instance
// sections themselves supply their own table IDs.
func candidateInstanceTables(sections []sdk.ConfigSection) (map[string]uint32, error) {
	tables := map[string]uint32{
		ni.DefaultName: ni.DefaultTableID,
	}
	hasNetworkSection := false
	for _, section := range sections {
		if section.Root != ni.ConfigRoot {
			continue
		}
		hasNetworkSection = true
		if section.Data == "" {
			continue
		}
		reg, err := ni.ParseConfig(section.Data)
		if err != nil {
			return nil, err
		}
		for _, inst := range reg.Named() {
			tables[inst.Name] = inst.TableID
		}
	}
	if hasNetworkSection {
		return tables, nil
	}
	for _, section := range sections {
		if section.Root != instanceRoot {
			continue
		}
		if section.NetworkInstance == "" {
			continue
		}
		if section.Table == 0 {
			continue
		}
		tables[section.NetworkInstance] = section.Table
	}
	return tables, nil
}

func routeSourceInstance(r staticRoute) string {
	if r.ofMainTable() {
		return ni.DefaultName
	}
	return r.NetworkInstance
}

func routeCommandPath(r staticRoute) string {
	var tb textbuf.Buffer
	if r.ofMainTable() {
		tb.Str(pluginName).Byte(' ').Str(routingtable.TableListKey).Byte(' ').Str(ni.DefaultName)
	} else {
		tb.Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
			Str(configtext.QuoteCommandWord(r.NetworkInstance)).Byte(' ').Str(pluginName)
	}
	tb.Str(" route ").Str(configtext.QuoteCommandWord(r.Prefix.String()))
	return tb.String()
}

// detectNextTableCycle walks the directed next-table graph for one canonical
// prefix using three-color DFS in deterministic instance-name order and returns
// an operator error naming the prefix and participating instances on any cycle.
func detectNextTableCycle(prefix netip.Prefix, edges []nextTableEdge) error {
	adj := make(map[string]nextTableEdge, len(edges))
	nodes := make([]string, 0, len(edges))
	for i := range edges {
		e := &edges[i]
		adj[e.from] = *e
		nodes = append(nodes, e.from)
	}
	slices.Sort(nodes)

	const (
		unvisited uint8 = 0
		visiting  uint8 = 1
		visited   uint8 = 2
	)
	state := make(map[string]uint8, len(nodes))

	for _, start := range nodes {
		if state[start] != unvisited {
			continue
		}
		var stack []nextTableEdge
		curr := start
		for {
			edge, exists := adj[curr]
			if !exists {
				for i := range stack {
					state[stack[i].from] = visited
				}
				break
			}
			state[curr] = visiting
			stack = append(stack, edge)
			next := edge.to
			switch state[next] {
			case visited:
				for i := range stack {
					state[stack[i].from] = visited
				}
			case visiting:
				for i := range stack {
					if stack[i].from == next {
						return nextTableCycleError(prefix, stack[i:])
					}
				}
				return nextTableCycleError(prefix, stack)
			default:
				curr = next
				continue
			}
			break
		}
	}
	return nil
}

func unknownNextTableError(r staticRoute) error {
	var what, fix textbuf.Buffer
	what.Str("static route ").Str(r.Prefix.String()).Str(" in ").Str(routeSourceInstance(r)).
		Str(": next-table ").Quoted(r.NextTable).Str(" names no declared network instance")
	fix.Str("set ").Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
		Str(configtext.QuoteCommandWord(r.NextTable)).Str(" table <1000..1999>, or delete ").
		Str(routeCommandPath(r)).Str(" next-table")
	return opererr.New(
		what.String(),
		"a static next-table route must point to \"default\" or a declared network instance",
		fix.String(),
	)
}

func nextTableSelfLoopError(r staticRoute, src string) error {
	routePath := routeCommandPath(r)
	var what, why, fix textbuf.Buffer
	what.Str("static route ").Str(r.Prefix.String()).Str(" in ").Str(src).
		Str(": next-table ").Quoted(r.NextTable).Str(" forms a direct self-loop")
	why.Str("a static next-table route in ").Str(src).
		Str(" cannot redirect lookups back into ").Str(src).Str(" itself")
	fix.Str("delete ").Str(routePath).Str(" next-table")
	return opererr.New(what.String(), why.String(), fix.String())
}

func nextTableCycleError(prefix netip.Prefix, cycle []nextTableEdge) error {
	var what, fix textbuf.Buffer
	what.Str("static next-table routes for ").Str(prefix.String()).Str(" form a routing cycle: ")
	for i := range cycle {
		if i > 0 {
			what.Str(" -> ")
		}
		what.Str(cycle[i].from)
	}
	if len(cycle) > 0 {
		what.Str(" -> ").Str(cycle[len(cycle)-1].to)
		fix.Str("delete ").Str(routeCommandPath(cycle[len(cycle)-1].route)).Str(" next-table")
	}
	return opererr.New(
		what.String(),
		"exact-same-prefix next-table cycles across network instances cannot resolve a forwarding target and would loop lookups",
		fix.String(),
	)
}
