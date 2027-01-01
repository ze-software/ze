// Design: docs/architecture/diagnostics/production-diagnostics.md -- fib-kernel read-only drift checker
// Detail: mplsdrift.go -- the AF_MPLS half of the check
// Detail: routepaths.go -- the gateway and labels of each path, as compared and shown
// Related: fibkernel.go -- fibKernel installed route state
// Related: register.go -- plugin engine registration of OnConcurrentDriftCheck

package fibkernel

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const driftStateAbsent = "absent"

// driftRecorder counts every divergence and keeps the first
// drift.MaxFindingsPerSubsystem of them as findings. One recorder serves the IP
// and the AF_MPLS half of a check, so the limit covers both together. NOT safe
// for concurrent use.
type driftRecorder struct {
	drifted  int
	findings []rpc.DriftFinding
}

func (r *driftRecorder) record(finding rpc.DriftFinding) {
	r.drifted++
	if len(r.findings) < drift.MaxFindingsPerSubsystem {
		r.findings = append(r.findings, finding)
	}
}

// routeIntent is the IP state Ze wanted in the kernel at one moment. epoch is
// fibKernel.routeEpoch at that moment: a route written later has a higher one.
// stale holds the routes a previous run left, which the startup sweep owns and
// reports (doctor-fib-sweep-incomplete). An install takes its key out of stale, so
// a key that is installed is compared in full.
type routeIntent struct {
	installed  map[routeKey]string
	forwarding map[routeKey]incomingChange
	stale      map[routeKey]int
	epoch      uint64
}

func expectedRouteMetric(forwarding map[routeKey]incomingChange, key routeKey) (uint32, bool) {
	change, ok := forwarding[key]
	if !ok {
		return 0, false
	}
	return kernelRoutePriority(&change), true
}

func compareInstalledRoutes(a, b installedRoute) int {
	return cmp.Or(cmp.Compare(a.metric, b.metric), strings.Compare(a.forwarding(), b.forwarding()))
}

func driftMetricDetail(metric uint32) string {
	var tb textbuf.Buffer
	tb.Str("metric ").Uint(uint64(metric))
	return tb.String()
}

// checkDriftWhile compares what Ze wants in the kernel with what the kernel lists:
// the IPv4 and IPv6 routes of every table first, then the AF_MPLS label entries.
// It changes neither the kernel nor what Ze wants there. Like every listing, it drops
// from the cache the nexthop objects that the kernel no longer has (dumpAndSync).
// f.mu is never held while the kernel is read, so a change can land during the read; such a route or label is
// left to the next check rather than reported (unmovedRoutes, unmovedLabels).
//
// It runs beside every other callback of the plugin, so a commit can be one of
// those changes. A table that retireTables takes out needs no epoch of its own: its
// routes leave f.installed, which drops them from the routes that differ, and a
// route that a rollback puts back gets a new epoch as it is installed.
//
// When the routes were read and the labels were not, the status tells the labels'
// outcome (unavailable or error), and the report still carries the route findings,
// so a route that drifted is not lost behind it.
//
// It starts no further listing once ctx has ended, and answers error then. A
// listing that runs is not cut short. Safe for concurrent use.
func (f *fibKernel) checkDriftWhile(ctx context.Context) rpc.DriftCheckOutput {
	f.mu.RLock()
	backend := f.backend
	f.mu.RUnlock()

	out := rpc.DriftCheckOutput{Subsystem: pluginName, Findings: []rpc.DriftFinding{}}
	if backend == nil {
		out.Status = string(drift.StatusUnavailable)
		return out
	}

	rec := &driftRecorder{findings: []rpc.DriftFinding{}}
	routes, err := f.checkRouteDrift(ctx, backend, rec)
	if err != nil {
		out.Status = string(drift.StatusError)
		out.Error = err.Error()
		return out
	}
	labels, labelErr := f.checkLabelDrift(ctx, backend, rec)

	out.Checked = routes + labels
	out.Drifted = rec.drifted
	out.Truncated = rec.drifted > drift.MaxFindingsPerSubsystem
	out.Findings = rec.findings
	switch {
	case errors.Is(labelErr, errMPLSNotSupported):
		out.Status = string(drift.StatusUnavailable)
		out.Error = labelErr.Error()
	case labelErr != nil:
		out.Status = string(drift.StatusError)
		out.Error = labelErr.Error()
	case rec.drifted > 0:
		out.Status = string(drift.StatusDrifted)
	default:
		out.Status = string(drift.StatusClean)
	}
	return out
}

