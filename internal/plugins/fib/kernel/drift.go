// Design: docs/architecture/diagnostics/production-diagnostics.md -- fib-kernel read-only drift checker
// Related: fibkernel.go -- fibKernel installed route state
// Related: register.go -- plugin engine registration of OnDriftCheck

package fibkernel

import (
	"maps"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const driftStateAbsent = "absent"

func (f *fibKernel) handleDriftCheck(_ string) (rpc.DriftCheckOutput, error) {
	return f.checkDrift(), nil
}

// checkDrift snapshots the desired routes of every table under f.mu.RLock,
// releases the lock before querying the kernel backend, and reports missing,
// extra, or next-hop-mismatched Ze routes without mutating kernel or plugin
// state. A finding names its route with the table (routeKey.String).
// Safe for concurrent use.
func (f *fibKernel) checkDrift() rpc.DriftCheckOutput {
	f.mu.RLock()
	desired := maps.Clone(f.installed)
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

	actual := make(map[routeKey]string, len(actualList))
	for _, r := range actualList {
		actual[routeKey{prefix: r.prefix, table: r.table}] = r.nextHop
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
		actualNH, exists := actual[key]
		if !exists {
			record(rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindMissing),
				Expected: desiredNH,
				Actual:   driftStateAbsent,
			})
			continue
		}
		if actualNH != desiredNH {
			record(rpc.DriftFinding{
				Subject:  key.String(),
				Kind:     string(drift.KindMismatch),
				Expected: desiredNH,
				Actual:   actualNH,
			})
		}
	}

	for _, key := range sortedRouteKeys(actual) {
		if _, wanted := desired[key]; wanted {
			continue
		}
		record(rpc.DriftFinding{
			Subject:  key.String(),
			Kind:     string(drift.KindExtra),
			Expected: driftStateAbsent,
			Actual:   actual[key],
		})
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
