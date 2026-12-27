// Design: docs/architecture/route-selection.md -- forked next-hop metric delivery
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (s *Server) opRouteMetrics(ctx context.Context, proc *process.Process, params json.RawMessage) (any, error) {
	var input rpc.RouteMetricsInput
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, err
	}
	resolved, err := enforceEndpointNetworkInstanceJSON(proc, params, input.NetworkInstance)
	if err != nil {
		return nil, err
	}
	input.NetworkInstance = resolved
	if err := rpc.ValidateRouteTableID(input.TableID); err != nil {
		return nil, err
	}
	if err := enforcePinnedEndpointTableID(s, proc, input.TableID); err != nil {
		return nil, err
	}
	if len(input.Addresses) > rpc.RouteMetricsAddressMax {
		return nil, fmt.Errorf("route-metrics: address count exceeds %d", rpc.RouteMetricsAddressMax)
	}
	var prospective []installOp
	if len(input.ProspectiveRoutes) > 0 {
		if len(input.ProspectiveRoutes) != len(input.Addresses) {
			return nil, fmt.Errorf("route-metrics: prospective route count must equal address count")
		}
		var err error
		prospective, err = parseRouteInstall(routeOpMetrics, rpc.RouteInstallInput{Routes: input.ProspectiveRoutes})
		if err != nil {
			return nil, err
		}
		if err := checkMetricsTables(input.ProspectiveRoutes, input.TableID); err != nil {
			return nil, err
		}
	}
	tables := locrib.DefaultTables()
	if tables == nil {
		return nil, fmt.Errorf("route-metrics: engine has no Loc-RIB")
	}
	loc, err := tables.Table(input.TableID)
	if err != nil {
		return nil, err
	}
	if loc == nil {
		return nil, fmt.Errorf("route-metrics: engine has no Loc-RIB for table %d", input.TableID)
	}
	// Read before resolving: a change during this batch invalidates it on the
	// next request, including a change to a recursive hop not in Addresses.
	out := &rpc.RouteMetricsOutput{Revision: loc.Revision(), Distances: make([]rpc.RouteMetric, len(input.Addresses))}
	for i, text := range input.Addresses {
		addr, err := netip.ParseAddr(text)
		if err != nil {
			return nil, fmt.Errorf("route-metrics: invalid next hop %q: %w", text, err)
		}
		d := igpcost.Resolve(loc, addr)
		if len(prospective) > 0 {
			op := &prospective[i]
			// RFC 4271 Section 9.1.2: also resolve after the proposed installation.
			d = igpcost.ResolveProspective(loc, addr, op.fam, op.prefix, op.path)
		}
		out.Distances[i] = rpc.RouteMetric{Cost: d.Cost, Resolved: d.Resolved, Recursive: d.Recursive, MissingAIGP: d.MissingAIGP, RecursionLoop: d.RecursionLoop}
	}
	return out, nil
}

// checkMetricsTables refuses a prospective route that belongs to a table other
// than the requested tableID, or whose next hop is looked up in another table:
// each route-metrics query resolves strictly within its requested table.
func checkMetricsTables(routes []rpc.RouteInstallEntry, tableID uint32) error {
	for i := range routes {
		e := &routes[i]
		if e.TableID != tableID {
			var fix textbuf.Buffer
			if tableID == networkinstance.DefaultTableID {
				fix.Str("ask only for routes of the main table, or set route-metrics table-id to ").Uint32(e.TableID)
			} else {
				fix.Str("set table-id on each prospective route to ").Uint32(tableID)
			}
			return metricsTableRefusal(e.Prefix, " names route table ", e.TableID, tableID, fix.String())
		}
		switch e.NextHopTableID {
		case 0, tableID:
			continue
		}
		var fix textbuf.Buffer
		fix.Str(`leave "next-hop-table-id" out of the entry, or set it to `).Uint32(tableID)
		return metricsTableRefusal(e.Prefix, " looks its next hop up in route table ", e.NextHopTableID, tableID, fix.String())
	}
	return nil
}

func metricsTableRefusal(prefix, names string, routeTable, queryTable uint32, fix string) error {
	var problem, why textbuf.Buffer
	problem.Str(routeOpMetrics).Str(": route ").Str(prefix).Str(names).Uint32(routeTable)
	if queryTable == networkinstance.DefaultTableID {
		why.Str("next-hop metrics answer for the main table, ").Uint32(networkinstance.DefaultTableID).Str(", alone")
	} else {
		why.Str("next-hop metrics for table ").Uint32(queryTable).Str(" answer for table ").Uint32(queryTable).Str(" alone")
	}
	return opererr.New(problem.String(), why.String(), fix)
}
