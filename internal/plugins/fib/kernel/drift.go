// Design: docs/architecture/diagnostics/production-diagnostics.md -- fib-kernel read-only drift checker
// Related: fibkernel.go -- fibKernel installed route state
// Related: register.go -- plugin engine registration of OnDriftCheck

package fibkernel

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const driftStateAbsent = "absent"

func (f *fibKernel) handleDriftCheck(_ string) (rpc.DriftCheckOutput, error) {
	return f.checkDrift(), nil
}

func expectedRouteMetric(forwarding map[routeKey]incomingChange, key routeKey) (uint32, bool) {
	change, ok := forwarding[key]
	if !ok {
		return 0, false
	}
	return kernelRoutePriority(&change), true
}

func compareInstalledRoutes(a, b installedRoute) int {
	return cmp.Or(cmp.Compare(a.metric, b.metric), strings.Compare(a.nextHop, b.nextHop))
}

func driftMetricDetail(metric uint32) string {
	var tb textbuf.Buffer
	tb.Str("metric ").Uint(uint64(metric))
	return tb.String()
}

// checkDrift snapshots the desired routes and forwarding metrics of every table
// under f.mu.RLock, releases the lock before querying the kernel backend,
// retains every listed Ze route per (prefix, table), compares metrics as well as
// next hops, and reports missing, next-hop-mismatched, or extra Ze routes
// without mutating kernel or plugin state. A finding names its route with the
// table (routeKey.String) and includes the metric in Detail. Safe for
// concurrent use.
func (f *fibKernel) checkDrift() rpc.DriftCheckOutput {
	f.mu.RLock()
	desired := maps.Clone(f.installed)
	forwarding := maps.Clone(f.forwarding)
	backend := f.backend
	f.mu.RUnlock()

	if backend == nil {
		return rpc.DriftCheckOutput{
			Subsystem: pluginName,
			Status:    string(drift.StatusUnavailable),
			Checked:   0,
			Findings:  []rpc.DriftFinding{},
		}
	}

	actualList, err := backend.listZeRoutes()
	if err != nil {
		return rpc.DriftCheckOutput{
			Subsystem: pluginName,
			Status:    string(drift.StatusError),
			Checked:   0,
			Findings:  []rpc.DriftFinding{},
			Error:     err.Error(),
		}
	}

	actual := make(map[routeKey][]installedRoute, len(actualList))
	for _, r := range actualList {
		key := routeKey{prefix: r.prefix, table: r.table}
		actual[key] = append(actual[key], r)
	}
	for key, routes := range actual {
		if len(routes) > 1 {
			slices.SortFunc(routes, compareInstalledRoutes)
			actual[key] = routes
		}
	}

	findings := make([]rpc.DriftFinding, 0)
	drifted := 0
	record := func(finding rpc.DriftFinding) {
		drifted++
		if len(findings) < drift.MaxFindingsPerSubsystem {
			findings = append(findings, finding)
		}
	}

	for _, key := range sortedRouteKeys(desired) {
		desiredNH := desired[key]
		wantMetric, hasMetric := expectedRouteMetric(forwarding, key)
		listed := actual[key]
		if len(listed) == 0 {
			finding := rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindMissing),
				Expected: desiredNH,
				Actual:   driftStateAbsent,
			}
			if hasMetric {
				finding.Detail = driftMetricDetail(wantMetric)
			}
			record(finding)
			continue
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
				Expected: desiredNH,
				Actual:   driftStateAbsent,
				Detail:   driftMetricDetail(wantMetric),
			})
		} else {
			matchedIdx := -1
			for i, r := range atMetric {
				if r.nextHop == desiredNH {
					matchedIdx = i
					break
				}
			}
			if matchedIdx == -1 {
				finding := rpc.DriftFinding{
					Subject:  key.String(),
					Kind:     string(drift.KindMismatch),
					Expected: desiredNH,
					Actual:   atMetric[0].nextHop,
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
				record(rpc.DriftFinding{
					Subject:  key.String(),
					Kind:     string(drift.KindExtra),
					Expected: driftStateAbsent,
					Actual:   r.nextHop,
					Detail:   driftMetricDetail(r.metric),
				})
			}
		}

		for _, r := range otherMetric {
			record(rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindExtra),
				Expected: driftStateAbsent,
				Actual:   r.nextHop,
				Detail:   driftMetricDetail(r.metric),
			})
		}
	}

	for _, key := range sortedRouteKeys(actual) {
		if _, wanted := desired[key]; wanted {
			continue
		}
		for _, r := range actual[key] {
			record(rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindExtra),
				Expected: driftStateAbsent,
				Actual:   r.nextHop,
				Detail:   driftMetricDetail(r.metric),
			})
		}
	}

	status := string(drift.StatusClean)
	if drifted > 0 {
		status = string(drift.StatusDrifted)
	}
	return rpc.DriftCheckOutput{
		Subsystem: pluginName,
		Status:    status,
		Checked:   len(desired),
		Drifted:   drifted,
		Truncated: drifted > drift.MaxFindingsPerSubsystem,
		Findings:  findings,
	}
}
