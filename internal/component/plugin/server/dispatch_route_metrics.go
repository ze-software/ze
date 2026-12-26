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
		if err := checkMetricsTables(input.ProspectiveRoutes); err != nil {
			return nil, err
		}
	}
	loc := locrib.Default()
	if loc == nil {
		return nil, fmt.Errorf("route-metrics: engine has no Loc-RIB")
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
// than the main one, or whose next hop is looked up in another: the answer comes
// from the main table's routes alone.
func checkMetricsTables(routes []rpc.RouteInstallEntry) error {
	for i := range routes {
		e := &routes[i]
		if e.TableID != networkinstance.DefaultTableID {
			return metricsTableRefusal(e.Prefix, " names route table ", e.TableID,
				"ask only for routes of the main table; Ze has no next-hop metrics for another one")
		}
		switch e.NextHopTableID {
		case 0, networkinstance.DefaultTableID:
			continue
		}
		var fix textbuf.Buffer
		fix.Str(`leave "next-hop-table-id" out of the entry, or set it to `).Uint32(networkinstance.DefaultTableID)
		return metricsTableRefusal(e.Prefix, " looks its next hop up in route table ", e.NextHopTableID, fix.String())
	}
	return nil
}

func metricsTableRefusal(prefix, names string, table uint32, fix string) error {
	var problem, why textbuf.Buffer
	problem.Str(routeOpMetrics).Str(": route ").Str(prefix).Str(names).Uint32(table)
	why.Str("next-hop metrics answer for the main table, ").Uint32(networkinstance.DefaultTableID).Str(", alone")
	return opererr.New(problem.String(), why.String(), fix)
}