// checkRouteDrift records every difference between the IP routes Ze wants and
// the ones the kernel lists, and answers how many routes it checked. Findings
// for wanted routes come first, then the routes nobody wants, each in key order.
func (f *fibKernel) checkRouteDrift(ctx context.Context, backend routeBackend, rec *driftRecorder) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f.mu.RLock()
	want := routeIntent{
		installed:  maps.Clone(f.installed),
		forwarding: maps.Clone(f.forwarding),
		stale:      maps.Clone(f.staleRoutes),
		epoch:      f.routeEpoch,
	}
	f.mu.RUnlock()

	actual, err := listRoutesByKey(backend)
	if err != nil {
		return 0, err
	}

	var differing, unwanted []routeKey
	for key := range want.installed {
		differs := false
		compareRoute(key, &want, actual[key], func(rpc.DriftFinding) { differs = true })
		if differs {
			differing = append(differing, key)
		}
	}
	for key := range actual {
		if _, wanted := want.installed[key]; wanted {
			continue
		}
		if want.stale[key] > 0 {
			continue
		}
		unwanted = append(unwanted, key)
	}

	differing, unwanted, written := f.unmovedRoutes(&want, differing, unwanted)
	slices.SortFunc(differing, compareRouteKeys)
	for _, key := range differing {
		compareRoute(key, &want, actual[key], rec.record)
	}

	if written && len(unwanted) > 0 {
		// Some route was written while the kernel was read. One that was also
		// withdrawn since then is in neither view of the intent, and looks like
		// a route nobody wants. Only the kernel can tell: a real leftover is
		// still there.
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		actual, err = listRoutesByKey(backend)
		if err != nil {
			return 0, err
		}
		_, unwanted, _ = f.unmovedRoutes(&want, nil, unwanted)
	}
	slices.SortFunc(unwanted, compareRouteKeys)
	for _, key := range unwanted {
		for _, r := range actual[key] {
			rec.record(extraRoute(key, r))
		}
	}
	return len(want.installed), nil
}

// listRoutesByKey groups the kernel's Ze routes by prefix and table. Routes of
// one key, which differ in metric, are in metric order.
func listRoutesByKey(backend routeBackend) (map[routeKey][]installedRoute, error) {
	listed, err := backend.listZeRoutes()
	if err != nil {
		return nil, err
	}
	actual := make(map[routeKey][]installedRoute, len(listed))
	for _, r := range listed {
		key := routeKey{prefix: r.prefix, table: r.table}
		actual[key] = append(actual[key], r)
	}
	for _, routes := range actual {
		if len(routes) > 1 {
			slices.SortFunc(routes, compareInstalledRoutes)
		}
	}
	return actual, nil
}

// unmovedRoutes drops the keys whose intent changed since want was taken, and
// answers the rest with whether Ze wrote any route since then. It reuses the two
// slices. Safe for concurrent use.
func (f *fibKernel) unmovedRoutes(want *routeIntent, differing, unwanted []routeKey) ([]routeKey, []routeKey, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	differing = slices.DeleteFunc(differing, func(key routeKey) bool {
		if _, installed := f.installed[key]; !installed {
			return true
		}
		return f.forwardingEpoch[key] > want.epoch
	})
	unwanted = slices.DeleteFunc(unwanted, func(key routeKey) bool {
		if _, installed := f.installed[key]; installed {
			return true
		}
		return f.staleRoutes[key] > 0
	})
	return differing, unwanted, f.routeEpoch != want.epoch
}

func extraRoute(key routeKey, r installedRoute) rpc.DriftFinding {
	return rpc.DriftFinding{
		Subject:  key.String(),
		Kind:     string(drift.KindExtra),
		Expected: driftStateAbsent,
		Actual:   r.forwarding(),
		Detail:   driftMetricDetail(r.metric),
	}
}

// compareRoute records each difference between the route Ze wants under key and
// the Ze routes the kernel lists there: a missing route, or other next hops or
// labels at the wanted metric, and every further Ze route as extra. A finding
// names its route with the table (routeKey.String), shows the next hops and labels
// of both sides, and carries the metric in Detail. key MUST be in want.installed.
func compareRoute(key routeKey, want *routeIntent, listed []installedRoute, record func(rpc.DriftFinding)) {
	desired := want.installed[key]
	if change, described := want.forwarding[key]; described {
		desired = wantedForwarding(&change)
	}
	wantMetric, hasMetric := expectedRouteMetric(want.forwarding, key)
	if len(listed) == 0 {
		finding := rpc.DriftFinding{
			Subject:  key.String(),
			Kind:     string(drift.KindMissing),
			Expected: desired,
			Actual:   driftStateAbsent,
		}
		if hasMetric {
			finding.Detail = driftMetricDetail(wantMetric)
		}
		record(finding)
		return
	}

	var atMetric []installedRoute
	var otherMetric []installedRoute
	if hasMetric {
		for _, r := range listed {
			if r.metric == wantMetric {
				atMetric = append(atMetric, r)
			} else {
				otherMetric = append(otherMetric, r)
			}
		}
	} else {
		atMetric = listed
	}

	if len(atMetric) == 0 {
		record(rpc.DriftFinding{
			Subject:  key.String(),
			Kind:     string(drift.KindMissing),
			Expected: desired,
			Actual:   driftStateAbsent,
			Detail:   driftMetricDetail(wantMetric),
		})
	} else {
		matchedIdx := slices.IndexFunc(atMetric, func(r installedRoute) bool { return r.forwarding() == desired })
		if matchedIdx == -1 {
			finding := rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindMismatch),
				Expected: desired,
				Actual:   atMetric[0].forwarding(),
			}
			if hasMetric {
				finding.Detail = driftMetricDetail(wantMetric)
			}
			record(finding)
			matchedIdx = 0
		}
		for i, r := range atMetric {
			if i == matchedIdx {
				continue
			}
			record(extraRoute(key, r))
		}
	}

	for _, r := range otherMetric {
		record(extraRoute(key, r))
	}
}
