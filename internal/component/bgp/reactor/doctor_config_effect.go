// Design: docs/architecture/doctor-and-health-checks.md -- runtime BGP configuration application outcomes.
// Related: source_policy_reload.go -- import invalidation hold and its transaction receipt.

package reactor

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

type bgpConfigIssues struct {
	reload   atomic.Bool
	rollback atomic.Bool
	filters  atomic.Bool
}

const configEffectFix = "show config diff\ncommit"

func (issues *bgpConfigIssues) findings(rows []diagnostic.Diagnostic) []diagnostic.Diagnostic {
	for _, condition := range [...]struct {
		active  bool
		message string
	}{
		{issues.reload.Load(), "BGP could not apply the requested configuration reload. The new peer settings are not in effect."},
		{issues.rollback.Load(), "BGP could not restore all previous peer settings during configuration rollback."},
		{issues.filters.Load(), "BGP could not rebuild the running peer filter lists after a change to plugin declarations. The new filter insertions are not in effect."},
	} {
		if condition.active {
			rows = append(rows, liveDiagnostic(codeDoctorBGPConfigNotInEffect, diagnostic.SeverityError, condition.message, configEffectFix))
		}
	}
	return rows
}

// RecordRollbackFailure records that the journal owner could not restore the
// running BGP configuration. The next successful full reconciliation clears it.
func (r *Reactor) RecordRollbackFailure() {
	r.configIssues.rollback.Store(true)
}

// recordReconcileResult clears a failed rollback only after applying a whole
// configuration. A declaration rebuild has its own outcome.
func (issues *bgpConfigIssues) recordReconcileResult(err error, rebuild bool) {
	if rebuild {
		issues.filters.Store(err != nil)
		return
	}
	issues.reload.Store(err != nil)
	if err == nil {
		issues.rollback.Store(false)
	}
}
